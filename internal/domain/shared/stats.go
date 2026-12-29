package shared

// Stats resume o conteúdo do banco, para exibição no indicador da barra de menu.
type Stats struct {
	Collections int `json:"collections"`
	Folders     int `json:"folders"`
	Requests    int `json:"requests"`
	History     int `json:"history"`
}
