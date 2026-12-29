// Package transfer reúne importação e exportação de coleções, ambientes,
// globais e cURL. Os conversores ficam em internal/adapter/outbound/format/.
// Geração de código está em internal/application/codegen e exemplos em
// internal/application/example.
package transfer

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/lasfh/resqui/internal/adapter/outbound/format/curl"
	"github.com/lasfh/resqui/internal/adapter/outbound/format/importer"
	"github.com/lasfh/resqui/internal/adapter/outbound/format/portable"
	"github.com/lasfh/resqui/internal/adapter/outbound/format/postman"
	"github.com/lasfh/resqui/internal/application/apperr"
	"github.com/lasfh/resqui/internal/application/dto"
	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/environment"
	"github.com/lasfh/resqui/internal/domain/flow"
	"github.com/lasfh/resqui/internal/domain/i18n"
	"github.com/lasfh/resqui/internal/domain/mock"
	domsvc "github.com/lasfh/resqui/internal/domain/service"
	"github.com/lasfh/resqui/internal/domain/shared"
	"github.com/lasfh/resqui/internal/domain/transfer"
)

type transferRepo interface {
	GetCollection(ctx context.Context, id string) (*collection.Collection, error)
	ListFolders(ctx context.Context, collectionID string) ([]*collection.Folder, error)
	ListRequests(ctx context.Context, collectionID string) ([]*collection.Request, error)
	ListEnvironments(ctx context.Context, collectionID string) ([]*environment.Environment, error)
	ListMocks(ctx context.Context, collectionID string) ([]*mock.Mock, error)
	ListFlows(ctx context.Context, collectionID string) ([]*flow.Flow, error)
	GetMockConfig(ctx context.Context, collectionID string) (mock.MockConfig, error)
	ListServices(ctx context.Context, collectionID string, withContent bool) ([]domsvc.MockService, error)
	GetFile(ctx context.Context, id string) (*environment.UploadedFile, error)
	ImportCollection(ctx context.Context, imp *transfer.Import) (transfer.ImportResult, error)
	CreateEnvironment(ctx context.Context, e *environment.Environment) error
	GetEnvironment(ctx context.Context, id string) (*environment.Environment, error)
	MergeGlobalVariables(ctx context.Context, patches []shared.VariablePatch) (*shared.MergeResult, error)
	GetGlobals(ctx context.Context) (environment.Globals, error)
}

// Service tem as regras da importação e da exportação. Não guarda estado: é
// um só por servidor e atende vários pedidos ao mesmo tempo sem exclusão
// mútua nenhuma — o que tem de ser inteiro (a coleção importada, a mesclagem
// das globais) é uma transação do repositório.
type Service struct {
	repo transferRepo
	// load lê um arquivo e o converte em coleção: é sempre
	// importer.LoadNamedLocalized. Fica num campo, como os dois de baixo,
	// para o teste poder simular um defeito do conversor — a falha que não se
	// provoca com arquivo nenhum, e que aqui tem resposta própria (a frase
	// genérica, com a causa só no log).
	load func(raw []byte, fileName string, l i18n.Locale) (importer.Result, error)
	// export escreve a coleção na Collection v2.1 do Postman: é sempre
	// postman.Export.
	export func(c portable.Collection, opts postman.ExportOptions) ([]byte, []portable.Warning, error)
	// writeGlobals escreve as globais no formato do Postman: é sempre
	// postman.WriteGlobals.
	writeGlobals func(vars []shared.KeyValue, opts postman.WriteOptions) ([]byte, error)
}

// NewService devolve o serviço sobre o repositório.
func NewService(repo transferRepo) *Service {
	return &Service{
		repo: repo,
		load: importer.LoadNamedLocalized, export: postman.Export, writeGlobals: postman.WriteGlobals,
	}
}

