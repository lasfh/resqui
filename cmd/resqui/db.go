package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"log/slog"
	"path/filepath"
)

// dbIDReader isola a leitura do id do banco do repositório.
type dbIDReader interface {
	DatabaseID(ctx context.Context) (string, error)
}

// databaseID identifica o banco para o gerente dos serviços (containerservice.Config.DatabaseID).
// Usa o id aleatório gravado no próprio banco para evitar ids distintos pelo caminho
// (ex.: caixa diferente no APFS do macOS); o hash do caminho fica só como reserva.
func databaseID(ctx context.Context, st dbIDReader, path string, log *slog.Logger) string {
	id, err := st.DatabaseID(ctx)
	if err == nil && id != "" {
		return id
	}
	log.WarnContext(ctx, "não foi possível ler o id do banco; vale o do caminho do arquivo", "error", err)
	return pathDatabaseIDOrEmpty(path, log)
}

// pathDatabaseID calcula o id de reserva (16 hex do sha256 do caminho absoluto com links
// resolvidos). Vai no rótulo dev.resqui.banco para a limpeza de imagens órfãs só
// atingir os serviços deste banco, mesmo quando aberto via symlink (ex.: /var no macOS).
func pathDatabaseID(path string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	if resolved, err := filepath.EvalSymlinks(abs); err == nil {
		abs = resolved
	} else if dir, err := filepath.EvalSymlinks(filepath.Dir(abs)); err == nil {
		// Arquivo ainda não existe: resolver a pasta garante o mesmo caminho após a criação.
		abs = filepath.Join(dir, filepath.Base(abs))
	}
	sum := sha256.Sum256([]byte(abs))
	return hex.EncodeToString(sum[:8]), nil
}

// pathDatabaseIDOrEmpty devolve vazio em caso de falha para desligar a limpeza de
// imagens órfãs em vez de impedir a subida.
func pathDatabaseIDOrEmpty(path string, log *slog.Logger) string {
	id, err := pathDatabaseID(path)
	if err != nil {
		log.Warn("sem identificar o banco, as imagens de serviços apagados não serão limpas", "error", err)
		return ""
	}
	return id
}
