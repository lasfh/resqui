// Package example implementa as regras dos exemplos (respostas salvas junto da
// requisição). Cada operação altera a lista e grava a requisição inteira
// usando a regra de última escrita vence.
package example

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/lasfh/resqui/internal/application/apperr"
	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/i18n"
	dommock "github.com/lasfh/resqui/internal/domain/mock"
	"github.com/lasfh/resqui/internal/domain/shared"
)

type exampleRepo interface {
	GetRequest(ctx context.Context, id string) (*collection.Request, error)
	UpdateRequest(ctx context.Context, r *collection.Request) error
	CreateMock(ctx context.Context, m *dommock.Mock) error
	ListMocks(ctx context.Context, collectionID string) ([]*dommock.Mock, error)
}

// framingHeaders descrevem o transporte original e mentiriam no
// mock, onde o corpo já está decodificado e o servidor recalcula o tamanho.
var framingHeaders = []string{
	"Content-Length", "Transfer-Encoding", "Content-Encoding", "Connection", "Keep-Alive",
}

// Service implementa as regras dos exemplos de uma requisição.
type Service struct {
	repo exampleRepo
}

// NewService cria o serviço de exemplos sobre repo.
func NewService(repo exampleRepo) *Service {
	return &Service{repo: repo}
}

// GetRequest busca a requisição alvo antes de ler o corpo de Create ou Update.
func (s *Service) GetRequest(ctx context.Context, id string) (*collection.Request, error) {
	req, err := s.repo.GetRequest(ctx, id)
	if err != nil {
		return nil, apperr.FromRepository(err, i18n.New("buscar requisição"))
	}
	return req, nil
}

// Create adiciona um exemplo com id gerado pelo servidor em req (sem reler do
// banco). Recusa acima de collection.MaxExamples e avisa se o corpo exceder
// collection.MaxExampleBodyBytes antes de o repositório truncá-lo.
func (s *Service) Create(ctx context.Context, req *collection.Request, ex collection.Example) (*collection.Request, []shared.Warning, error) {
	if len(req.Examples) >= collection.MaxExamples {
		return nil, nil, apperr.Fail(apperr.Unprocessable, i18n.Errorf(
			"a requisição já tem %d exemplos, o máximo: apague um antes de guardar outro", collection.MaxExamples))
	}
	if err := validateExample(ex); err != nil {
		return nil, nil, apperr.Fail(apperr.InvalidInput, err)
	}
	ex.ID = shared.NewID()
	ex.Name = s.exampleName(ex)
	warnings := exampleWarnings(i18n.FromContext(ctx), req.Name, ex)

	req.Examples = append(slices.Clone(req.Examples), ex)
	if err := s.repo.UpdateRequest(ctx, req); err != nil {
		return nil, nil, apperr.FromRepository(err, i18n.New("guardar exemplo"))
	}
	return req, warnings, nil
}

// CheckExample verifica se req contém o exemplo informado antes de ler o
// corpo da atualização.
func (s *Service) CheckExample(_ context.Context, req *collection.Request, exampleID string) error {
	_, err := findExampleIndex(req, exampleID)
	return err
}

// Update substitui o exemplo de id exampleID em req (sem reler do banco),
// ignorando qualquer id vindo no corpo, e avisa caso o corpo seja truncado.
func (s *Service) Update(ctx context.Context, req *collection.Request, exampleID string, ex collection.Example) (*collection.Request, []shared.Warning, error) {
	i, err := findExampleIndex(req, exampleID)
	if err != nil {
		return nil, nil, err
	}
	if err := validateExample(ex); err != nil {
		return nil, nil, apperr.Fail(apperr.InvalidInput, err)
	}
	ex.ID = req.Examples[i].ID
	ex.Name = s.exampleName(ex)
	warnings := exampleWarnings(i18n.FromContext(ctx), req.Name, ex)

	req.Examples = slices.Clone(req.Examples)
	req.Examples[i] = ex
	if err := s.repo.UpdateRequest(ctx, req); err != nil {
		return nil, nil, apperr.FromRepository(err, i18n.New("atualizar exemplo"))
	}
	return req, warnings, nil
}

