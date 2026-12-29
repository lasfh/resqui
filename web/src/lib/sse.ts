/**
 * Leitor de `text/event-stream` sobre a resposta de um `fetch`.
 *
 * O `EventSource` do navegador só faz GET e não manda headers próprios, e as
 * rotas do resqui que respondem em fluxo são POST com corpo e token. Daqui para
 * cima ninguém conhece os nomes dos eventos: o envelope `start`/`event`/`end`
 * de uma execução e o progresso de uma rodada de coleção são dois usos do mesmo
 * leitor.
 */

/** Um evento do fluxo, já separado nos campos do protocolo. */
export interface EventoSSE {
  /** O campo `event:`; vazio quando o servidor não deu nome ao evento. */
  nome: string
  /** As linhas `data:` do evento, unidas por quebra de linha. */
  dados: string
  /** O campo `id:`, quando veio. */
  id?: string
}

/**
 * Lê a resposta até o fim, entregando cada evento assim que ele termina.
 *
 * Segue a regra do protocolo: um evento só existe depois da linha em branco que
 * o fecha, e o que ficar pela metade quando a conexão acaba é descartado — um
 * JSON cortado no meio não é meio evento. Comentários (`: ping`) e eventos sem
 * `data:` não são entregues.
 *
 * Interromper o `fetch` faz a leitura rejeitar com o `AbortError` dele; quem
 * chama decide se isso é desistência ou falha. Uma exceção de `aoReceber`
 * também interrompe a leitura e sobe como veio.
 */
export async function lerEventos(
  res: Response,
  aoReceber: (evento: EventoSSE) => void,
): Promise<void> {
  if (!res.body) return
  const leitor = res.body.getReader()
  const decodificador = new TextDecoder()
  const separador = separadorDeEventos(aoReceber)

  try {
    for (;;) {
      const { done, value } = await leitor.read()
      if (done) break
      separador.receber(decodificador.decode(value, { stream: true }))
    }
    separador.fim()
  } catch (err) {
    // Sem cancelar, uma falha de quem recebe deixaria a conexão aberta com o
    // servidor escrevendo para ninguém. Numa leitura já interrompida o
    // cancelamento não tem o que fazer, e a falha dele não interessa.
    void leitor.cancel().catch(() => {})
    throw err
  }
}

/**
 * Monta os eventos a partir do texto que chega em pedaços de tamanho
 * arbitrário: uma linha, um evento ou até um `\r\n` podem vir partidos entre
 * dois pedaços.
 */
function separadorDeEventos(aoReceber: (evento: EventoSSE) => void) {
  // Os três terminadores de linha que o protocolo aceita. A expressão é desta
  // leitura, e não do módulo: ela guarda posição entre as buscas.
  const terminador = /\r\n|\n|\r/g
  let pendente = ''
  // Até onde `pendente` já foi vasculhado sem achar fim de linha. Sem isso um
  // evento grande, chegando aos poucos, seria relido do começo a cada pedaço.
  let varrido = 0

  let nome = ''
  let dados: string[] = []
  let id: string | undefined

  const despachar = () => {
    if (dados.length > 0) {
      const evento: EventoSSE = { nome, dados: dados.join('\n') }
      if (id !== undefined) evento.id = id
      aoReceber(evento)
    }
    nome = ''
    dados = []
    id = undefined
  }

  const tratar = (linha: string) => {
    if (linha === '') return despachar()
    // Comentário: é o batimento com que o servidor mantém a conexão aberta.
    if (linha.startsWith(':')) return

    const corte = linha.indexOf(':')
    const campo = corte === -1 ? linha : linha.slice(0, corte)
    let valor = corte === -1 ? '' : linha.slice(corte + 1)
    // Um espaço depois dos dois-pontos é separador; do segundo em diante, dado.
    if (valor.startsWith(' ')) valor = valor.slice(1)

    if (campo === 'event') nome = valor
    else if (campo === 'data') dados.push(valor)
    else if (campo === 'id') id = valor
  }

  return {
    receber(texto: string) {
      pendente += texto
      let inicio = 0
      for (;;) {
        terminador.lastIndex = varrido
        const achado = terminador.exec(pendente)
        if (!achado) {
          varrido = pendente.length
          break
        }
        // Um `\r` no fim do pedaço pode ser a metade de um `\r\n`: só o
        // próximo pedaço diz, e contá-lo já criaria uma linha em branco a mais.
        if (achado[0] === '\r' && achado.index === pendente.length - 1) {
          varrido = achado.index
          break
        }
        tratar(pendente.slice(inicio, achado.index))
        inicio = varrido = achado.index + achado[0].length
      }
      pendente = pendente.slice(inicio)
      varrido -= inicio
    },

    fim() {
      // O `\r` que ficou esperando o par não vai mais recebê-lo: era fim de linha.
      if (pendente.endsWith('\r')) tratar(pendente.slice(0, -1))
      pendente = ''
      varrido = 0
    },
  }
}
