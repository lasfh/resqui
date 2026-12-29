// Package aihttp reúne os utilitários HTTP compartilhados pelos clientes de IA
// sem SDK (openai, lmstudio e ollama): transporte travado, leitores de fluxo
// com teto, vigia de silêncio, leitura e limpeza de erros e batimento de
// progresso.
//
// Toda resposta de servidor de IA é tratada como entrada não confiável —
// inclusive loopback, que não autentica quem escuta na porta —, com limites de
// tamanho, tempo e caracteres:
//
//   - NewRemoteClient e NewLocalClient criam *http.Client sem redirecionamento,
//     cookies ou Client.Timeout (que cortaria fluxos longos), com prazo e teto
//     de cabeçalho; o cliente local também desativa proxy e restringe a
//     discagem a loopback (LoopbackOnly) após resolução DNS.
//   - CheckLocalBase, LocalURL e RouteURL revalidam a base e aceitam só rotas
//     fixas; dados externos nunca entram no caminho.
//   - SSE, Lines e Budget limitam o tamanho por linha, no total e no texto
//     acumulado.
//   - Watch cancela o contexto em silêncio ou estouro do prazo total.
//   - ReadError/ParseError e CleanMessage/CleanDisplayText/CleanID higienizam
//     erros e textos externos sem expor o corpo cru.
//   - StartHeartbeat emite a etapa de espera durante silêncios prolongados.
//
// Pacote folha: depende apenas da biblioteca padrão e de internal/domain/i18n.
package aihttp
