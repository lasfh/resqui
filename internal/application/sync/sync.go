// Package sync gerencia coleções sincronizadas com documentos OpenAPI salvos
// em disco (o servidor não lê arquivos: o path é apenas rótulo). Coleções
// vinculadas são somente leitura nos itens originados do arquivo, com trava
// centralizada em lock.go.
package sync

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/lasfh/resqui/internal/adapter/outbound/format/importer"
	"github.com/lasfh/resqui/internal/adapter/outbound/format/openapi"
	"github.com/lasfh/resqui/internal/adapter/outbound/format/portable"
	"github.com/lasfh/resqui/internal/application/apperr"
	"github.com/lasfh/resqui/internal/application/dto"
	apptransfer "github.com/lasfh/resqui/internal/application/transfer"
	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/i18n"
	"github.com/lasfh/resqui/internal/domain/shared"
	"github.com/lasfh/resqui/internal/domain/transfer"
)

type syncRepo interface {
	SyncCollection(ctx context.Context, in *transfer.SyncInput) (transfer.SyncResult, error)
	UnlinkCollection(ctx context.Context, id string) (*collection.Collection, error)
	GetCollection(ctx context.Context, id string) (*collection.Collection, error)
	GetFolder(ctx context.Context, id string) (*collection.Folder, error)
	GetRequest(ctx context.Context, id string) (*collection.Request, error)
}

// MaxDocumentBytes é o maior documento aceito na sincronização (32 MiB).
const MaxDocumentBytes = 32 << 20

// syncVersion entra no hash do conteúdo para forçar nova conversão
// quando o formato gerado pelo conversor mudar em uma nova versão do Resqui.
const syncVersion = "3"

var (
	errSyncMissingKey      = i18n.New("informe a chave do arquivo em key")
	errSyncMissingContent  = i18n.New("informe o conteúdo do documento em content")
	errFileKeyTooLong      = i18n.Errorf("a chave do arquivo passa de %d bytes", collection.MaxSourceKeyBytes)
	errFilePathTooLong     = i18n.Errorf("o caminho do arquivo passa de %d bytes", collection.MaxSourcePathBytes)
	errLinkHasControlChars = i18n.New("a chave e o caminho do arquivo precisam ser texto sem caracteres de controle")
	errOpenAPIOnly         = i18n.New("a sincronização aceita só documentos OpenAPI 3.x ou Swagger 2.0")
	errSyncFromMCP         = i18n.New("sincronizar uma coleção com um arquivo é da extensão do editor, não de um agente")
)

// Service coordena a sincronização de coleções; seguro para uso concorrente
// (a unicidade por arquivo é garantida pela transação do repositório).
type Service struct {
	repo syncRepo
	load func(raw []byte, fileName string, l i18n.Locale) (importer.Result, error)
}

func NewService(repo syncRepo) *Service {
	return &Service{repo: repo, load: importer.LoadNamedLocalized}
}

// CheckClient recusa chamadas MCP antes da leitura do corpo: coleções
// sincronizadas nascem confiáveis (seria um atalho para agentes).
func (s *Service) CheckClient(_ context.Context, fromMCP bool) error {
	if fromMCP {
		return apperr.Fail(apperr.Forbidden, errSyncFromMCP)
	}
	return nil
}

