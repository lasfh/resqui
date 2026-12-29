// Package logging fornece construtores de logger estruturado para o backend.
//
// Processos de servidor e daemon emitem logs estruturados em JSON via log/slog
// para depuração e observabilidade; comandos interativos de CLI voltados ao
// usuário final usam texto simples.
package logging

import (
	"io"
	"log/slog"
)

// Level define o nível de log a partir da flag de verbosidade.
func Level(verbose bool) slog.Level {
	if verbose {
		return slog.LevelDebug
	}
	return slog.LevelInfo
}

// NewJSON devolve um logger estruturado em JSON escrevendo em w no nível mínimo informado.
func NewJSON(w io.Writer, level slog.Level) *slog.Logger {
	return slog.New(slog.NewJSONHandler(w, &slog.HandlerOptions{Level: level}))
}

// NewCLI devolve um logger em texto simples destinado à saída legível de CLI.
func NewCLI(w io.Writer, level slog.Level) *slog.Logger {
	return slog.New(slog.NewTextHandler(w, &slog.HandlerOptions{Level: level}))
}

// Discard devolve um logger que descarta todos os registros.
func Discard() *slog.Logger {
	return slog.New(slog.DiscardHandler)
}
