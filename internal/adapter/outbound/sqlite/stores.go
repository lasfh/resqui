package sqlite

// Visões de repositório escopadas por domínio sobre o handle compartilhado *Repository.
// Cada construtor exportado devolve um tipo concreto focado no domínio para que
// a raiz de composição injete apenas a persistência necessária em cada contexto.

// CollectionStore fornece persistência em SQLite para coleções.
type CollectionStore struct{ *Repository }

// NewCollectionStore devolve um CollectionStore concreto sobre r.
func NewCollectionStore(r *Repository) *CollectionStore { return &CollectionStore{Repository: r} }

// FolderStore fornece persistência em SQLite para pastas.
type FolderStore struct{ *Repository }

// NewFolderStore devolve um FolderStore concreto sobre r.
func NewFolderStore(r *Repository) *FolderStore { return &FolderStore{Repository: r} }

// RequestStore fornece persistência em SQLite para requisições e exemplos.
type RequestStore struct{ *Repository }

// NewRequestStore devolve um RequestStore concreto sobre r.
func NewRequestStore(r *Repository) *RequestStore { return &RequestStore{Repository: r} }

// EnvironmentStore fornece persistência em SQLite para ambientes e variáveis globais.
type EnvironmentStore struct{ *Repository }

// NewEnvironmentStore devolve um EnvironmentStore concreto sobre r.
func NewEnvironmentStore(r *Repository) *EnvironmentStore { return &EnvironmentStore{Repository: r} }

// HistoryStore fornece persistência em SQLite para o histórico de execuções.
type HistoryStore struct{ *Repository }

// NewHistoryStore devolve um HistoryStore concreto sobre r.
func NewHistoryStore(r *Repository) *HistoryStore { return &HistoryStore{Repository: r} }

// CookieStore fornece persistência em SQLite para os cookie jars das coleções.
type CookieStore struct{ *Repository }

// NewCookieStore devolve um CookieStore concreto sobre r.
func NewCookieStore(r *Repository) *CookieStore { return &CookieStore{Repository: r} }

// WorkspaceStore fornece persistência em SQLite para o estado de interface da bancada.
type WorkspaceStore struct{ *Repository }

// NewWorkspaceStore devolve um WorkspaceStore concreto sobre r.
func NewWorkspaceStore(r *Repository) *WorkspaceStore { return &WorkspaceStore{Repository: r} }

// FileStore fornece persistência em SQLite e sistema de arquivos para arquivos enviados.
type FileStore struct{ *Repository }

// NewFileStore devolve um FileStore concreto sobre r.
func NewFileStore(r *Repository) *FileStore { return &FileStore{Repository: r} }

// FlowStore fornece persistência em SQLite para fluxos de requisições.
type FlowStore struct{ *Repository }

// NewFlowStore devolve um FlowStore concreto sobre r.
func NewFlowStore(r *Repository) *FlowStore { return &FlowStore{Repository: r} }

// MockStore fornece persistência em SQLite para mocks e configurações do servidor mock.
type MockStore struct{ *Repository }

// NewMockStore devolve um MockStore concreto sobre r.
func NewMockStore(r *Repository) *MockStore { return &MockStore{Repository: r} }

// ServiceStore fornece persistência em SQLite para serviços mock em contêiner.
type ServiceStore struct{ *Repository }

// NewServiceStore devolve um ServiceStore concreto sobre r.
func NewServiceStore(r *Repository) *ServiceStore { return &ServiceStore{Repository: r} }

// AIStore fornece persistência em SQLite para configurações, chaves e histórico de chat da IA.
type AIStore struct{ *Repository }

// NewAIStore devolve um AIStore concreto sobre r.
func NewAIStore(r *Repository) *AIStore { return &AIStore{Repository: r} }

// OAuthStore fornece persistência em SQLite para tokens OAuth 2.0.
type OAuthStore struct{ *Repository }

// NewOAuthStore devolve um OAuthStore concreto sobre r.
func NewOAuthStore(r *Repository) *OAuthStore { return &OAuthStore{Repository: r} }

// SyncStore fornece persistência em SQLite para sincronização de coleções vinculadas a arquivo.
type SyncStore struct{ *Repository }

// NewSyncStore devolve um SyncStore concreto sobre r.
func NewSyncStore(r *Repository) *SyncStore { return &SyncStore{Repository: r} }

// TransferStore fornece persistência em SQLite para importações e exportações de coleções.
type TransferStore struct{ *Repository }

// NewTransferStore devolve um TransferStore concreto sobre r.
func NewTransferStore(r *Repository) *TransferStore { return &TransferStore{Repository: r} }
