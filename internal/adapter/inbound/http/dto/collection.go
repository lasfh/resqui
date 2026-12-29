package dto

import (
	"maps"

	"github.com/lasfh/resqui/internal/domain/collection"
)

// BodyField é a representação JSON HTTP de um campo form/multipart.
type BodyField struct {
	Key         string `json:"key"`
	Type        string `json:"type,omitempty"`
	Value       string `json:"value,omitempty"`
	FileID      string `json:"fileId,omitempty"`
	ContentType string `json:"contentType,omitempty"`
	Description string `json:"description,omitempty"`
	Enabled     bool   `json:"enabled"`
}

// GraphQLBody é a representação JSON HTTP do corpo de uma operação GraphQL.
type GraphQLBody struct {
	Query         string `json:"query"`
	Variables     string `json:"variables,omitempty"`
	OperationName string `json:"operationName,omitempty"`
}

// GRPCBody é a representação JSON HTTP da definição de chamada gRPC.
type GRPCBody struct {
	Service      string   `json:"service,omitempty"`
	Method       string   `json:"method,omitempty"`
	Payload      string   `json:"payload,omitempty"`
	ProtoFileIDs []string `json:"protoFileIds,omitempty"`
}

// Body é a representação JSON HTTP do corpo de uma requisição.
type Body struct {
	Mode    string       `json:"mode"`
	Raw     string       `json:"raw,omitempty"`
	RawType string       `json:"rawType,omitempty"`
	Fields  []BodyField  `json:"fields,omitempty"`
	FileID  string       `json:"fileId,omitempty"`
	GraphQL *GraphQLBody `json:"graphql,omitempty"`
	GRPC    *GRPCBody    `json:"grpc,omitempty"`
}

// Auth é a representação JSON HTTP de um bloco de autenticação.
type Auth struct {
	Type     string            `json:"type"`
	Token    string            `json:"token,omitempty"`
	Username string            `json:"username,omitempty"`
	Password string            `json:"password,omitempty"`
	Key      string            `json:"key,omitempty"`
	APIValue string            `json:"apiValue,omitempty"`
	In       string            `json:"in,omitempty"`
	Params   map[string]string `json:"params,omitempty"`
}

// RunOptions é a representação JSON HTTP das opções de execução de uma coleção.
type RunOptions struct {
	TimeoutSeconds         int    `json:"timeoutSeconds"`
	FollowRedirects        bool   `json:"followRedirects"`
	SkipTLSVerify          bool   `json:"skipTlsVerify"`
	HTTPVersion            string `json:"httpVersion"`
	CookieJar              bool   `json:"cookieJar"`
	ProxyURL               string `json:"proxyUrl,omitempty"`
	DisableProxy           bool   `json:"disableProxy,omitempty"`
	SkipContractValidation bool   `json:"skipContractValidation,omitempty"`
}

// RequestOptions é a representação JSON HTTP das sobrescritas de opções por requisição.
type RequestOptions struct {
	TimeoutSeconds         *int    `json:"timeoutSeconds,omitempty"`
	FollowRedirects        *bool   `json:"followRedirects,omitempty"`
	SkipTLSVerify          *bool   `json:"skipTlsVerify,omitempty"`
	HTTPVersion            *string `json:"httpVersion,omitempty"`
	CookieJar              *bool   `json:"cookieJar,omitempty"`
	ProxyURL               *string `json:"proxyUrl,omitempty"`
	DisableProxy           *bool   `json:"disableProxy,omitempty"`
	SkipContractValidation *bool   `json:"skipContractValidation,omitempty"`
}

// CollectionSource é a representação JSON HTTP do vínculo com um arquivo sincronizado.
// O Hash interno do conteúdo é omitido de propósito do DTO HTTP público.
type CollectionSource struct {
	Key      string    `json:"key"`
	Path     string    `json:"path"`
	SyncedAt Timestamp `json:"syncedAt"`
}

// Collection é a representação JSON HTTP de uma coleção.
type Collection struct {
	ID          string            `json:"id"`
	Name        string            `json:"name"`
	Description string            `json:"description,omitempty"`
	Auth        Auth              `json:"auth"`
	Headers     []KeyValue        `json:"headers"`
	Variables   []KeyValue        `json:"variables"`
	Options     RunOptions        `json:"options"`
	Scripts     Scripts           `json:"scripts"`
	Origin      string            `json:"origin,omitempty"`
	Source      *CollectionSource `json:"source,omitempty"`
	CreatedAt   Timestamp         `json:"createdAt"`
	UpdatedAt   Timestamp         `json:"updatedAt"`
}

