package mockjs

import (
	"time"

	"github.com/dlclark/regexp2/v2"

	"github.com/lasfh/resqui/internal/domain/mock"
)

// Limites do sandbox dos mocks com código. Os do trabalhador valem dentro do
// subprocesso; os do pai são conferidos de novo no Resqui porque tudo o que
// vem do trabalhador é entrada não confiável.
const (
	// callTimeout é o tempo de CPU de um manipulador, cortado por
	// Interrupt dentro do trabalhador.
	callTimeout = raceFactor * time.Second
	// parentGrace é quanto o pai espera além do prazo antes de matar o
	// trabalhador: o Interrupt só é visto entre instruções de JavaScript, e
	// uma chamada nativa presa (achatar uma corda, compilar uma regex) só
	// para com o kill.
	parentGrace = 500 * time.Millisecond
	// loadTimeout é o da carga do programa: o código de topo de cada mock e
	// o JSON.parse do estado inicial.
	loadTimeout = 2 * time.Second
	// handshakeTimeout é quanto um trabalhador tem para dizer quem é.
	handshakeTimeout = 2 * time.Second
	// queueWait é quanto um pedido espera a vez antes de virar 503.
	queueWait = 5 * time.Second

	// maxQueued é quantos pedidos esperam a vez num mesmo trabalhador.
	maxQueued = 32
	// maxWorkers é quantas coleções podem ter mock com código no ar ao
	// mesmo tempo: cada trabalhador custa de 14 a 24 MiB parado e até
	// maxMemory em uso.
	maxWorkers = 8
	// maxEphemeral é quantos trabalhadores avulsos (teste, conferência de
	// sintaxe) sobem ao mesmo tempo.
	maxEphemeral = 2

	// maxMemory é o teto do trabalhador, vigiado de dentro dele a cada
	// watchdogInterval; acima disso ele sai com exitCodeMemory. O
	// debug.SetMemoryLimit fica em 75%, para o GC apertar antes.
	maxMemory        = 256 << 20
	gcMemoryLimit    = 192 << 20
	watchdogInterval = 2 * time.Millisecond
	// maxGoStack é o teto da pilha de uma goroutine do trabalhador. Uma
	// recursão nativa do interpretador (new RegExp com um milhão de
	// parênteses) estoura aqui, em vez de crescer até 1 GiB antes.
	maxGoStack = 128 << 20
	// maxProcs é o GOMAXPROCS do trabalhador: o runtime é de uma goroutine
	// só, e o resto é o GC e o vigia.
	maxProcs = 2
	// jsStackLimit é a profundidade de chamadas JS, igual à dos scripts
	// (internal/adapter/outbound/script/limits.go).
	jsStackLimit = 2000
	// maxRegexTimeout é global no regexp2 e deve coincidir com o de
	// internal/adapter/outbound/script: os dois init escrevem a mesma variável.
	maxRegexTimeout = time.Second

	// maxWorkerLine é a maior linha que o pai aceita do trabalhador
	// (8 MiB); maxParentLine, a maior que o trabalhador aceita do pai. A do
	// pai é maior porque o pedido leva o corpo cru e, num formulário, o
	// corpo analisado — os dois com escapes de JSON — e é montada aqui, com
	// tamanho conhecido.
	maxWorkerLine = 8 << 20
	maxParentLine = 16 << 20
	// maxStderr é quanto da saída de erro do trabalhador o pai guarda, só
	// para o log em nível de depuração.
	maxStderr = 64 << 10

	// maxOutputBody é o corpo da resposta (4 MiB), conferido no JavaScript
	// pelo .length antes de materializar e de novo no pai, em bytes.
	maxOutputBody = 4 << 20
	// maxOutputHeaders e maxHeaderValue limitam os headers da
	// resposta.
	maxOutputHeaders = 64
	maxHeaderValue   = 8 << 10
	// maxDelayMS é o maior delayMs, o mesmo de mock.Mock.Sanitized.
	maxDelayMS = 60_000
	// maxStateBytes é o instantâneo do estado (ver, recarregar).
	maxStateBytes = 4 << 20
	// maxDepth é o aninhamento máximo de um corpo ou de um estado que
	// vira texto JSON: o stringify nativo recursa na pilha do Go e é
	// quadrático na profundidade, e o prazo não o interrompe.
	maxDepth = 64
	// maxLogs e maxLogBytes limitam o ctx.log de uma chamada.
	maxLogs     = 100
	maxLogBytes = 4 << 10
	// maxMessage é o teto de uma mensagem de erro que vem do trabalhador.
	maxMessage = 2 << 10
	// maxDisplayBody é quanto do corpo o teste avulso devolve à interface;
	// o resto é cortado, com bodyTruncated.
	maxDisplayBody = 256 << 10

	// Message e Itens são os tetos de String.repeat/padStart/padEnd e de
	// Array.fill/join/Array.from({length}), os mesmos dos scripts: uma
	// chamada nativa dessas aloca o que pedirem, e o prazo não a interrompe.
	maxText  = 1 << 24
	maxItems = 1 << 20
)

