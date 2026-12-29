import { useCallback, useSyncExternalStore } from 'react'
import { reportError } from '@/hooks/workspace/feedback'
import { textos } from '@/i18n'
import { apiChatDeIA, apiIA } from '@/lib/api-ia'
import { criarArmazemDoChat, type EstadoDoChat } from '@/lib/chat-de-ia'

/**
 * Armazém único dos chats de IA na página; sobrevive à troca de abas e
 * acompanha renomeação de id ao salvar mocks/serviços novos.
 */
export const armazemDoChat = criarArmazemDoChat({
  gerar: apiIA.generate,
  api: apiChatDeIA,
  avisarFalhaAoGravar: (err) => reportError(err, textos().ia.chat.erroAoGravarHistorico),
  avisarFalhaAoLimpar: (err) => reportError(err, textos().ia.chat.erroAoLimpar),
  textoDaCortada: () => textos().ia.geracao.cortada,
})

/** O estado do chat de um dono (o id da aba), redesenhando a cada mudança dele. */
export function useChatDeIA(dono: string): EstadoDoChat {
  const assinar = useCallback((ouvinte: () => void) => armazemDoChat.assinar(dono, ouvinte), [dono])
  const ler = useCallback(() => armazemDoChat.ler(dono), [dono])
  return useSyncExternalStore(assinar, ler, ler)
}