// DetectImport diz o que um arquivo é, sem gravar nada. O que não se
// reconhece não é recusado: "não sei o que é" é a resposta, e não um erro do
// pedido — a interface mostra a frase e segue com os outros arquivos. O erro
// está na assinatura pela forma dos métodos do serviço, e é sempre nil.
func (s *Service) DetectImport(ctx context.Context, raw []byte) (dto.Detection, error) {
	d, err := portable.Detect(raw)
	if err != nil {
		d = portable.Detection{Kind: portable.KindUnknown}
	}
	// A detecção do formato só reconhece o `curl ` no começo; curl.IsCommand
	// aceita também o prompt e o caminho do programa. Só vale quando nada mais
	// reconheceu o conteúdo, para um JSON nunca virar comando por acaso.
	if d.Kind == portable.KindUnknown && curl.IsCommand(string(raw)) {
		d.Kind = portable.KindCurl
	}

	out := dto.Detection{Kind: d.Kind, Name: d.Name}
	switch d.Kind {
	case portable.KindPostmanCollectionV1, portable.KindUnknown:
		// A frase é a mesma que a importação daria, para as duas rotas nunca
		// discordarem sobre o motivo da recusa — no idioma de quem pediu,
		// como a resposta de erro da importação.
		l := i18n.FromContext(ctx)
		_, err := importer.Load(raw)
		if rejected, ok := errors.AsType[*importer.NotCollectionError](err); ok {
			out.Message = i18n.Localize(rejected, l)
		} else if err != nil && importer.IsContentError(err) {
			out.Message = i18n.Localize(err, l)
		}
	}
	return out, nil
}

// ImportCurl lê um comando cURL e devolve o rascunho da requisição, com os
// avisos do que não coube (a lista nunca sai nula). Nunca lê arquivo local:
// `-d @corpo.json` vira um aviso, e o caminho fica para a pessoa escolher.
func (s *Service) ImportCurl(ctx context.Context, command string) (dto.CurlImport, error) {
	if strings.TrimSpace(command) == "" {
		return dto.CurlImport{}, apperr.Fail(apperr.InvalidInput, i18n.New("informe o comando cURL"))
	}
	req, warnings, err := curl.ParseLocalized(command, i18n.FromContext(ctx))
	if errors.Is(err, curl.ErrTooLarge) {
		return dto.CurlImport{}, apperr.Fail(apperr.TooLarge, err)
	}
	if err != nil {
		// Todo erro de Parse é do comando, nunca do servidor.
		return dto.CurlImport{}, apperr.Fail(apperr.InvalidInput, err)
	}
	return dto.CurlImport{Request: req, Warnings: apperr.NonNilSlice(warnings)}, nil
}

// GetCollection devolve a coleção em que um ambiente vai ser importado. É a
// busca que vem antes de o arquivo ser lido — a que recusa a coleção que não
// existe —, e a coleção que ela devolve é a que ImportEnvironment recebe.
func (s *Service) GetCollection(ctx context.Context, id string) (*collection.Collection, error) {
	c, err := s.repo.GetCollection(ctx, id)
	if err != nil {
		return nil, apperr.FromRepository(err, i18n.New("buscar coleção"))
	}
	return c, nil
}

// ImportEnvironment cria sempre um novo ambiente na coleção (sem mesclar com
// existentes). Não relê col: remoção concorrente falha na gravação.
func (s *Service) ImportEnvironment(ctx context.Context, col *collection.Collection, raw []byte) (dto.EnvironmentImport, error) {
	parsed, warnings, err := postman.ReadEnvironmentLocalized(raw, i18n.FromContext(ctx))
	if err != nil {
		// O leitor só falha pelo conteúdo: formato, escopo trocado, sem values.
		return dto.EnvironmentImport{}, apperr.Fail(apperr.InvalidInput, err)
	}
	env := parsed.ToEnvironment()
	env.CollectionID = col.ID
	if err := s.repo.CreateEnvironment(ctx, &env); err != nil {
		return dto.EnvironmentImport{}, apperr.FromRepository(err, i18n.New("criar ambiente"))
	}
	warnings = portable.Localize(apperr.NonNilSlice(warnings), i18n.FromContext(ctx))
	return dto.EnvironmentImport{
		Environment: &env, Warnings: portable.Messages(warnings), WarningDetails: warnings,
	}, nil
}

// ExportedFile é um arquivo pronto para baixar: o que as exportações de
// ambiente e de globais devolvem a quem responde. Não é um JSON da API — é o
// arquivo como o conversor o escreveu, com o nome que ele leva —, e por isso
// os campos não têm nome JSON.
type ExportedFile struct {
	// Filename é o nome do arquivo, com a extensão do formato. Já vem seguro: sem
	// separador de caminho, sem controle e com tamanho limitado.
	Filename string
	// Content é o arquivo inteiro.
	Content []byte
}

