import { GlobalsSettings } from '@/components/settings/globals-settings'
import { ScriptsSettings } from '@/components/settings/scripts-settings'
import { TrustBanner } from '@/components/trust-banner'
import { useWorkspace } from '@/hooks/use-workspace'
import { colecaoConfiavel } from '@/lib/types'

/**
 * As abas de configuração que precisam do workspace para ligar um componente
 * só de props. Moram aqui, e não no registro, porque o registro é uma lista em
 * `.ts`, sem JSX.
 */

/**
 * Aba "Globais": a lista é do próprio componente, que a lê e grava sozinho; o
 * workspace só fica sabendo do resultado, para a sugestão e o realce de
 * variáveis acompanharem.
 */
export function GlobaisDoWorkspace() {
  const ws = useWorkspace()
  return <GlobalsSettings onChange={ws.applyGlobals} />
}

/**
 * Aba "Scripts": os scripts da coleção ativa e, numa coleção que um agente
 * criou, o aviso de que eles não rodam até alguém confiar nela — é aqui que se
 * lê o que eles fazem antes de decidir.
 */
export function ScriptsDaColecaoAtiva() {
  const ws = useWorkspace()
  const colecao = ws.activeCollection
  return (
    <div className="flex flex-col gap-3">
      {colecao && !colecaoConfiavel(colecao) && (
        <TrustBanner nome={colecao.name} onTrust={() => ws.trustCollection(colecao.id)} />
      )}
      <ScriptsSettings />
    </div>
  )
}