// Limites das respostas em fluxo (SSE), do WebSocket e dos temporizadores.
// Como conexões e relógios ficam no pai (não isolado), os tetos contêm o pior
// caso de código e cliente hostis juntos (~224 MiB no total).
const (
	// maxActions, maxActionBytes e maxSendsPerConnection valem por CHAMADA
	// (handle, callback de evento ou onClose), zerados a cada chamada para que
	// a rajada de uma conexão não faça outra receber RangeError no mesmo lote.
	// Bytes são UTF-8/binário decodificado; o protocolo usa base64 (useBase64)
	// para textos inchados por escapes JSON, e o trabalhador corta o lote nos
	// limiares abaixo para a linha caber.
	maxActions     = 1000
	maxActionBytes = 4 << 20
	// maxSendsPerConnection acompanha o teto da fila de saída para evitar fechar
	// um cliente saudável por "não lê" quando a rajada vem do próprio mock.
	maxSendsPerConnection = 256

	// batchActionsThreshold, batchBytesThreshold e batchSendsThreshold cortam
	// um lote antes da próxima chamada (nunca da primeira). Assim a resposta
	// fica abaixo do limiar mais uma chamada cheia:
	//   - bytes (512 KiB): (512 KiB + 4 MiB) * 4/3 ≈ 6 MiB, mais envelopes e
	//     erros de pendentes ≈ 7 MiB (folga de ~1 MiB até maxWorkerLine),
	//     e cabe na fila de saída (2 MiB) junto de uma mensagem de 1 MiB;
	//   - ações (256): contém o tamanho dos envelopes sem texto;
	//   - envios por conexão (128): metade da fila de saída (maxOutboundQueue).
	batchActionsThreshold = 256
	batchBytesThreshold   = 512 << 10
	batchSendsThreshold   = 128

	// maxParentActions é o que o pai aceita numa resposta: o limiar do lote e
	// uma chamada cheia, mais o que o trabalhador põe por conta própria fora
	// da conta do prelúdio — o fechamento e o desarmar de cada callback que
	// falhou num lote, o fechamento de cada conexão cujo callback async
	// rejeitou, e a resposta de cada handle pendente que se resolveu (com
	// folga para os que o pai recusou e o trabalhador ainda não soube).
	// maxParentBytes e maxParentSendsPerConnection são o mesmo para os bytes e
	// para os envios a uma conexão (o corte acontece antes do callback que
	// passaria do limiar, nunca no meio dele). Acima disso, só um trabalhador
	// adulterado: o pai o mata.
	maxParentActions            = batchActionsThreshold + maxActions + 2*maxBatchEvents + 2*maxConnectionsPerCollection + 2*maxPending
	maxParentBytes              = batchBytesThreshold + maxActionBytes
	maxParentSendsPerConnection = batchSendsThreshold + maxSendsPerConnection
	// maxStreamMessage é uma mensagem de WebSocket ou o data de um evento
	// SSE, nos dois sentidos.
	maxStreamMessage = mock.MaxMockStreamMessageBytes
	// maxSSEField é o event e o id de um evento SSE (sem CR, LF nem NUL:
	// com eles, o código injetaria campos no fluxo); maxComment, uma
	// linha de comentário.
	maxSSEField = 256
	maxComment  = 4 << 10
	// minRetry e maxRetry são a faixa do retry de um evento SSE: com 0, o
	// EventSource do navegador reconecta sem pausa contra o próprio mock.
	minRetry = 100
	maxRetry = 3_600_000
	// maxCloseReason é o motivo de um quadro de fechamento do
	// WebSocket (RFC 6455: 125 bytes de carga, menos os 2 do código);
	// maxFailureReason, em caracteres, o da mensagem de um callback que
	// falhou, que vai nesse motivo.
	maxCloseReason   = 123
	maxFailureReason = 100

	// maxTimers por coleção e por dono (a conexão, ou o pedido cujo
	// handle async espera): um milhão de setInterval vira RangeError.
	maxTimers         = 1000
	maxTimersPerOwner = 32
	// minTimeout e minInterval são os atrasos mínimos, aplicados no
	// prelúdio (o pai trata um armar abaixo deles como adulterado): o
	// setInterval(f, 0) custava 4% de CPU e a cadeia de setTimeout(f, 0) com
	// 1 ms, 12% (medido); 4 ms é o que o navegador prende.
	minTimeout  = 4 * time.Millisecond
	minInterval = 10 * time.Millisecond

	// maxConnectionsPerCollection e maxTotalConnections limitam os fluxos abertos.
	maxConnectionsPerCollection = 32
	maxTotalConnections         = 128
	// maxPending são os handle async de uma coleção esperando um
	// temporizador seu, cada um por até maxPendingWait.
	maxPending     = 32
	maxPendingWait = 60 * time.Second

	// maxBatchEvents e maxBatchBytes limitam o lote enviado ao
	// trabalhador (o primeiro evento sempre vai). Bytes são contados como vão
	// na linha (eventSize). 1 MiB acompanha o corte do trabalhador em
	// batchBytesThreshold para evitar reenviar eventos adiados à toa.
	maxBatchEvents = 64
	maxBatchBytes  = 1 << 20
	// batchTimeout decide até quando uma nova chamada começa na conversa de
	// lote (cada chamada que começa tem callTimeout inteiro, e a primeira
	// sempre começa). O restante volta como adiado.
	batchTimeout = time.Second
	// closeTimeout é o teto de cada passo interno do prelúdio no fim da
	// conversa (sem código do mock).
	closeTimeout = raceFactor * 300 * time.Millisecond
	// doneTimeout é o pior caso honesto de resposta a um lote:
	// batchTimeout + última chamada (callTimeout) + falhou
	// (closeTimeout) + collectActions com retry (closeTimeout +
	// callTimeout) + parentGrace = 4,1 s.
	doneTimeout = batchTimeout + 2*callTimeout + 2*closeTimeout + parentGrace

	// maxOutboundQueue e maxQueueBytes são o que o pai guarda para um cliente
	// que não lê; maxTotalOutbound, para todos. Passou, a conexão fecha (1008
	// no WebSocket) e o código fica sabendo (onClose).
	maxOutboundQueue = 256
	maxQueueBytes    = 2 << 20
	maxTotalOutbound = 64 << 20
	// maxPendingInbound são as mensagens de um cliente WebSocket esperando
	// o trabalhador; maxTotalInbound, os bytes de todas. Cheio, o pai para
	// de ler o socket, e o TCP segura o cliente: nada fecha.
	maxPendingInbound = 16
	maxTotalInbound   = 32 << 20

	// Tetos do Testar em relógio simulado; o horizonte vem de
	// mock.MockTryStream.
	maxTryItems    = 500
	maxTryBatches  = 2000
	tryWallTimeout = 10 * time.Second
	maxTryLogs     = 500
)

// Recuo antes de subir de novo o trabalhador de uma coleção, pelo número de
// mortes no último minuto, e o disjuntor: tantas mortes na janela pausam o
// mock por breakerPause (ou até o código mudar, ou até a pessoa zerar o
// estado). Sem isso, um estado que acumula reinicia o processo a cada duas
// requisições.
var backoffs = []time.Duration{0, 100 * time.Millisecond, time.Second, 5 * time.Second}

const (
	deathWindow   = time.Minute
	deathsToPause = 5
	breakerPause  = 30 * time.Second
	// exitCodeMemory é o código de saída do trabalhador morto pelo vigia
	// de memória: é por ele que o pai diz "passou do limite de memória".
	exitCodeMemory = 3
)

func init() {
	regexp2.DefaultMatchTimeout = maxRegexTimeout
}