// Folder é a representação JSON HTTP de uma pasta de coleção.
type Folder struct {
	ID           string     `json:"id"`
	CollectionID string     `json:"collectionId"`
	ParentID     *string    `json:"parentId"`
	Name         string     `json:"name"`
	Description  string     `json:"description,omitempty"`
	Headers      []KeyValue `json:"headers"`
	Auth         Auth       `json:"auth"`
	Scripts      Scripts    `json:"scripts"`
	Position     int        `json:"position"`
	CreatedAt    Timestamp  `json:"createdAt"`
	UpdatedAt    Timestamp  `json:"updatedAt"`
}

// Example é a representação JSON HTTP de um exemplo de resposta salvo.
type Example struct {
	ID         string     `json:"id,omitempty"`
	Name       string     `json:"name"`
	Status     int        `json:"status"`
	StatusText string     `json:"statusText,omitempty"`
	Headers    []KeyValue `json:"headers"`
	Body       string     `json:"body,omitempty"`
	Language   string     `json:"language,omitempty"`
	Method     string     `json:"method,omitempty"`
	URL        string     `json:"url,omitempty"`
}

// Request é a representação JSON HTTP de uma requisição salva ou em rascunho.
type Request struct {
	ID            string                       `json:"id"`
	CollectionID  string                       `json:"collectionId"`
	FolderID      *string                      `json:"folderId"`
	Name          string                       `json:"name"`
	Description   string                       `json:"description,omitempty"`
	Method        string                       `json:"method"`
	URL           string                       `json:"url"`
	Headers       []KeyValue                   `json:"headers"`
	Query         []KeyValue                   `json:"query"`
	PathVariables []KeyValue                   `json:"pathVariables"`
	Cookies       []KeyValue                   `json:"cookies"`
	Body          Body                         `json:"body"`
	Auth          Auth                         `json:"auth"`
	Options       RequestOptions               `json:"options"`
	Scripts       Scripts                      `json:"scripts"`
	Examples      []Example                    `json:"examples"`
	SourceKey     string                       `json:"sourceKey,omitempty"`
	Contract      *collection.ResponseContract `json:"contract,omitempty"`
	Position      int                          `json:"position"`
	CreatedAt     Timestamp                    `json:"createdAt"`
	UpdatedAt     Timestamp                    `json:"updatedAt"`
}

// TreeNode é a representação JSON HTTP de um nó de pasta ou requisição na árvore da coleção.
type TreeNode struct {
	ID          string      `json:"id"`
	Type        string      `json:"type"`
	Name        string      `json:"name"`
	Method      string      `json:"method,omitempty"`
	Description string      `json:"description,omitempty"`
	AuthType    string      `json:"authType,omitempty"`
	SourceKey   string      `json:"sourceKey,omitempty"`
	ParentID    *string     `json:"parentId"`
	Position    int         `json:"position"`
	Children    []*TreeNode `json:"children,omitempty"`
}

func BodyFromDomain(b collection.Body) Body {
	var fields []BodyField
	if b.Fields != nil {
		fields = make([]BodyField, len(b.Fields))
		for i, f := range b.Fields {
			fields[i] = BodyField{
				Key: f.Key, Type: f.Type, Value: f.Value, FileID: f.FileID,
				ContentType: f.ContentType, Description: f.Description, Enabled: f.Enabled,
			}
		}
	}
	var gql *GraphQLBody
	if b.GraphQL != nil {
		gql = &GraphQLBody{
			Query: b.GraphQL.Query, Variables: b.GraphQL.Variables, OperationName: b.GraphQL.OperationName,
		}
	}
	var grpcBody *GRPCBody
	if b.GRPC != nil {
		var ids []string
		if b.GRPC.ProtoFileIDs != nil {
			ids = append([]string(nil), b.GRPC.ProtoFileIDs...)
		}
		grpcBody = &GRPCBody{
			Service: b.GRPC.Service, Method: b.GRPC.Method,
			Payload: b.GRPC.Payload, ProtoFileIDs: ids,
		}
	}
	return Body{Mode: b.Mode, Raw: b.Raw, RawType: b.RawType, Fields: fields, FileID: b.FileID, GraphQL: gql, GRPC: grpcBody}
}

func BodyToDomain(b Body) collection.Body {
	var fields []collection.BodyField
	if b.Fields != nil {
		fields = make([]collection.BodyField, len(b.Fields))
		for i, f := range b.Fields {
			fields[i] = collection.BodyField{
				Key: f.Key, Type: f.Type, Value: f.Value, FileID: f.FileID,
				ContentType: f.ContentType, Description: f.Description, Enabled: f.Enabled,
			}
		}
	}
	var gql *collection.GraphQLBody
	if b.GraphQL != nil {
		gql = &collection.GraphQLBody{
			Query: b.GraphQL.Query, Variables: b.GraphQL.Variables, OperationName: b.GraphQL.OperationName,
		}
	}
	var grpcBody *collection.GRPCBody
	if b.GRPC != nil {
		var ids []string
		if b.GRPC.ProtoFileIDs != nil {
			ids = append([]string(nil), b.GRPC.ProtoFileIDs...)
		}
		grpcBody = &collection.GRPCBody{
			Service: b.GRPC.Service, Method: b.GRPC.Method,
			Payload: b.GRPC.Payload, ProtoFileIDs: ids,
		}
	}
	return collection.Body{Mode: b.Mode, Raw: b.Raw, RawType: b.RawType, Fields: fields, FileID: b.FileID, GraphQL: gql, GRPC: grpcBody}
}

