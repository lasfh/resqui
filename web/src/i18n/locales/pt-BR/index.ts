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

/**
 * Todos os textos da interface em português do Brasil, por namespace. É daqui
 * que sai a forma (`Textos`) que os outros idiomas têm de cumprir.
 *
 * Os imports levam a extensão porque o módulo também é carregado direto pelo
 * Node, nos testes, e lá ela é obrigatória.
 */
export const ptBR = {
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
