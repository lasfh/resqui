package script

import (
	"time"

	"github.com/dlclark/regexp2/v2"
	"github.com/dop251/goja"
	"github.com/dop251/goja/parser"
)

// Este arquivo reúne os limites do sandbox. Um script é dado não confiável —
// vem de uma coleção importada, de um colega, de um exemplo copiado — e sem
// teto um engano comum (um laço de console.log, um setInterval esquecido)
// derruba o processo inteiro.
//
// O que os limites garantem: um script não trava quem o chamou além do prazo,
// não alcança o host, não contamina o script seguinte e não devolve mais do
// que cabe na memória com folga.
//
// O que eles NÃO garantem, e é melhor dizer do que deixar supor: a interrupção
// do goja só é verificada entre instruções de JavaScript, então uma função
// nativa em andamento ignora o prazo. Há contenção para os casos conhecidos
// (tempo máximo de regex, tetos em repeat/padStart/fill/join e nos
// construtores de bytes, abandono da goroutine), mas um script escrito para esgotar memória ou CPU consegue.
// Proteção completa exige rodar scripts em processo separado; a fronteira ser
// JSON nos dois sentidos é o que permite fazer isso depois sem redesenho.

const (
	// maxCallStack é a profundidade máxima de chamadas. O padrão do goja é
	// math.MaxInt32, o que na prática é "até acabar a memória": uma recursão
	// infinita num script derrubaria o processo inteiro. 2000 quadros sobram
	// para comparações profundas e ainda param a recursão cedo.
	maxCallStack = 2000

	// abandonGrace é quanto Run espera, depois de o prazo estourar,
	// por um script que não respondeu à interrupção.
	abandonGrace = 500 * time.Millisecond

	// collectTimeout protege a chamada final à função de coleta, que roda
	// código nosso sobre objetos que o script pode ter adulterado (um toJSON
	// que nunca retorna, por exemplo).
	collectTimeout = 2 * time.Second

	// maxRegexTimeout corta um casamento de expressão regular que não
	// termina. O goja usa um motor com retrocesso, e `/(a+)+$/` contra quarenta
	// letras levaria dias — dentro de uma função nativa, onde o prazo do
	// script não alcança.
	maxRegexTimeout = time.Second

	// Limites do que um script pode devolver. Sem eles, um laço de console.log
	// enche a memória do processo muito antes de o prazo estourar.
	maxConsoleEntries = 1000
	maxBytesPerEntry  = 16 << 10
	maxResultBytes    = 4 << 20

	// maxSendRequests e maxCookieOps limitam o que um script dispara
	// para fora: cada operação é uma goroutine e, no caso das requisições, uma
	// conexão.
	maxSendRequests = 50
	maxCookieOps    = 200

	// maxRandomBytes é o teto de crypto.getRandomValues por chamada — o
	// mesmo da especificação (QuotaExceededError acima de 65536 bytes).
	maxRandomBytes = 65536
)

// jsLimits são os tetos que o bootstrap aplica do lado do JavaScript. Vão
// daqui, no contexto de cada execução, para existir um lugar só onde mudá-los.
type jsLimits struct {
	// Tests e Mutations limitam quantos pm.test e quantas escritas em
	// variáveis um script registra; passou disso, a chamada lança. Descartar
	// em silêncio esconderia uma falha — o pior resultado para uma ferramenta
	// de teste.
	Tests     int `json:"testes"`
	Mutations int `json:"mutacoes"`
	// TestBytes e MutationBytes limitam a soma do que essas listas
	// guardam, para o resultado caber em maxResultBytes com folga para a
	// requisição.
	TestBytes     int `json:"bytesDeTestes"`
	MutationBytes int `json:"bytesDeMutacoes"`
	// VisualizerBytes limita os dados de pm.visualizer.set.
	VisualizerBytes int `json:"bytesDoVisualizer"`
	// String e Items são os tetos de String.repeat/padStart/padEnd e de
	// Array.fill/join/Array.from({length}): uma única chamada nativa dessas
	// aloca o que pedirem, e o prazo não a interrompe. String × 4 é também o
	// teto, em bytes, de ArrayBuffer, dos arrays tipados e do Buffer.
	String int `json:"texto"`
	Items  int `json:"itens"`
}

var bootstrapLimits = jsLimits{
	Tests:           10_000,
	Mutations:       10_000,
	TestBytes:       1 << 20,
	MutationBytes:   2 << 20,
	VisualizerBytes: 512 << 10,
	String:          1 << 24,
	Items:           1 << 20,
}

// O tempo máximo de regex é uma variável global do regexp2, lida quando cada
// expressão é compilada: precisa estar definida antes de o primeiro script
// existir, e não pode mudar depois sem corrida. Por isso mora num init, e não
// em New. Vale para o processo inteiro — só o goja usa o regexp2 aqui.
func init() {
	regexp2.DefaultMatchTimeout = maxRegexTimeout
}

// newRuntime cria um runtime já com as travas que valem para todo script.
// Aqui não entra nada do host: sem require, sem process, sem relógio próprio.
// O que o script enxerga a mais é instalado, peça por peça, por quem chama.
func newRuntime() *goja.Runtime {
	vm := goja.New()
	vm.SetMaxCallStackSize(maxCallStack)
	// Vale para eval() e new Function(): sem isto, um script contornaria a
	// compilação segura de compile() gerando código em tempo de execução.
	vm.SetParserOptions(parser.WithDisableSourceMaps)
	return vm
}

// timeoutText escreve o prazo para o log. Zero ou negativo é "sem limite":
// time.Duration(-1).String() diria "-1ns", que parece defeito.
func timeoutText(d time.Duration) string {
	if d <= 0 {
		return "sem limite"
	}
	return d.String()
}
