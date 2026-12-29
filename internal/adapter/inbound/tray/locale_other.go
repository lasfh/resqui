//go:build !darwin

package tray

// SystemLocales não tem o que dizer fora do macOS: no Linux a preferência
// do sistema já chega pelo LANG da sessão, e no Windows o Resqui não lê a do
// painel de controle. Sem lista, quem escolhe o idioma segue para o pt-BR,
// como antes.
func SystemLocales() []string { return nil }
