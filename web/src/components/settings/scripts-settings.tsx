import { useEffect, useMemo, useRef, useState } from 'react'
import { ScriptsEditor, type ScriptsEditorProps } from '@/components/scripts-editor'
import { useTabs, useWorkspace } from '@/hooks/use-workspace'
import { reportError } from '@/hooks/workspace/feedback'
import { useTextos } from '@/i18n'
import { api } from '@/lib/api'
import { errosDoScriptDoDono } from '@/lib/resposta-da-aba'
import { mesmosScripts } from '@/lib/script-results'
import type { Collection, Scripts } from '@/lib/types'

/**
 * Aba "Scripts": os scripts da coleção ativa, que rodam antes dos de qualquer
 * pasta ou requisição dela. Como as outras abas do diálogo, busca no workspace
 * o que edita (é o contrato de `settings/registry.ts`); o editor em si é o
 * `ScriptsDaColecao`, só de props.
 */
export function ScriptsSettings() {
  const ws = useWorkspace()
  const t = useTextos()
  const colecao = ws.activeCollection
  // A linha do erro, quando a última execução da aba da frente quebrou num
  // script desta coleção: a resposta só diz o nível e o nome do dono, então
  // ela só vale se a requisição é da própria coleção.
  const { activeTab } = useTabs()
  const response = activeTab?.response
  const nome = colecao && activeTab?.draft.collectionId === colecao.id ? colecao.name : null
  const erros = useMemo(
    () => (nome === null ? undefined : errosDoScriptDoDono(response, 'collection', nome, t)),
    [nome, response, t],
  )

  if (!colecao) {
    return <p className="text-muted-foreground py-8 text-center text-sm">{t.configuracoes.nenhumaColecao}</p>
  }

  const salvar = async (scripts: Scripts) => {
    try {
      // Só os scripts, e as duas fases sempre escritas: uma fase apagada vai
      // como texto vazio, para o servidor não manter a antiga ao mesclar.
      await api.collections.update(colecao.id, {
        scripts: { preRequest: scripts.preRequest ?? '', test: scripts.test ?? '' },
      })
      await ws.reloadCollections()
    } catch (err) {
      reportError(err, t.configuracoes.scripts.erroAoSalvar)
    }
  }

  return <ScriptsDaColecao collection={colecao} onSave={salvar} erros={erros} />
}

/** O que o desmontar precisa para gravar o que ficou por gravar. */
interface Pendente {
  rascunho: Scripts
  salvo: Scripts | undefined
  onSave: (scripts: Scripts) => void | Promise<void>
}

/**
 * Os scripts de uma coleção sobre um rascunho local, gravados quando o foco
 * sai do editor — e não a cada tecla, que mandaria a coleção inteira de volta
 * dezenas de vezes enquanto se escreve uma linha — e também quando a aba
 * fecha com algo por gravar, que é o caso de quem escreve e fecha o diálogo
 * direto.
 */
export function ScriptsDaColecao({
  collection,
  onSave,
  erros,
}: {
  collection: Collection
  onSave: (scripts: Scripts) => void | Promise<void>
  /** As linhas a marcar, vindas do erro da última execução (`errosDoScriptDoDono`). */
  erros?: ScriptsEditorProps['erros']
}) {
  const [rascunho, setRascunho] = useState<Scripts>(collection.scripts ?? {})

  // Para o desmontar ler o estado de agora, e não o do primeiro render.
  const pendente = useRef<Pendente>({ rascunho, salvo: collection.scripts, onSave })
  useEffect(() => {
    pendente.current = { rascunho, salvo: collection.scripts, onSave }
  })

  const gravarSeMudou = () => {
    const { rascunho: atual, salvo, onSave: gravar } = pendente.current
    if (!mesmosScripts(atual, salvo)) void gravar(atual)
  }

  useEffect(() => () => gravarSeMudou(), [])

  return (
    <div
      className="h-[28rem] min-h-0"
      onBlur={(e) => {
        // O foco indo do editor para o painel de trechos ainda é edição.
        if (!e.currentTarget.contains(e.relatedTarget as Node | null)) gravarSeMudou()
      }}
    >
      <ScriptsEditor
        value={rascunho}
        onChange={setRascunho}
        nivel="collection"
        idPrefix="colecao-scripts"
        erros={erros}
      />
    </div>
  )
}
