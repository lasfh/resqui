// Package handler reúne os utilitários HTTP compartilhados pelos handlers da API:
// respostas JSON e erros localizados, tradução de erros de aplicação em status,
// leitura limitada de corpo, identificação de chamadas MCP, fluxos SSE,
// encerramento de requisições longas e header de avisos.
//
// Não contém regras de negócio nem conhece serviços específicos ou middlewares.
package handler

import "github.com/lasfh/resqui/internal/domain/shared"

const (
	// MaxRequestBody limita o JSON aceito em cada chamada da API (5 MiB).
	MaxRequestBody = 5 << 20
	// MaxImportBody é mais folgado porque coleções do Postman com exemplos
	// costumam ultrapassar alguns MiB.
	MaxImportBody = 64 << 20
	// MaxUploadBody soma ao maior arquivo aceito 1 MiB para o envelope multipart.
	// Fica aqui para ser reutilizado também pelo executor da documentação sem
	// acoplar handlers de recursos diferentes.
	MaxUploadBody = shared.MaxFileBytes + 1<<20
)