func AuthFromDomain(a collection.Auth) Auth {
	return Auth{
		Type: a.Type, Token: a.Token, Username: a.Username, Password: a.Password,
		Key: a.Key, APIValue: a.APIValue, In: a.In, Params: maps.Clone(a.Params),
	}
}

func AuthToDomain(a Auth) collection.Auth {
	return collection.Auth{
		Type: a.Type, Token: a.Token, Username: a.Username, Password: a.Password,
		Key: a.Key, APIValue: a.APIValue, In: a.In, Params: maps.Clone(a.Params),
	}
}

func RunOptionsFromDomain(o collection.RunOptions) RunOptions {
	return RunOptions{
		TimeoutSeconds: o.TimeoutSeconds, FollowRedirects: o.FollowRedirects,
		SkipTLSVerify: o.SkipTLSVerify, HTTPVersion: o.HTTPVersion, CookieJar: o.CookieJar,
		ProxyURL: o.ProxyURL, DisableProxy: o.DisableProxy,
		SkipContractValidation: o.SkipContractValidation,
	}
}

func RunOptionsToDomain(o RunOptions) collection.RunOptions {
	return collection.RunOptions{
		TimeoutSeconds: o.TimeoutSeconds, FollowRedirects: o.FollowRedirects,
		SkipTLSVerify: o.SkipTLSVerify, HTTPVersion: o.HTTPVersion, CookieJar: o.CookieJar,
		ProxyURL: o.ProxyURL, DisableProxy: o.DisableProxy,
		SkipContractValidation: o.SkipContractValidation,
	}
}

func RequestOptionsFromDomain(o collection.RequestOptions) RequestOptions {
	return RequestOptions{
		TimeoutSeconds: o.TimeoutSeconds, FollowRedirects: o.FollowRedirects,
		SkipTLSVerify: o.SkipTLSVerify, HTTPVersion: o.HTTPVersion, CookieJar: o.CookieJar,
		ProxyURL: o.ProxyURL, DisableProxy: o.DisableProxy,
		SkipContractValidation: o.SkipContractValidation,
	}
}

func RequestOptionsToDomain(o RequestOptions) collection.RequestOptions {
	return collection.RequestOptions{
		TimeoutSeconds: o.TimeoutSeconds, FollowRedirects: o.FollowRedirects,
		SkipTLSVerify: o.SkipTLSVerify, HTTPVersion: o.HTTPVersion, CookieJar: o.CookieJar,
		ProxyURL: o.ProxyURL, DisableProxy: o.DisableProxy,
		SkipContractValidation: o.SkipContractValidation,
	}
}

func CollectionFromDomain(c *collection.Collection) *Collection {
	if c == nil {
		return nil
	}
	var src *CollectionSource
	if c.Source != nil {
		src = &CollectionSource{Key: c.Source.Key, Path: c.Source.Path, SyncedAt: c.Source.SyncedAt}
	}
	return &Collection{
		ID: c.ID, Name: c.Name, Description: c.Description,
		Auth: AuthFromDomain(c.Auth), Headers: KeyValuesFromDomain(c.Headers),
		Variables: KeyValuesFromDomain(c.Variables), Options: RunOptionsFromDomain(c.Options),
		Scripts: ScriptsFromDomain(c.Scripts), Origin: c.Origin, Source: src,
		CreatedAt: c.CreatedAt, UpdatedAt: c.UpdatedAt,
	}
}

func CollectionsFromDomain(src []*collection.Collection) []*Collection {
	if src == nil {
		return nil
	}
	out := make([]*Collection, len(src))
	for i, c := range src {
		out[i] = CollectionFromDomain(c)
	}
	return out
}

func CollectionToDomain(c Collection) collection.Collection {
	var src *collection.CollectionSource
	if c.Source != nil {
		src = &collection.CollectionSource{Key: c.Source.Key, Path: c.Source.Path, SyncedAt: c.Source.SyncedAt}
	}
	return collection.Collection{
		ID: c.ID, Name: c.Name, Description: c.Description,
		Auth: AuthToDomain(c.Auth), Headers: KeyValuesToDomain(c.Headers),
		Variables: KeyValuesToDomain(c.Variables), Options: RunOptionsToDomain(c.Options),
		Scripts: ScriptsToDomain(c.Scripts), Origin: c.Origin, Source: src,
		CreatedAt: c.CreatedAt, UpdatedAt: c.UpdatedAt,
	}
}

