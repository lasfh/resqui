package dto

// SuiteRunPayload é o corpo de POST /api/collections/{id}/run.
type SuiteRunPayload struct {
	// FolderID roda só o que está dentro da pasta.
	FolderID string `json:"folderId"`
	// RequestIDs são as requisições marcadas, NA ORDEM dada: a tela deixa
	// reordenar só para esta rodada. Com FolderID, a seleção é dentro da pasta.
	RequestIDs    []string `json:"requestIds"`
	EnvironmentID string   `json:"environmentId"`
	// Iterations ausente é uma por linha do arquivo de dados, ou uma só.
	Iterations *int `json:"iterations"`
	DelayMS    int  `json:"delayMs"`
	Data       *struct {
		Format  string `json:"format"`
		Content string `json:"content"`
	} `json:"data"`
	// StopOnError para no primeiro erro de envio ou de script; StopOnFailure,
	// também na primeira asserção reprovada (o --bail do Newman).
	StopOnError   bool `json:"stopOnError"`
	StopOnFailure bool `json:"stopOnFailure"`
	// PersistVariables grava, no fim, o que os scripts mudaram em globais,
	// coleção e ambiente — por mesclagem, sem atropelar o que mudou no meio.
	PersistVariables bool `json:"persistVariables"`
	// SaveResponses põe a resposta inteira em cada evento request (full).
	SaveResponses bool `json:"saveResponses"`
	// SkipScripts roda sem script nenhum, como no /run.
	SkipScripts bool `json:"skipScripts"`
}
