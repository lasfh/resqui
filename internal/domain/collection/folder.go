package collection

import (
	"github.com/lasfh/resqui/internal/domain/script"
	"github.com/lasfh/resqui/internal/domain/shared"
)

type Folder struct {
	ID           string            `json:"id"`
	CollectionID string            `json:"collectionId"`
	ParentID     *string           `json:"parentId"`
	Name         string            `json:"name"`
	Description  string            `json:"description,omitempty"`
	Headers      []shared.KeyValue `json:"headers"`
	// Auth é a autenticação da pasta. `inherit` (o padrão) passa adiante a do
	// nível de cima; qualquer outro tipo vale para tudo que está dentro dela.
	Auth Auth `json:"auth"`
	// Scripts rodam em volta de toda requisição que está dentro da pasta.
	Scripts   script.Scripts   `json:"scripts"`
	Position  int              `json:"position"`
	CreatedAt shared.Timestamp `json:"createdAt"`
	UpdatedAt shared.Timestamp `json:"updatedAt"`
}

// Normalize põe a pasta na forma que o resto do sistema espera, e é para quem
// grava chamar: a lista de headers nunca nula, e a autenticação herdando
// quando ninguém disse outra coisa — que é como toda pasta se comportava antes
// de poder ter a sua, e o que mantém a cadeia chegando até a coleção.
func (f *Folder) Normalize() {
	f.Headers = shared.NonNil(f.Headers)
	if f.Auth.Type == "" {
		f.Auth.Type = AuthInherit
	}
}
