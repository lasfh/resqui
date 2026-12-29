import { useState } from 'react'
import { RunOptionsEditor } from '@/components/run-options-editor'
import { useWorkspace } from '@/hooks/use-workspace'
import { reportError } from '@/hooks/workspace/feedback'
import { useTextos } from '@/i18n'
import { api } from '@/lib/api'
import type { Collection, RunOptions } from '@/lib/types'

/**
 * Aba "Execução": as opções de execução da coleção ativa, base para todas as
 * requisições dela. Trabalha sobre um rascunho local, e o registro das abas a
 * remonta ao trocar de coleção.
 */
export function ExecutionSettings() {
  const ws = useWorkspace()
  const t = useTextos()
  const [draft, setDraft] = useState<Collection | null>(ws.activeCollection)

  if (!draft) {
    return <p className="text-muted-foreground py-8 text-center text-sm">{t.configuracoes.nenhumaColecao}</p>
  }

  const save = async (options: RunOptions) => {
    setDraft({ ...draft, options })
    try {
      // Só as opções: o rascunho é a coleção de quando a aba abriu, e mandá-lo
      // inteiro desfaria o que as outras abas gravaram desde então.
      await api.collections.update(draft.id, { options })
      await ws.reloadCollections()
    } catch (err) {
      reportError(err, t.configuracoes.execucao.erroAoSalvar)
    }
  }

  return (
    <div className="flex flex-col gap-3">
      <p className="text-muted-foreground text-xs">{t.configuracoes.execucao.introducao}</p>
      <RunOptionsEditor
        value={draft.options}
        effective={draft.options}
        onChange={(patch) => void save({ ...draft.options, ...patch })}
        idPrefix="colecao"
      />
    </div>
  )
}
