package transfer

import (
	"context"
	"fmt"

	"github.com/lasfh/resqui/internal/adapter/outbound/format/importer"
	"github.com/lasfh/resqui/internal/adapter/outbound/format/portable"
	"github.com/lasfh/resqui/internal/adapter/outbound/format/postman"
	"github.com/lasfh/resqui/internal/application/apperr"
	"github.com/lasfh/resqui/internal/application/dto"
	domcol "github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/flow"
	"github.com/lasfh/resqui/internal/domain/i18n"
	domsvc "github.com/lasfh/resqui/internal/domain/service"
	"github.com/lasfh/resqui/internal/domain/transfer"
)

// Exportação e importação de coleções no formato portátil.

const (
	formatResqui  = "resqui"
	formatPostman = "postman"
)

// ExportedCollection representa o arquivo pronto para download (apenas Document
// ou Content é preenchido).
type ExportedCollection struct {
	Filename string
	Document *portable.Collection
	Content  []byte
	Warnings []portable.Warning
}

// ExportCollection exporta a coleção no formato Resqui (padrão) ou Postman v2.1.
// Chamadas MCP omitem serviços em contêiner para não expor segredos.
func (s *Service) ExportCollection(ctx context.Context, id, format string, viaMCP bool) (ExportedCollection, error) {
	if format == "" {
		format = formatResqui
	}
	if format != formatResqui && format != formatPostman {
		return ExportedCollection{}, apperr.Fail(apperr.InvalidInput,
			i18n.Errorf("formato de exportação desconhecido: use %q ou %q", formatResqui, formatPostman))
	}

	// Cliente MCP não recebe serviços em contêiner (suas variáveis podem conter segredos).
	doc, col, err := s.portableDocument(ctx, id, !viaMCP)
	if err != nil {
		return ExportedCollection{}, err
	}

	if format == formatResqui {
		return ExportedCollection{
			Filename: safeFilename(col.Name, i18n.Tc(ctx, "colecao")) + ".resqui.json",
			Document: &doc,
		}, nil
	}

	content, warnings, err := s.export(doc, postman.ExportOptions{
		ID: col.ID,
		// O Postman guarda no src de um campo de arquivo só o nome: o conteúdo
		// fica no Resqui, e a interface avisa isso.
		FileName: func(fileID string) string {
			if f, err := s.repo.GetFile(ctx, fileID); err == nil {
				return f.Name
			}
			return ""
		},
	})
	if err != nil {
		// A resposta leva só a frase; a causa vai para o log de quem responde.
		return ExportedCollection{}, fmt.Errorf("%w: %w",
			apperr.Fail(apperr.Internal, i18n.New("falha interna ao exportar a coleção")), err)
	}
	return ExportedCollection{
		Filename: safeFilename(col.Name, i18n.Tc(ctx, "colecao")) + ".postman_collection.json",
		Content:  content,
		Warnings: warnings,
	}, nil
}

// portableDocument lê a coleção inteira do banco e monta a árvore portátil.
// withServices diz se os serviços em contêiner vão junto (com eles, o arquivo é
// do formato 3).
func (s *Service) portableDocument(ctx context.Context, id string, withServices bool) (portable.Collection, *domcol.Collection, error) {
	col, err := s.repo.GetCollection(ctx, id)
	if err != nil {
		return portable.Collection{}, nil, apperr.FromRepository(err, i18n.New("buscar coleção"))
	}
	folders, err := s.repo.ListFolders(ctx, id)
	if err != nil {
		return portable.Collection{}, nil, apperr.FromRepository(err, i18n.New("listar pastas"))
	}
	requests, err := s.repo.ListRequests(ctx, id)
	if err != nil {
		return portable.Collection{}, nil, apperr.FromRepository(err, i18n.New("listar requisições"))
	}
	envs, err := s.repo.ListEnvironments(ctx, id)
	if err != nil {
		return portable.Collection{}, nil, apperr.FromRepository(err, i18n.New("listar ambientes"))
	}
	mocks, err := s.repo.ListMocks(ctx, id)
	if err != nil {
		return portable.Collection{}, nil, apperr.FromRepository(err, i18n.New("listar mocks"))
	}
	flows, err := s.repo.ListFlows(ctx, id)
	if err != nil {
		return portable.Collection{}, nil, apperr.FromRepository(err, i18n.New("listar fluxos"))
	}
	// O estado inicial dos mocks com código mora na configuração do mock da
	// coleção, e viaja com eles.
	mockCfg, err := s.repo.GetMockConfig(ctx, id)
	if err != nil {
		return portable.Collection{}, nil, apperr.FromRepository(err, i18n.New("buscar configuração do mock"))
	}
	var services []domsvc.MockService
	if withServices {
		// Com o conteúdo dos arquivos: o serviço viaja com o código dele. O
		// erro do repositório já diz o que falhou ("listar serviços: …"), e
		// uma listagem não tem não encontrado.
		if services, err = s.repo.ListServices(ctx, id, true); err != nil {
			return portable.Collection{}, nil, apperr.Fail(apperr.Internal, err)
		}
	}
	// Usa collection.BuildTree para preservar a mesma ordem de exibição da UI.
	doc := portable.Export(portable.Source{
		Collection: col, Folders: folders, Requests: requests,
		Environments: envs, Mocks: mocks, MockSeed: mockCfg.Seed, Flows: flows,
		Services: services,
	}, domcol.BuildTree(folders, requests))
	return doc, col, nil
}