// Delete remove o exemplo indicado e devolve a requisição atualizada.
func (s *Service) Delete(ctx context.Context, requestID, exampleID string) (*collection.Request, error) {
	req, i, err := s.findExample(ctx, requestID, exampleID)
	if err != nil {
		return nil, err
	}
	req.Examples = slices.Delete(slices.Clone(req.Examples), i, i+1)
	if err := s.repo.UpdateRequest(ctx, req); err != nil {
		return nil, apperr.FromRepository(err, i18n.New("apagar exemplo"))
	}
	return req, nil
}

// CreateMock cria um mock de resposta fixa para o exemplo na coleção da
// requisição. Grava direto no repositório porque não envolve código nem exige
// recarga do trabalhador.
func (s *Service) CreateMock(ctx context.Context, requestID, exampleID string) (*dommock.Mock, error) {
	req, i, err := s.findExample(ctx, requestID, exampleID)
	if err != nil {
		return nil, err
	}
	m := mockFromExample(req, req.Examples[i])
	err = s.repo.CreateMock(ctx, &m)
	if errors.Is(err, dommock.ErrMockConflict) {
		// Ao criar novamente um mock do mesmo exemplo, desambigua com o próximo
		// sufixo livre sem exigir que a pessoa apague ou renomeie o anterior.
		existing, listErr := s.repo.ListMocks(ctx, req.CollectionID)
		if listErr != nil {
			return nil, apperr.FromRepository(listErr, i18n.New("criar mock"))
		}
		names := make([]string, 0, len(existing))
		for _, other := range existing {
			names = append(names, other.Name)
		}
		m.Name = dommock.UniqueName(m.Name, names)
		err = s.repo.CreateMock(ctx, &m)
	}
	if err != nil {
		return nil, apperr.FromRepository(err, i18n.New("criar mock"))
	}
	return &m, nil
}

func (s *Service) findExample(ctx context.Context, requestID, exampleID string) (*collection.Request, int, error) {
	req, err := s.GetRequest(ctx, requestID)
	if err != nil {
		return nil, 0, err
	}
	i, err := findExampleIndex(req, exampleID)
	if err != nil {
		return nil, 0, err
	}
	return req, i, nil
}

func findExampleIndex(req *collection.Request, exampleID string) (int, error) {
	i := slices.IndexFunc(req.Examples, func(e collection.Example) bool { return e.ID == exampleID })
	if i < 0 {
		return 0, apperr.Fail(apperr.NotFound, i18n.New("buscar exemplo: não encontrado"))
	}
	return i, nil
}

func validateExample(ex collection.Example) error {
	if ex.Status < 100 || ex.Status > 599 {
		return i18n.New("o status do exemplo precisa estar entre 100 e 599")
	}
	return nil
}

// exampleName usa o nome aparado ou, quando vazio, deriva do status HTTP.
func (s *Service) exampleName(ex collection.Example) string {
	if name := strings.TrimSpace(ex.Name); name != "" {
		return name
	}
	if text := strings.TrimSpace(ex.StatusText); text != "" {
		if strings.HasPrefix(text, fmt.Sprint(ex.Status)) {
			return text
		}
		return fmt.Sprintf("%d %s", ex.Status, text)
	}
	return fmt.Sprintf("%d %s", ex.Status, statusText(ex.Status))
}