// Sync cria ou atualiza a coleção vinculada ao arquivo. Ordem de validação:
// cliente MCP → envelope → leitura/conversão → formato OpenAPI → repositório.
func (s *Service) Sync(ctx context.Context, req dto.SyncRequest, fromMCP bool) (dto.SyncResponse, error) {
	if err := s.CheckClient(ctx, fromMCP); err != nil {
		return dto.SyncResponse{}, err
	}
	if err := validateSyncRequest(&req); err != nil {
		return dto.SyncResponse{}, err
	}

	// O mesmo importador da importação comum, para a coleção sincronizada ser
	// idêntica à importada do mesmo arquivo.
	l := i18n.FromContext(ctx)
	loaded, err := s.load([]byte(req.Content), apptransfer.BaseFilename(req.Path), l)
	if err != nil {
		if importer.IsContentError(err) {
			return dto.SyncResponse{}, apperr.Fail(apperr.Unprocessable, err)
		}
		// O que não é erro do conteúdo é defeito de um conversor: a resposta
		// leva só a frase, e a causa vai para o log de quem responde.
		return dto.SyncResponse{}, fmt.Errorf("%w: %w",
			apperr.Fail(apperr.Internal, i18n.New("falha interna ao importar o arquivo")), err)
	}
	// Coleção do Postman ou do Resqui não tem operação com identidade estável
	// para casar entre uma versão e outra; o vínculo é só com o documento da API.
	if loaded.Kind != portable.KindOpenAPI {
		return dto.SyncResponse{}, apperr.Fail(apperr.Unprocessable, errOpenAPIOnly)
	}
	doc := loaded.Collection
	in := &transfer.SyncInput{
		Key: req.Key, PreviousKey: req.PreviousKey, Path: req.Path,
		Hash:       hashDocument(req.Content),
		Collection: doc.ToCollection(),
		Items:      apptransfer.BuildImportTree(doc.Items, nil),
		Unreadable: openapi.UnreadableOperations(loaded.Warnings),
		// Só um false explícito: o pedido sem o campo cria, como sempre.
		OnlyExisting: req.Create != nil && !*req.Create,
	}
	for _, e := range doc.Environments {
		in.Environments = append(in.Environments, e.ToEnvironment())
	}
	res, err := s.repo.SyncCollection(ctx, in)
	if errors.Is(err, shared.ErrSourceConflict) {
		return dto.SyncResponse{}, apperr.Fail(apperr.Conflict, err)
	}
	if errors.Is(err, shared.ErrSourceNotLinked) {
		return dto.SyncResponse{}, apperr.Fail(apperr.NotFound, err)
	}
	if errors.Is(err, shared.ErrSourceOperationUnreadable) {
		return dto.SyncResponse{}, apperr.Fail(apperr.Unprocessable, i18n.Errorf(
			"a sincronização não lê %s no documento (não é um objeto, ou aponta para outro arquivo): corrija o arquivo; a coleção continua na última versão válida",
			unreadableOperations(loaded.Warnings)))
	}
	if err != nil {
		return dto.SyncResponse{}, apperr.FromRepository(err, i18n.New("sincronizar coleção"))
	}

	out := dto.SyncResponse{
		Collection: res.Collection, Created: res.Created, Unchanged: res.Unchanged,
		Requests: dto.RequestCounts{
			Added: res.RequestsAdded, Updated: res.RequestsUpdated,
			Removed: res.RequestsRemoved, Total: res.RequestsTotal,
		},
		Folders: dto.FolderCounts{
			Added: res.FoldersAdded, Removed: res.FoldersRemoved, Total: res.FoldersTotal,
		},
		VariablesAdded:  append([]string{}, res.VariablesAdded...),
		OrphanFlowSteps: []dto.OrphanFlowSteps{},
		Warnings:        portable.Messages(portable.Localize(apperr.NonNilSlice(loaded.Warnings), l)),
	}
	for _, o := range res.OrphanFlowSteps {
		out.OrphanFlowSteps = append(out.OrphanFlowSteps, dto.OrphanFlowSteps{FlowID: o.FlowID, FlowName: o.FlowName, Steps: o.Steps})
	}
	return out, nil
}

// validateSyncRequest valida envelope (apperr.InvalidInput) e teto
// de tamanho (apperr.TooLarge) antes da conversão.
func validateSyncRequest(p *dto.SyncRequest) error {
	if strings.TrimSpace(p.Key) == "" {
		return apperr.Fail(apperr.InvalidInput, errSyncMissingKey)
	}
	if strings.TrimSpace(p.Content) == "" {
		return apperr.Fail(apperr.InvalidInput, errSyncMissingContent)
	}
	if len(p.Key) > collection.MaxSourceKeyBytes || len(p.PreviousKey) > collection.MaxSourceKeyBytes {
		return apperr.Fail(apperr.InvalidInput, errFileKeyTooLong)
	}
	if len(p.Path) > collection.MaxSourcePathBytes {
		return apperr.Fail(apperr.InvalidInput, errFilePathTooLong)
	}
	// O caminho aparece na tela e na mensagem da trava; a chave volta no JSON.
	// Nenhum dos dois tem por que carregar quebra de linha ou byte inválido.
	for _, v := range []string{p.Key, p.PreviousKey, p.Path} {
		if !isLabelText(v) {
			return apperr.Fail(apperr.InvalidInput, errLinkHasControlChars)
		}
	}
	if len(p.Content) > MaxDocumentBytes {
		return apperr.Fail(apperr.TooLarge, i18n.Errorf("o documento passa do limite de %d MiB", MaxDocumentBytes>>20))
	}
	return nil
}

// unreadableOperations lista, para a recusa, as operações e os caminhos que a
// conversão não conseguiu ler ("GET /pets/{id}, /lojas"), como o documento os
// escreve — os primeiros, que a frase é para ler, não um relatório.
func unreadableOperations(warnings []portable.Warning) string {
	const limit = 5
	var paths []string
	for _, w := range warnings {
		if w.Code != openapi.CodeOperationInvalid || slices.Contains(paths, w.Path) {
			continue
		}
		if len(paths) == limit {
			return strings.Join(paths, ", ") + ", …"
		}
		paths = append(paths, w.Path)
	}
	return strings.Join(paths, ", ")
}

// isLabelText diz se v é UTF-8 válido e sem caracteres de controle.
func isLabelText(v string) bool {
	return utf8.ValidString(v) && !strings.ContainsFunc(v, unicode.IsControl)
}

// hashDocument resume o conteúdo para a próxima sincronização saber que
// nada mudou. A versão da conversão entra junto (ver syncVersion).
func hashDocument(content string) string {
	h := sha256.New()
	h.Write([]byte(syncVersion))
	h.Write([]byte{0})
	h.Write([]byte(content))
	return hex.EncodeToString(h.Sum(nil))
}

// Unlink desfaz o vínculo da coleção com o arquivo: ela vira comum,
// editável, e é devolvida como ficou. Idempotente.
func (s *Service) Unlink(ctx context.Context, id string) (*collection.Collection, error) {
	c, err := s.repo.UnlinkCollection(ctx, id)
	if err != nil {
		return nil, apperr.FromRepository(err, i18n.New("desvincular coleção"))
	}
	return c, nil
}
