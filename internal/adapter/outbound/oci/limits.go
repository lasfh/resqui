package oci

import "time"

// Limites de prazo e saída do CLI do motor (o CLI do Docker não impõe timeout
// próprio e pode travar em sockets que aceitam conexão sem responder).
const (
	// LongTimeout cobre a primeira preparação da sessão (VM acordando).
	LongTimeout = 20 * time.Second
	// ShortTimeout é o prazo dos comandos com o motor já ativo.
	ShortTimeout    = 5 * time.Second
	identifyTimeout = 5 * time.Second
	removeTimeout   = 15 * time.Second

	maxCLIOutput      = 1 << 20
	maxCLIErrorOutput = 64 << 10
)

// Prefixo dev.resqui. separa recursos do Resqui na varredura e limpeza.
const (
	LabelKind = "dev.resqui.kind"
	// LabelInstance isola sessões (app e extensão do VS Code não varrem os
	// contêineres um do outro).
	LabelInstance = "dev.resqui.instancia"
	labelHost     = "dev.resqui.host"
	labelPID      = "dev.resqui.pid"
)