// statusText mapeia códigos HTTP padrão para suas frases de motivo da RFC sem
// importar net/http na camada de aplicação.
func statusText(code int) string {
	switch code {
	case 100:
		return "Continue"
	case 101:
		return "Switching Protocols"
	case 102:
		return "Processing"
	case 103:
		return "Early Hints"
	case 200:
		return "OK"
	case 201:
		return "Created"
	case 202:
		return "Accepted"
	case 203:
		return "Non-Authoritative Information"
	case 204:
		return "No Content"
	case 205:
		return "Reset Content"
	case 206:
		return "Partial Content"
	case 207:
		return "Multi-Status"
	case 208:
		return "Already Reported"
	case 226:
		return "IM Used"
	case 300:
		return "Multiple Choices"
	case 301:
		return "Moved Permanently"
	case 302:
		return "Found"
	case 303:
		return "See Other"
	case 304:
		return "Not Modified"
	case 305:
		return "Use Proxy"
	case 307:
		return "Temporary Redirect"
	case 308:
		return "Permanent Redirect"
	case 400:
		return "Bad Request"
	case 401:
		return "Unauthorized"
	case 402:
		return "Payment Required"
	case 403:
		return "Forbidden"
	case 404:
		return "Not Found"
	case 405:
		return "Method Not Allowed"
	case 406:
		return "Not Acceptable"
	case 407:
		return "Proxy Authentication Required"
	case 408:
		return "Request Timeout"
	case 409:
		return "Conflict"
	case 410:
		return "Gone"
	case 411:
		return "Length Required"
	case 412:
		return "Precondition Failed"
	case 413:
		return "Request Entity Too Large"
	case 414:
		return "Request URI Too Long"
	case 415:
		return "Unsupported Media Type"
	case 416:
		return "Requested Range Not Satisfiable"
	case 417:
		return "Expectation Failed"
	case 418:
		return "I'm a teapot"
	case 421:
		return "Misdirected Request"
	case 422:
		return "Unprocessable Entity"
	case 423:
		return "Locked"
	case 424:
		return "Failed Dependency"
	case 425:
		return "Too Early"
	case 426:
		return "Upgrade Required"
	case 428:
		return "Precondition Required"
	case 429:
		return "Too Many Requests"
	case 431:
		return "Request Header Fields Too Large"
	case 451:
		return "Unavailable For Legal Reasons"
	case 500:
		return "Internal Server Error"
	case 501:
		return "Not Implemented"
	case 502:
		return "Bad Gateway"
	case 503:
		return "Service Unavailable"
	case 504:
		return "Gateway Timeout"
	case 505:
		return "HTTP Version Not Supported"
	case 506:
		return "Variant Also Negotiates"
	case 507:
		return "Insufficient Storage"
	case 508:
		return "Loop Detected"
	case 510:
		return "Not Extended"
	case 511:
		return "Network Authentication Required"
	default:
		return ""
	}
}

// exampleWarnings precisa rodar antes de Normalize truncar o corpo ao gravar.
func exampleWarnings(l i18n.Locale, reqName string, ex collection.Example) []shared.Warning {
	if len(ex.Body) <= collection.MaxExampleBodyBytes {
		return nil
	}
	return []shared.Warning{{
		Code: shared.CodeExamplesTruncated, Path: reqName,
		Message: i18n.T(l, "O corpo do exemplo %q passava de %d KiB e foi cortado.",
			ex.Name, collection.MaxExampleBodyBytes>>10),
	}}
}

func mockFromExample(req *collection.Request, ex collection.Example) dommock.Mock {
	m := dommock.Mock{
		CollectionID: req.CollectionID,
		Name:         req.Name + " — " + ex.Name,
		Method:       req.Method,
		Path:         dommock.PathFromURL(req.URL),
		Status:       ex.Status,
		Body:         ex.Body,
		Headers:      []shared.KeyValue{},
		Enabled:      true,
	}
	for _, h := range ex.Headers {
		if slices.ContainsFunc(framingHeaders, func(n string) bool { return strings.EqualFold(n, h.Key) }) {
			continue
		}
		if strings.EqualFold(h.Key, "Content-Type") && h.Enabled && m.ContentType == "" {
			m.ContentType = h.Value
		}
		m.Headers = append(m.Headers, h)
	}
	if m.ContentType == "" {
		m.ContentType = contentTypeForLanguage(ex.Language)
	}
	return m
}

func contentTypeForLanguage(lang string) string {
	switch strings.ToLower(lang) {
	case "json":
		return "application/json"
	case "xml":
		return "application/xml"
	case "html":
		return "text/html; charset=utf-8"
	case "text":
		return "text/plain; charset=utf-8"
	}
	return ""
}
