// Package codegen gera trechos de código a partir da requisição resolvida pelo
// servidor (via internal/adapter/outbound/format/codegen), sem rodar scripts.
// Resolve uma única vez pelo runner para manter variáveis dinâmicas consistentes.
package codegen

import (
	"context"
	"errors"
	"net/url"
	"strings"

	"github.com/lasfh/resqui/internal/adapter/outbound/format/codegen"
	"github.com/lasfh/resqui/internal/adapter/outbound/httpclient"
	"github.com/lasfh/resqui/internal/application/apperr"
	"github.com/lasfh/resqui/internal/application/dto"
	"github.com/lasfh/resqui/internal/application/run"
	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/i18n"
)

type codegenRepo interface {
	GetRequest(ctx context.Context, id string) (*collection.Request, error)
}

// runPreparer é o subconjunto de internal/application/run usado para preparar a
// requisição sem scripts e sem envio.
type runPreparer interface {
	Prepare(ctx context.Context, req *collection.Request, payload dto.RunPayload) (*run.PreparedRun, error)
}

type fileResolver interface {
	Resolve(ctx context.Context, body collection.Body) (map[string]httpclient.File, error)
}

type requestResolver interface {
	Resolve(ctx context.Context, spec httpclient.Spec) (httpclient.Resolved, error)
}

// Service coordena a geração de código. Seguro para uso concorrente.
type Service struct {
	repo   codegenRepo
	exec   runPreparer
	files  fileResolver
	runner requestResolver
}

// NewService cria o serviço de geração de código.
func NewService(repo codegenRepo, exec runPreparer, files fileResolver, r requestResolver) *Service {
	return &Service{repo: repo, exec: exec, files: files, runner: r}
}

// Targets lista os alvos suportados na ordem oferecida pelo gerador.
func (s *Service) Targets(_ context.Context) ([]dto.CodegenTarget, error) {
	targets := codegen.Targets()
	out := make([]dto.CodegenTarget, 0, len(targets))
	for _, tgt := range targets {
		out = append(out, dto.CodegenTarget{ID: tgt.ID, Label: tgt.Label, Language: tgt.Language})
	}
	return out, nil
}

// Generate escreve o código de uma requisição no alvo pedido.
// Alvo desconhecido retorna InvalidInput; alvo incompatível retorna Unprocessable.
func (s *Service) Generate(ctx context.Context, payload dto.CodegenPayload) (dto.CodegenResult, error) {
	target, ok := findTarget(payload.Target)
	if !ok {
		return dto.CodegenResult{}, apperr.Fail(apperr.InvalidInput,
			i18n.Errorf("alvo de geração de código desconhecido: %q", truncateText(payload.Target, 40)))
	}

	var req *collection.Request
	switch {
	case payload.RequestID != "":
		saved, err := s.repo.GetRequest(ctx, payload.RequestID)
		if err != nil {
			return dto.CodegenResult{}, apperr.FromRepository(err, i18n.New("buscar requisição"))
		}
		req = saved
		if payload.Draft != nil {
			draft := *payload.Draft
			draft.ID, draft.CollectionID, draft.FolderID = saved.ID, saved.CollectionID, saved.FolderID
			req = &draft
		}
	case payload.Draft != nil:
		req = payload.Draft
	default:
		return dto.CodegenResult{}, apperr.Fail(apperr.InvalidInput, i18n.New("informe a requisição: requestId ou draft"))
	}

	cgReq, warnings, opts, err := s.requestForCodegen(ctx, req, dto.RunPayload{EnvironmentID: payload.EnvironmentID})
	if err != nil {
		return dto.CodegenResult{}, err
	}
	opts.Shell = payload.Options.Shell
	code, err := codegen.Generate(target.ID, cgReq, opts)
	switch {
	case errors.Is(err, codegen.ErrUnsupported):
		return dto.CodegenResult{}, apperr.Fail(apperr.Unprocessable, err)
	case err != nil:
		return dto.CodegenResult{}, apperr.Fail(apperr.InvalidInput, err)
	}
	return dto.CodegenResult{Code: code, Language: target.Language, Warnings: warnings}, nil
}

func findTarget(id string) (codegen.Target, bool) {
	for _, tgt := range codegen.Targets() {
		if tgt.ID == id {
			return tgt, true
		}
	}
	return codegen.Target{}, false
}

// WarnOAuth2WithoutToken avisa quando a autenticação OAuth 2.0 não tem token escrito
// nem válido guardado em cache.
const WarnOAuth2WithoutToken = "A autenticação OAuth 2.0 não tem um token válido guardado: o código sai sem o header Authorization. " +
	"Use \"Obter token\" na aba de autenticação (ou envie a requisição uma vez, nos fluxos sem navegador) e gere o código de novo."

