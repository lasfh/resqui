// Package suiteengine executa uma coleção inteira sem banco nem HTTP: achata
// a árvore em profundidade, percorre iterações com dados CSV/JSON, trata
// setNextRequest/skipRequest, aplica atrasos e modos de parada e emite eventos
// (Event) ao Observer.
//
// Cada requisição passa pelo engine (Executor), preservando escopos de
// variáveis e jar de cookies entre requisições e iterações.
//
// Semântica compatível com o Newman, com diferenças deliberadas:
//   - Com StopOnFailure, asserções reprovadas são relatadas uma única vez e
//     impedem o envio se ocorrerem no pré-script (e interrompem os demais
//     scripts da fase com Instrument).
//   - A localização de asserção indica a fase real ("in prerequest-script").
//   - JSON de dados cuja raiz não é lista de objetos retorna erro (ParseData).
//   - Literais 0x/0b/0o sem aspas em CSV permanecem texto; cabeçalho de coluna
//     única com ";" ou tabulação retorna ErrDataSeparator.
//   - setNextRequest para alvo inexistente encerra a iteração com aviso.
//   - Cancelar o contexto interrompe também scripts de teste (CancelTests).
package suiteengine
