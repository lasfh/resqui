/**
 * Tipos da área de scripts que não espelham o modelo salvo: o que a
 * verificação de sintaxe devolve, os trechos prontos e o que as telas de
 * resultado filtram. `Scripts`, `TestResult`, `ConsoleEntry` e `ScriptReport`
 * moram em lib/types.ts, porque viajam com a requisição e com a resposta.
 */

import type { ConsoleEntry, Scripts } from './types'

/** Uma das duas fases de um script, pelo nome do campo em `Scripts`. */
export type CampoDoScript = Extract<keyof Scripts, 'preRequest' | 'test'>

/**
 * Onde o script está guardado. Muda só o texto de ajuda: a mesma tela edita os
 * três níveis, e a ordem de execução — coleção, pastas, requisição — vale para
 * as duas fases.
 */
export type NivelDoScript = 'collection' | 'folder' | 'request'

/** O erro de sintaxe que o servidor achou, com linha e coluna contadas a partir de 1. */
export interface ScriptSyntaxError {
  /** O tipo do erro do JavaScript, como `SyntaxError`. */
  name: string
  message: string
  line: number
  column: number
}

/**
 * Resposta de `POST /api/scripts/check`. O servidor só compila o código, sem
 * rodar nada: é por isso que a verificação pode acontecer enquanto se digita.
 */
export type ScriptCheckResult = { ok: true } | { ok: false; error: ScriptSyntaxError }

/** Quem verifica a sintaxe; recebe o sinal para desistir de uma conferência velha. */
export type VerificarScript = (code: string, signal: AbortSignal) => Promise<ScriptCheckResult>

/** As fases em que um trecho pronto faz sentido. */
export type FaseDoTrecho = 'prerequest' | 'test' | 'ambas'

/** Um trecho de código pronto, dos clássicos do Postman, para inserir no cursor. */
export interface TrechoPronto {
  id: string
  /** O texto do botão, curto. */
  titulo: string
  /** O que o trecho faz, para a dica do botão e para a busca. */
  descricao: string
  /** O grupo em que aparece na lista. */
  categoria: string
  fase: FaseDoTrecho
  codigo: string
}

/** Um membro da API `pm` oferecido pelo autocompletar. */
export interface MembroPm {
  /** O caminho inteiro, como `pm.response.json`. */
  caminho: string
  /** Função, objeto (que tem membros) ou valor. */
  tipo: 'funcao' | 'objeto' | 'valor'
  /** A assinatura mostrada ao lado do nome, como `(nome, valor)`. */
  assinatura?: string
  descricao: string
  /** Só existe numa fase: `pm.response` não existe antes do envio. */
  fase?: 'prerequest' | 'test'
}

/** O filtro da lista de testes. Pulados aparecem só em "todos". */
export type FiltroDeTestes = 'todos' | 'aprovados' | 'reprovados'

/** A contagem dos testes de uma execução. */
export interface ResumoDeTestes {
  total: number
  aprovados: number
  reprovados: number
  pulados: number
}

/** Um nível de linha do console. */
export type NivelDoConsole = ConsoleEntry['level']
