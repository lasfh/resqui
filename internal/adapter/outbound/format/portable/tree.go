package portable

import (
	"slices"
	"strings"

	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/environment"
	"github.com/lasfh/resqui/internal/domain/flow"
	"github.com/lasfh/resqui/internal/domain/mock"
	"github.com/lasfh/resqui/internal/domain/service"
)

// Source é o que o banco tem de uma coleção, já lido. Export não fala com o
// banco: quem chama lê e entrega, e este pacote continua sem depender do
// repositório.
type Source struct {
	Collection   *collection.Collection
	Folders      []*collection.Folder
	Requests     []*collection.Request
	Environments []*environment.Environment
	Mocks        []*mock.Mock
	// MockSeed é o estado inicial dos mocks com código (mock.MockConfig.Seed).
	MockSeed string
	Flows    []*flow.Flow
	// Services são os serviços em contêiner da coleção, com o conteúdo dos
	// arquivos (repository.ListServices com withContent), na ordem da tela.
	Services []service.MockService
}

// Export monta o documento portátil de uma coleção. tree é a árvore já
// ordenada como a tela a mostra — só ID e Type de cada nó são lidos —, para que
// exista uma ordenação só no projeto e o arquivo saia na ordem que a pessoa
// vê, com pastas e requisições intercaladas como estão.
func Export(src Source, tree []*collection.TreeNode) Collection {
	folderMap := make(map[string]*collection.Folder, len(src.Folders))
	for _, f := range src.Folders {
		folderMap[f.ID] = f
	}
	requestMap := make(map[string]*collection.Request, len(src.Requests))
	for _, r := range src.Requests {
		requestMap[r.ID] = r
	}

	environments := make([]Environment, 0, len(src.Environments))
	for _, e := range src.Environments {
		environments = append(environments, Environment{Name: e.Name, Variables: e.Variables})
	}
	mocks := make([]Mock, 0, len(src.Mocks))
	for _, m := range src.Mocks {
		mocks = append(mocks, Mock{
			Name: m.Name, Method: m.Method, Path: m.Path, Status: m.Status, Headers: m.Headers,
			Body: m.Body, ContentType: m.ContentType, DelayMS: m.DelayMS,
			Kind: m.Kind, Code: m.Code, Enabled: m.Enabled,
		})
	}
	paths := RequestPaths(src.Folders, src.Requests)
	flows := make([]Flow, 0, len(src.Flows))
	for _, f := range src.Flows {
		flows = append(flows, Flow{
			Name: f.Name, Description: f.Description, Steps: exportSteps(f.Steps, paths),
		})
	}

	// O formato só sobe para a 3 quando há serviço: sem ele, o arquivo é o
	// mesmo de antes, e um Resqui anterior continua lendo.
	format := Format
	var services []Service
	if len(src.Services) > 0 {
		format = FormatServices
		services = make([]Service, 0, len(src.Services))
		for _, svc := range src.Services {
			services = append(services, ServiceFrom(svc))
		}
	}

	c := src.Collection
	auth, opts := c.Auth, c.Options
	return Collection{
		Format:       format,
		Name:         c.Name,
		Description:  c.Description,
		Auth:         &auth,
		Headers:      c.Headers,
		Variables:    c.Variables,
		Options:      &opts,
		Scripts:      c.Scripts,
		Environments: environments,
		Mocks:        mocks,
		MockSeed:     src.MockSeed,
		Services:     services,
		Flows:        flows,
		Items:        exportLevel(tree, folderMap, requestMap),
	}
}

// exportLevel converte um nível da árvore ordenada. Nó cujo id não está nas
// listas — não deveria acontecer, a árvore sai delas — é deixado de fora.
func exportLevel(nodes []*collection.TreeNode, folderMap map[string]*collection.Folder, requestMap map[string]*collection.Request) []Node {
	out := []Node{}
	for _, n := range nodes {
		switch n.Type {
		case TypeFolder:
			f, ok := folderMap[n.ID]
			if !ok {
				continue
			}
			node := FolderNode(f)
			node.Children = exportLevel(n.Children, folderMap, requestMap)
			out = append(out, node)
		case TypeRequest:
			if r, ok := requestMap[n.ID]; ok {
				out = append(out, RequestNode(r))
			}
		}
	}
	return out
}

