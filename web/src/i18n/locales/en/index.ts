import type { ptBR } from '../pt-BR/index.ts'
import { comum } from './comum.ts'
import { nucleo } from './nucleo.ts'
import { navegacao } from './navegacao.ts'
import { requisicao } from './requisicao.ts'
import { resposta } from './resposta.ts'
import { fluxos } from './fluxos.ts'
import { configuracoes } from './configuracoes.ts'
import { variaveis } from './variaveis.ts'
import { auth } from './auth.ts'
import { scripts } from './scripts.ts'
import { editor } from './editor.ts'
import { rodada } from './rodada.ts'
import { transferencia } from './transferencia.ts'
import { ia } from './ia.ts'
import { servicos } from './servicos.ts'

/** Todos os textos da interface em inglês americano, com a forma do pt-BR. */
export const en: typeof ptBR = {
  comum,
  nucleo,
  navegacao,
  requisicao,
  resposta,
  fluxos,
  configuracoes,
  variaveis,
  auth,
  scripts,
  editor,
  rodada,
  transferencia,
  ia,
  servicos,
}