// ExportEnvironment devolve o ambiente como arquivo no formato do Postman,
// com o nome que o arquivo leva. Os valores vão em texto claro, como em todo
// arquivo de ambiente do Postman: a interface avisa isso antes de oferecer o
// botão.
func (s *Service) ExportEnvironment(ctx context.Context, id string) (ExportedFile, error) {
	env, err := s.repo.GetEnvironment(ctx, id)
	if err != nil {
		return ExportedFile{}, apperr.FromRepository(err, i18n.New("buscar ambiente"))
	}
	content, err := postman.WriteEnvironment(
		portable.Environment{Name: env.Name, Variables: env.Variables},
		postman.WriteOptions{ID: env.ID},
	)
	if err != nil {
		// A resposta leva só a frase; a causa vai para o log de quem responde.
		return ExportedFile{}, fmt.Errorf("%w: %w",
			apperr.Fail(apperr.Internal, i18n.New("falha interna ao exportar o ambiente")), err)
	}
	return ExportedFile{
		Filename: safeFilename(env.Name, i18n.Tc(ctx, "ambiente")) + ".postman_environment.json",
		Content:  content,
	}, nil
}

// ImportGlobals mescla (em transação) as globais do arquivo Postman sem apagar
// as ausentes e relê o estado final fora da transação.
func (s *Service) ImportGlobals(ctx context.Context, raw []byte) (dto.GlobalsImport, error) {
	vars, warnings, err := postman.ReadGlobals(raw)
	if err != nil {
		return dto.GlobalsImport{}, apperr.Fail(apperr.InvalidInput, err)
	}
	patches := make([]shared.VariablePatch, 0, len(vars))
	for _, v := range vars {
		enabled, description := v.Enabled, v.Description
		p := shared.VariablePatch{Key: v.Key, Value: v.Value, Enabled: &enabled, Description: &description}
		// Só marca, nunca desmarca: um arquivo que traz como "default" uma
		// global que a pessoa marcou aqui não pode fazer o valor dela aparecer
		// na tela. A marca vai na mesma escrita do valor, dentro da transação.
		if v.Secret {
			secret := true
			p.Secret = &secret
		}
		patches = append(patches, p)
	}
	merged, err := s.repo.MergeGlobalVariables(ctx, patches)
	if err != nil {
		return dto.GlobalsImport{}, apperr.FromRepository(err, i18n.New("importar globais"))
	}
	globals, err := s.repo.GetGlobals(ctx)
	if err != nil {
		return dto.GlobalsImport{}, apperr.FromRepository(err, i18n.New("buscar globais"))
	}
	warnings = portable.Localize(apperr.NonNilSlice(warnings), i18n.FromContext(ctx))
	return dto.GlobalsImport{
		Globals: globals,
		Report: dto.GlobalsReport{
			MergeReport: merged.Report, Warnings: portable.Messages(warnings), WarningDetails: warnings,
		},
	}, nil
}

// ExportGlobals devolve as globais como arquivo no formato do Postman, com o
// nome que o arquivo leva — sempre o mesmo, em qualquer idioma.
func (s *Service) ExportGlobals(ctx context.Context) (ExportedFile, error) {
	globals, err := s.repo.GetGlobals(ctx)
	if err != nil {
		return ExportedFile{}, apperr.FromRepository(err, i18n.New("buscar globais"))
	}
	content, err := s.writeGlobals(globals.Variables, postman.WriteOptions{})
	if err != nil {
		// A resposta leva só a frase; a causa vai para o log de quem responde.
		return ExportedFile{}, fmt.Errorf("%w: %w",
			apperr.Fail(apperr.Internal, i18n.New("falha interna ao exportar as globais")), err)
	}
	return ExportedFile{Filename: "globais.postman_globals.json", Content: content}, nil
}

// maxFilenameLength é quantos caracteres do nome de uma coleção ou ambiente
// entram no nome do arquivo baixado. Nomes enormes quebram sistemas de
// arquivos e cabeçalhos; o começo basta para reconhecer o arquivo.
const maxFilenameLength = 100

// safeFilename faz de um nome livre — o de uma coleção, que pode ter vindo de
// um arquivo de terceiros — um nome de arquivo seguro: sem separador de
// caminho, sem caractere que os sistemas recusam, sem controles nem marcas de
// direção do Unicode (que fariam "fdp.exe" aparecer como outra coisa), sem
// ponto no começo (arquivo oculto) e com tamanho limitado. Vazio vira fallback.
func safeFilename(name, fallback string) string {
	var b strings.Builder
	n := 0
	for _, r := range name {
		if n == maxFilenameLength {
			break
		}
		switch {
		case r == utf8.RuneError, unicode.In(r, unicode.Cc, unicode.Cf, unicode.Zl, unicode.Zp):
			r = '_'
		case strings.ContainsRune(`/\:*?"<>|`, r):
			r = '_'
		}
		b.WriteRune(r)
		n++
	}
	clean := strings.Trim(strings.TrimSpace(b.String()), ".")
	clean = strings.TrimSpace(clean)
	if clean == "" {
		return fallback
	}
	return clean
}
