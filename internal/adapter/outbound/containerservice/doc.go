// Package containerservice gerencia os serviços em contêiner (Docker ou
// Podman): monta, sobe com porta efêmera em 127.0.0.1, vigia, reinicia ao
// salvar e desliga atrás da porta do mock da coleção.
//
// Usa internal/adapter/outbound/oci para falar com o motor e implementa
// mockserver.Services (List e Connect) para o servidor de mock, além de
// atender às rotas de /api/services. Nenhum serviço sobe na abertura do Resqui:
// quem liga é a tela ou a primeira requisição recebida com o serviço dormindo.
package containerservice
