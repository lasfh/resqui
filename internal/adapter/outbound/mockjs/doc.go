// Package mockjs é o sandbox dos mocks com código: roda o manipulador em
// JavaScript (function handle(req, ctx)) no interpretador goja, dentro de um
// subprocesso trabalhador local (`resqui mock-worker`), nunca no processo
// principal.
//
// Tem dois lados:
//
//   - trabalhador (Serve, ServeWorker): um runtime goja persistente por
//     coleção, com ctx.state compartilhado, sem arquivo, rede, processo nem
//     ambiente; prazo por chamada, vigia de memória e tetos no lado JS. Fala
//     com o pai por stdin/stdout (uma linha JSON por mensagem), só respondendo
//     ao que o pai pergunta, e sai quando o stdin fecha. Não tem relógio
//     próprio: setTimeout vira uma ação armada pelo pai e o vencimento volta
//     como evento;
//   - supervisor (Supervisor): sobe um trabalhador por coleção com mock com
//     código no ar (sob Seatbelt no macOS, em melhor esforço), com aperto de
//     mão e versão, fila e teto de concorrência, kill pelo prazo, recuo,
//     disjuntor e ambiente vazio. Mantém as conexões SSE/WebSocket e os
//     temporizadores no pai, enviando eventos em lotes; um vigia por
//     trabalhador fecha as conexões com 1011 em caso de saída inesperada.
//     Implementa mockserver.Executor, a interface de teste avulso/estado/reset
//     e a conferência de sintaxe da geração por IA. Tudo o que vem do
//     trabalhador é entrada não confiável.
//
// Se o trabalhador não sobe, o mock com código falha fechado (503); nunca cai
// para o goja no processo principal.
//
// Arquivos: limits.go (tetos), protocol.go (protocolo 2), worker.go e
// preludio.js (lado do trabalhador), worker_flow.go (fluxos e
// temporizadores no trabalhador), process.go (ciclo de vida do subprocesso),
// launcher.go e process_launcher.go (interface e lançador local), startup.go
// (subida e estado do Seatbelt), executable.go (trava de binário trocado),
// mockjs.go (Supervisor), flow.go (conexões, temporizadores e bomba de lotes
// no pai), flow_try.go (Testar em relógio simulado), request.go (tradução
// de req/res/erros) e system_*.go (Seatbelt, Pdeathsig, janela oculta).
package mockjs