// FolderNode descreve uma pasta, sem os filhos.
func FolderNode(f *collection.Folder) Node {
	auth := f.Auth
	if auth.Type == "" {
		auth.Type = collection.AuthInherit
	}
	return Node{
		Type: TypeFolder, Name: f.Name, Description: f.Description,
		Headers: f.Headers, Auth: &auth, Scripts: f.Scripts,
	}
}

// RequestNode descreve uma requisição. Body e Auth saem sempre, para o
// arquivo dizer o que a requisição faz sem depender do padrão de quem lê;
// Options só quando há sobrescrita. Os exemplos saem sem id.
func RequestNode(r *collection.Request) Node {
	body, auth := r.Body, r.Auth
	node := Node{
		Type: TypeRequest, Name: r.Name, Description: r.Description,
		Method: r.Method, URL: r.URL, Headers: r.Headers, Query: r.Query,
		PathVariables: r.PathVariables, Cookies: r.Cookies,
		Body: &body, Auth: &auth, Scripts: r.Scripts,
	}
	if opts := r.Options; opts != (collection.RequestOptions{}) {
		node.Options = &opts
	}
	if len(r.Examples) > 0 {
		node.Examples = make([]collection.Example, len(r.Examples))
		for i, e := range r.Examples {
			e.ID = ""
			node.Examples[i] = e
		}
	}
	return node
}

// RequestPaths indexa cada requisição (pelo id) pelo caminho na árvore, usado
// pelos fluxos exportados. Requisições homônimas na mesma pasta compartilham o
// caminho porque o arquivo não carrega ids internos.
func RequestPaths(folders []*collection.Folder, requests []*collection.Request) map[string]string {
	folderMap := make(map[string]*collection.Folder, len(folders))
	for _, f := range folders {
		folderMap[f.ID] = f
	}
	out := make(map[string]string, len(requests))
	for _, req := range requests {
		parts := []string{req.Name}
		// Sobe até a raiz; um pai que sumiu interrompe a subida, como na árvore
		// exibida, onde a pasta órfã vira raiz. O limite de passos protege de
		// um ciclo que o banco não deveria ter.
		for id, stepCount := req.FolderID, 0; id != nil && stepCount <= len(folders); stepCount++ {
			folder, ok := folderMap[*id]
			if !ok {
				break
			}
			parts = append(parts, folder.Name)
			id = folder.ParentID
		}
		slices.Reverse(parts)
		out[req.ID] = strings.Join(parts, "/")
	}
	return out
}

// exportSteps troca o id de cada passo pelo caminho da requisição. Um passo
// cuja requisição já não existe fica de fora: o arquivo descreve um caminho, e
// um degrau que aponta para o nada não é caminho nenhum.
func exportSteps(steps []flow.FlowStep, paths map[string]string) []FlowStep {
	out := make([]FlowStep, 0, len(steps))
	for _, s := range steps {
		path, ok := paths[s.RequestID]
		if !ok {
			continue
		}
		out = append(out, FlowStep{
			Request: path, Name: s.Name, Disabled: s.Disabled,
			ContinueOnError: s.ContinueOnError, DelayMS: s.DelayMS, Captures: s.Captures,
		})
	}
	return out
}

// ToCollection devolve a coleção que o documento descreve, sem id. Sem
// opções no arquivo — de outra ferramenta ou de uma versão antiga —, ficam os
// padrões, e não uma coleção zerada.
func (c Collection) ToCollection() collection.Collection {
	out := collection.Collection{
		Name: c.Name, Description: c.Description,
		Headers: c.Headers, Variables: c.Variables, Scripts: c.Scripts,
		Options: collection.DefaultRunOptions(),
	}
	if c.Auth != nil {
		out.Auth = *c.Auth
	}
	if c.Options != nil {
		out.Options = *c.Options
	}
	return out
}

// ToFolder devolve a pasta que o nó descreve, sem coleção, pai nem posição —
// que são de quem grava. Auth ausente vira inherit.
func (n Node) ToFolder() collection.Folder {
	f := collection.Folder{
		Name: n.Name, Description: n.Description, Headers: n.Headers, Scripts: n.Scripts,
	}
	if n.Auth != nil {
		f.Auth = *n.Auth
	}
	f.Normalize()
	return f
}

