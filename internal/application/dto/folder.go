package dto

// MoveRequestBody é o corpo aceito pelas rotas de mover pasta ou requisição.
type MoveRequestBody struct {
	ParentID *string `json:"parentId"`
	Position int     `json:"position"`
}