// ImportCollection grava uma coleção (Resqui, Postman ou OpenAPI) em uma única
// transação. Coleções trazidas com origem collection.OriginMCP ou viaMCP=true
// nascem não confiáveis (sem scripts nem globais até aprovação).
func (s *Service) ImportCollection(ctx context.Context, raw []byte, file, origin string, viaMCP bool) (dto.ImportResult, error) {
	// O erro do conteúdo do arquivo, conferido antes de qualquer gravação, é
	// entrada inválida, e a frase dele já diz o que corrigir. O resto é
	// defeito de um conversor: vai para o log de quem responde e volta como
	// falha do servidor, sem detalhe, para não culpar o arquivo por um erro
	// nosso.
	// O que a conversão inventa para o que veio sem nome fica gravado no
	// idioma de quem importou: é o nome que ele vê na árvore.
	parsed, err := s.load(raw, BaseFilename(file), i18n.FromContext(ctx))
	if err != nil {
		if importer.IsContentError(err) {
			return dto.ImportResult{}, apperr.Fail(apperr.InvalidInput, err)
		}
		return dto.ImportResult{}, fmt.Errorf("%w: %w",
			apperr.Fail(apperr.Internal, i18n.New("falha interna ao importar o arquivo")), err)
	}
	doc, warnings := parsed.Collection, parsed.Warnings

	next := doc.ToCollection()
	// O header do cliente MCP (que chega aqui como viaMCP) vale tanto quanto
	// a origem informada: um cliente que esquecesse um dos dois não pode criar
	// uma coleção confiável.
	if origin == domcol.OriginMCP || viaMCP {
		next.Origin = domcol.OriginMCP
	}
	imp := &transfer.Import{Collection: &next, Items: BuildImportTree(doc.Items, nil)}
	// A chave da operação que o conversor OpenAPI dá a cada requisição só
	// serve à coleção sincronizada com o arquivo: a importada é comum.
	clearSourceKeys(imp.Items)
	for _, e := range doc.Environments {
		imp.Environments = append(imp.Environments, e.ToEnvironment())
	}
	for _, m := range doc.Mocks {
		imp.Mocks = append(imp.Mocks, m.ToMock())
	}
	imp.MockSeed = doc.MockSeed
	// Os serviços em contêiner entram desligados e não aprovados (ToService, e
	// o repositório garante de novo): nem a pessoa que importa pela tela nem o
	// MCP aprovam o que veio de arquivo. O aviso diz isso a quem importou.
	for _, svc := range doc.Services {
		imp.Services = append(imp.Services, svc.ToService())
	}
	warnings = append(warnings, portable.ServiceWarnings(doc.Services)...)
	// Os passos apontam para as requisições pelo caminho, a mesma Ref que a
	// árvore acima deu a cada uma; o repositório religa pelo id depois de
	// gravá-las.
	for _, f := range doc.Flows {
		fl := transfer.ImportFlow{Flow: &flow.Flow{Name: f.Name, Description: f.Description}}
		for _, step := range f.Steps {
			fl.Steps = append(fl.Steps, transfer.ImportFlowStep{
				Name: step.Name, Disabled: step.Disabled, ContinueOnError: step.ContinueOnError,
				DelayMS: step.DelayMS, Captures: step.Captures,
				RequestRef: step.Request,
			})
		}
		imp.Flows = append(imp.Flows, fl)
	}

	// Uma transação só: ou a coleção chega inteira, ou o banco fica como
	// estava — nada de coleção pela metade aparecendo para quem lista.
	res, err := s.repo.ImportCollection(ctx, imp)
	if err != nil {
		return dto.ImportResult{}, apperr.FromRepository(err, i18n.New("importar coleção"))
	}
	// Um passo cuja requisição não veio no arquivo é descartado, e quem
	// importou precisa saber que o fluxo chegou incompleto em vez de descobrir
	// na primeira execução.
	for _, step := range res.MissingSteps {
		warnings = append(warnings, portable.Warning{
			Code: portable.CodeFlowStepMissing, Path: step.RequestRef,
			Message: i18n.Tc(ctx, "o fluxo %q perdeu um passo: nenhuma requisição em %q.", step.Flow, step.RequestRef),
		})
	}

	folders, requests := portable.CountNodes(doc.Items)
	// Os avisos dos conversores guardam a frase como erro do i18n: saem aqui
	// no idioma de quem importou, com o mesmo código e o mesmo caminho.
	warnings = portable.Localize(apperr.NonNilSlice(warnings), i18n.FromContext(ctx))
	return dto.ImportResult{
		Collection:     imp.Collection,
		Source:         parsed.Source,
		Folders:        folders,
		Requests:       requests,
		Warnings:       portable.Messages(warnings),
		WarningDetails: warnings,
	}, nil
}

// clearSourceKeys apaga a SourceKey de toda requisição da árvore.
func clearSourceKeys(nodes []transfer.ImportNode) {
	for _, node := range nodes {
		if node.Request != nil {
			node.Request.SourceKey = ""
		}
		clearSourceKeys(node.Children)
	}
}