// ToRequest devolve a requisição que o nó descreve, sem coleção, pasta nem
// posição. Passa por Normalize, que é onde os exemplos além do limite são
// cortados (Validate avisa antes). Exemplos saem sem id mesmo que o arquivo
// traga um: id vindo de fora colidiria ao importar o mesmo arquivo duas vezes,
// e quem grava dá um novo a cada exemplo.
func (n Node) ToRequest() collection.Request {
	r := collection.Request{
		Name: n.Name, Description: n.Description, Method: n.Method, URL: n.URL,
		Headers: n.Headers, Query: n.Query, PathVariables: n.PathVariables,
		Cookies: n.Cookies, Scripts: n.Scripts, Examples: slices.Clone(n.Examples),
		SourceKey: n.SourceKey,
		Contract:  n.Contract,
	}
	for i := range r.Examples {
		r.Examples[i].ID = ""
	}
	if n.Body != nil {
		r.Body = *n.Body
	}
	if n.Auth != nil {
		r.Auth = *n.Auth
	}
	if n.Options != nil {
		r.Options = *n.Options
	}
	r.Normalize()
	return r
}

// ToEnvironment devolve o ambiente, sem id nem coleção.
func (e Environment) ToEnvironment() environment.Environment {
	return environment.Environment{Name: e.Name, Variables: e.Variables}
}

// ToMock devolve o mock, sem id, coleção nem posição.
func (m Mock) ToMock() mock.Mock {
	return mock.Mock{
		Name: m.Name, Method: m.Method, Path: m.Path, Status: m.Status, Headers: m.Headers,
		Body: m.Body, ContentType: m.ContentType, DelayMS: m.DelayMS,
		Kind: m.Kind, Code: m.Code, Enabled: m.Enabled,
	}
}

// ServiceFrom descreve um serviço para o arquivo: sem id, coleção, datas,
// posição, ligado e aprovado, sem os alvos da geração com IA (AITargets: ids
// de requisições deste banco, que no outro não apontam para nada) e sem o
// valor das variáveis secretas. As listas
// são copiadas: o documento não divide memória com o que veio do banco.
func ServiceFrom(svc service.MockService) Service {
	out := Service{
		Name: svc.Name, Mode: svc.Mode, Preset: svc.Preset, Image: svc.Image, Dockerfile: svc.Dockerfile,
		Install: slices.Clone(svc.Install), Command: slices.Clone(svc.Command),
		OverrideEntrypoint: svc.OverrideEntrypoint, Port: svc.Port,
		PathPrefix: svc.PathPrefix, StripPrefix: svc.StripPrefix, CORS: svc.CORS, Workdir: svc.Workdir,
		BuildNetwork: svc.BuildNetwork, User: svc.User,
		MemoryMiB: svc.MemoryMiB, CPUs: svc.CPUs, ReadyTimeoutSec: svc.ReadyTimeoutSec,
	}
	for _, e := range svc.Env {
		v := ServiceEnv{Name: e.Name, Value: e.Value, Secret: e.Secret}
		if e.Secret {
			v.Value = ""
		}
		out.Env = append(out.Env, v)
	}
	for _, f := range svc.Files {
		out.Files = append(out.Files, ServiceFile{Path: f.Path, Content: f.Content, Executable: f.Executable})
	}
	return out
}

// ToService devolve o serviço sem id, coleção nem posição, sempre desligado e
// não aprovado: código de terceiro não sobe até ser revisado e aprovado. Não
// saneia (Validate e quem grava fazem isso).
func (s Service) ToService() service.MockService {
	out := service.MockService{
		Name: s.Name, Mode: s.Mode, Preset: s.Preset, Image: s.Image, Dockerfile: s.Dockerfile,
		Install: slices.Clone(s.Install), Command: slices.Clone(s.Command),
		OverrideEntrypoint: s.OverrideEntrypoint, Port: s.Port,
		PathPrefix: s.PathPrefix, StripPrefix: s.StripPrefix, CORS: s.CORS, Workdir: s.Workdir,
		BuildNetwork: s.BuildNetwork, User: s.User,
		MemoryMiB: s.MemoryMiB, CPUs: s.CPUs, ReadyTimeoutSec: s.ReadyTimeoutSec,
	}
	for _, e := range s.Env {
		out.Env = append(out.Env, service.ServiceEnv{Name: e.Name, Value: e.Value, Secret: e.Secret})
	}
	for _, f := range s.Files {
		out.Files = append(out.Files, service.ServiceFile{Path: f.Path, Content: f.Content, Executable: f.Executable})
	}
	return out
}