func (s *Service) requestForCodegen(ctx context.Context, req *collection.Request, payload dto.RunPayload) (codegen.Request, []string, codegen.Options, error) {
	prep, err := s.exec.Prepare(ctx, req, payload)
	if err != nil {
		return codegen.Request{}, nil, codegen.Options{}, err
	}
	files, err := s.files.Resolve(ctx, req.Body)
	if err != nil {
		return codegen.Request{}, nil, codegen.Options{}, apperr.FromRepository(err, i18n.New("carregar os arquivos do corpo"))
	}
	prep.Spec.Files = files

	resolved, err := s.runner.Resolve(ctx, prep.Spec)
	if err != nil {
		return codegen.Request{}, nil, codegen.Options{}, apperr.Fail(apperr.InvalidInput, err)
	}
	resolved.Headers = withJarCookies(resolved.Headers, resolved.URL, prep.Jar)

	l := i18n.FromContext(ctx)
	cgReq, warnings := toCodegen(resolved, l)
	opts := codegen.Options{
		TimeoutSeconds:  prep.Options.TimeoutSeconds,
		FollowRedirects: prep.Options.FollowRedirects,
		SkipTLSVerify:   prep.Options.SkipTLSVerify,
		HTTPVersion:     prep.Options.HTTPVersion,
		Locale:          l,
	}
	effectiveAuth := prep.Spec.Auth
	if effectiveAuth.Type == "" || effectiveAuth.Type == collection.AuthInherit {
		effectiveAuth = prep.Spec.CollectionAuth
	}
	if effectiveAuth.Type == collection.AuthOAuth2 && strings.TrimSpace(effectiveAuth.Param("accessToken")) == "" {
		// Prepare já anexa token válido do cache; gerar código não vai à rede.
		warnings = append(warnings, i18n.T(l, WarnOAuth2WithoutToken))
	}
	return cgReq, warnings, opts, nil
}

// withJarCookies injeta cookies do jar no header Cookie para a URL resolvida.
// O runner não os inclui (no envio quem injeta é http.Client); cookies explícitos
// vencem os do jar com o mesmo nome.
func withJarCookies(headers []httpclient.Header, rawURL string, jar *httpclient.Jar) []httpclient.Header {
	if jar == nil {
		return headers
	}
	u, err := url.Parse(rawURL)
	if err != nil {
		return headers
	}
	stored := jar.Cookies(u)
	if len(stored) == 0 {
		return headers
	}

	explicit := map[string]bool{}
	firstIdx := -1
	for i, h := range headers {
		if strings.EqualFold(h.Name, "Cookie") {
			for part := range strings.SplitSeq(h.Value, ";") {
				name, _, ok := strings.Cut(strings.TrimSpace(part), "=")
				if ok && strings.TrimSpace(name) != "" {
					explicit[strings.TrimSpace(name)] = true
				}
			}
			if firstIdx < 0 {
				firstIdx = i
			}
		}
	}
	var pairs []string
	for _, c := range stored {
		if !explicit[c.Name] {
			pairs = append(pairs, c.String())
		}
	}
	if len(pairs) == 0 {
		return headers
	}

	out := append([]httpclient.Header(nil), headers...)
	if firstIdx >= 0 {
		val := strings.TrimSpace(out[firstIdx].Value)
		if val != "" {
			val += "; "
		}
		out[firstIdx].Value = val + strings.Join(pairs, "; ")
		return out
	}
	return append(out, httpclient.Header{Name: "Cookie", Value: strings.Join(pairs, "; ")})
}

func toCodegen(res httpclient.Resolved, l i18n.Locale) (codegen.Request, []string) {
	warnings := append([]string(nil), res.Warnings...)
	cgReq := codegen.Request{Method: res.Method, URL: res.URL}
	for _, h := range res.Headers {
		cgReq.Headers = append(cgReq.Headers, codegen.Header{Name: h.Name, Value: h.Value})
	}

	b := res.Body
	body := codegen.Body{Raw: b.Raw, ContentType: b.ContentType}
	switch b.Mode {
	case collection.BodyRaw:
		body.Kind = codegen.BodyRaw
	case collection.BodyGraphQL:
		body.Kind = codegen.BodyGraphQL
	case collection.BodyForm:
		body.Kind = codegen.BodyURLEncoded
	case collection.BodyMultipart:
		body.Kind = codegen.BodyMultipart
	case collection.BodyBinary:
		body.Kind = codegen.BodyBinary
		name := nameOrPlaceholder(b.FileName, l)
		body.BinaryPath = name
		warnings = append(warnings, i18n.T(l,
			"O corpo é o arquivo %q, guardado no resqui: troque pelo caminho dele na sua máquina.", name))
	default:
		body.Kind = codegen.BodyNone
	}
	for _, f := range b.Fields {
		field := codegen.Field{Name: f.Name, Value: f.Value, IsFile: f.IsFile, ContentType: f.ContentType}
		if f.IsFile {
			name := nameOrPlaceholder(f.FileName, l)
			field.FilePath, field.FileName = name, name
			warnings = append(warnings, i18n.T(l,
				"O campo %q envia o arquivo %q, que está guardado no resqui: troque pelo caminho dele na sua máquina.",
				f.Name, name))
		}
		body.Fields = append(body.Fields, field)
	}
	cgReq.Body = body
	return cgReq, warnings
}

func nameOrPlaceholder(name string, l i18n.Locale) string {
	if strings.TrimSpace(name) == "" {
		return i18n.T(l, "arquivo")
	}
	return name
}

func truncateText(s string, maxRunes int) string {
	if len([]rune(s)) <= maxRunes {
		return s
	}
	return string([]rune(s)[:maxRunes]) + "…"
}