func FolderFromDomain(f *collection.Folder) *Folder {
	if f == nil {
		return nil
	}
	return &Folder{
		ID: f.ID, CollectionID: f.CollectionID, ParentID: f.ParentID, Name: f.Name,
		Description: f.Description, Headers: KeyValuesFromDomain(f.Headers),
		Auth: AuthFromDomain(f.Auth), Scripts: ScriptsFromDomain(f.Scripts),
		Position: f.Position, CreatedAt: f.CreatedAt, UpdatedAt: f.UpdatedAt,
	}
}

func FoldersFromDomain(src []*collection.Folder) []*Folder {
	if src == nil {
		return nil
	}
	out := make([]*Folder, len(src))
	for i, f := range src {
		out[i] = FolderFromDomain(f)
	}
	return out
}

func FolderToDomain(f Folder) collection.Folder {
	return collection.Folder{
		ID: f.ID, CollectionID: f.CollectionID, ParentID: f.ParentID, Name: f.Name,
		Description: f.Description, Headers: KeyValuesToDomain(f.Headers),
		Auth: AuthToDomain(f.Auth), Scripts: ScriptsToDomain(f.Scripts),
		Position: f.Position, CreatedAt: f.CreatedAt, UpdatedAt: f.UpdatedAt,
	}
}

func ExampleFromDomain(e collection.Example) Example {
	return Example{
		ID: e.ID, Name: e.Name, Status: e.Status, StatusText: e.StatusText,
		Headers: KeyValuesFromDomain(e.Headers), Body: e.Body, Language: e.Language,
		Method: e.Method, URL: e.URL,
	}
}

func ExampleToDomain(e Example) collection.Example {
	return collection.Example{
		ID: e.ID, Name: e.Name, Status: e.Status, StatusText: e.StatusText,
		Headers: KeyValuesToDomain(e.Headers), Body: e.Body, Language: e.Language,
		Method: e.Method, URL: e.URL,
	}
}

func RequestFromDomain(r *collection.Request) *Request {
	if r == nil {
		return nil
	}
	var examples []Example
	if r.Examples != nil {
		examples = make([]Example, len(r.Examples))
		for i, ex := range r.Examples {
			examples[i] = ExampleFromDomain(ex)
		}
	}
	return &Request{
		ID: r.ID, CollectionID: r.CollectionID, FolderID: r.FolderID, Name: r.Name,
		Description: r.Description, Method: r.Method, URL: r.URL,
		Headers: KeyValuesFromDomain(r.Headers), Query: KeyValuesFromDomain(r.Query),
		PathVariables: KeyValuesFromDomain(r.PathVariables), Cookies: KeyValuesFromDomain(r.Cookies),
		Body: BodyFromDomain(r.Body), Auth: AuthFromDomain(r.Auth),
		Options: RequestOptionsFromDomain(r.Options), Scripts: ScriptsFromDomain(r.Scripts),
		Examples: examples, SourceKey: r.SourceKey, Contract: r.Contract, Position: r.Position,
		CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
	}
}

func RequestToDomain(r Request) collection.Request {
	var examples []collection.Example
	if r.Examples != nil {
		examples = make([]collection.Example, len(r.Examples))
		for i, ex := range r.Examples {
			examples[i] = ExampleToDomain(ex)
		}
	}
	return collection.Request{
		ID: r.ID, CollectionID: r.CollectionID, FolderID: r.FolderID, Name: r.Name,
		Description: r.Description, Method: r.Method, URL: r.URL,
		Headers: KeyValuesToDomain(r.Headers), Query: KeyValuesToDomain(r.Query),
		PathVariables: KeyValuesToDomain(r.PathVariables), Cookies: KeyValuesToDomain(r.Cookies),
		Body: BodyToDomain(r.Body), Auth: AuthToDomain(r.Auth),
		Options: RequestOptionsToDomain(r.Options), Scripts: ScriptsToDomain(r.Scripts),
		Examples: examples, SourceKey: r.SourceKey, Contract: r.Contract, Position: r.Position,
		CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
	}
}

func TreeNodesFromDomain(src []*collection.TreeNode) []*TreeNode {
	if src == nil {
		return nil
	}
	out := make([]*TreeNode, len(src))
	for i, n := range src {
		if n == nil {
			continue
		}
		out[i] = &TreeNode{
			ID:          n.ID,
			Type:        n.Type,
			Name:        n.Name,
			Method:      n.Method,
			Description: n.Description,
			AuthType:    n.AuthType,
			SourceKey:   n.SourceKey,
			ParentID:    n.ParentID,
			Position:    n.Position,
			Children:    TreeNodesFromDomain(n.Children),
		}
	}
	return out
}
