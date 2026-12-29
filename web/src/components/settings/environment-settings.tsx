import { useEffect, useRef, useState } from 'react'
import { Download, Plus, Trash2 } from 'lucide-react'
import { ExportDialog, type AlvoDaExportacao } from '@/components/export-dialog'
import { KeyValueEditor } from '@/components/key-value-editor'
import { Section } from '@/components/settings/section'
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from '@/components/ui/alert-dialog'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { useWorkspace } from '@/hooks/use-workspace'
import { reportError } from '@/hooks/workspace/feedback'
import { useTextos } from '@/i18n'
import { api } from '@/lib/api'
import type { Environment, KeyValue } from '@/lib/types'

/**
 * Aba "Ambientes": cria, escolhe e exclui os ambientes da coleção ativa, e
 * edita as variáveis do escolhido.
 */
export function EnvironmentSettings() {
  const ws = useWorkspace()
  const t = useTextos()
  const [selectedId, setSelectedId] = useState<string | null>(ws.environments[0]?.id ?? null)
  const [newName, setNewName] = useState('')
  // Enquanto o servidor não responde, um segundo clique criaria outro igual.
  const [criando, setCriando] = useState(false)
  const [exportar, setExportar] = useState<AlvoDaExportacao | null>(null)
  // O ambiente fica guardado depois de a pergunta fechar, para o nome não sumir
  // do título enquanto ela sai da tela.
  const [aExcluir, setAExcluir] = useState<Environment | null>(null)
  const [confirmando, setConfirmando] = useState(false)
  const botaoExcluir = useRef<HTMLButtonElement>(null)
  const campoNome = useRef<HTMLInputElement>(null)
  const excluiu = useRef(false)

  // Excluído o último ambiente, o botão que tinha o foco some com ele: o foco
  // vai para o nome do próximo, em vez de cair fora do diálogo.
  const semAmbientes = ws.environments.length === 0
  useEffect(() => {
    if (excluiu.current && semAmbientes) campoNome.current?.focus()
    excluiu.current = false
  }, [semAmbientes])

  const colecao = ws.activeCollection
  const selected = ws.environments.find((e) => e.id === selectedId) ?? ws.environments[0] ?? null

  const create = async () => {
    const name = newName.trim()
    if (!name || !colecao || criando) return
    setCriando(true)
    try {
      const created = await api.environments.create(colecao.id, { name })
      setNewName('')
      await ws.reloadEnvironments()
      setSelectedId(created.id)
    } catch (err) {
      reportError(err, t.configuracoes.ambientes.erroAoCriar)
    } finally {
      setCriando(false)
    }
  }

  const remove = async (env: Environment) => {
    try {
      await api.environments.remove(env.id)
      excluiu.current = true
      setSelectedId(null)
      // Quem escolhe o ativo é o recarregamento: sobrando ambientes, ele cai
      // no primeiro em vez de deixar a seleção vazia.
      await ws.reloadEnvironments()
    } catch (err) {
      reportError(err, t.configuracoes.ambientes.erroAoRemover)
    }
  }

  if (!colecao) {
    return <p className="text-muted-foreground py-8 text-center text-sm">{t.configuracoes.nenhumaColecao}</p>
  }

  return (
    <div className="flex flex-col gap-4">
      <p className="text-muted-foreground text-xs">{t.configuracoes.ambientes.introducao}</p>

      {semAmbientes ? (
        <p className="text-muted-foreground py-6 text-center text-sm">
          {t.configuracoes.ambientes.vazio}
        </p>
      ) : (
        <>
          <div className="flex flex-wrap gap-1.5">
            {ws.environments.map((env) => (
              <Button
                key={env.id}
                // Discreto, e não com a cor da ação principal: escolher aqui é
                // só para editar, e não torna o ambiente o ativo.
                variant={selected?.id === env.id ? 'secondary' : 'ghost'}
                aria-pressed={selected?.id === env.id}
                size="sm"
                onClick={() => setSelectedId(env.id)}
              >
                {env.name}
              </Button>
            ))}
          </div>

          {selected && (
            <Section
              title={t.configuracoes.ambientes.variaveisDe(selected.name)}
              action={
                <div className="flex items-center gap-1">
                  <Button
                    variant="ghost"
                    size="xs"
                    className="text-muted-foreground hover:text-foreground"
                    onClick={() =>
                      setExportar({ tipo: 'ambiente', id: selected.id, nome: selected.name })
                    }
                  >
                    <Download /> {t.comum.acoes.exportar}
                  </Button>
                  <Button
                    ref={botaoExcluir}
                    variant="ghost"
                    size="xs"
                    className="text-muted-foreground hover:text-destructive"
                    onClick={() => {
                      setAExcluir(selected)
                      setConfirmando(true)
                    }}
                  >
                    <Trash2 /> {t.configuracoes.ambientes.excluir}
                  </Button>
                </div>
              }
            >
              {/* A `key` recarrega o rascunho ao trocar de ambiente. */}
              <EnvironmentVariables key={selected.id} env={selected} />
            </Section>
          )}
        </>
      )}

      {/* Depois do que já existe, que é o que se vem editar. Sem ambientes também
          fica embaixo: em cima, criar o primeiro poria "Excluir ambiente" no
          lugar do clique em "Criar". */}
      <div className="mt-2 flex items-end gap-2">
        <div className="grid flex-1 gap-2">
          <Label htmlFor="env-name">{t.configuracoes.ambientes.novo}</Label>
          <Input
            ref={campoNome}
            id="env-name"
            value={newName}
            onChange={(e) => setNewName(e.target.value)}
            onKeyDown={(e) => e.key === 'Enter' && void create()}
            placeholder={t.configuracoes.ambientes.novoPlaceholder}
          />
        </div>
        <Button onClick={() => void create()} disabled={!newName.trim() || criando}>
          <Plus /> {t.comum.acoes.criar}
        </Button>
      </div>

      <AlertDialog open={confirmando} onOpenChange={setConfirmando}>
        <AlertDialogContent
          // A pergunta abre por estado, sem um gatilho do Radix: sem isto o foco
          // cairia fora do diálogo de configurações ao fechar.
          onCloseAutoFocus={(e) => {
            e.preventDefault()
            const destino = botaoExcluir.current ?? campoNome.current
            destino?.focus()
          }}
        >
          <AlertDialogHeader>
            <AlertDialogTitle>
              {t.configuracoes.ambientes.excluirTitulo(aExcluir?.name ?? '')}
            </AlertDialogTitle>
            <AlertDialogDescription>{t.configuracoes.ambientes.excluirDescricao}</AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>{t.comum.acoes.cancelar}</AlertDialogCancel>
            <AlertDialogAction
              className="bg-destructive text-destructive-foreground hover:bg-destructive/90"
              onClick={() => aExcluir && void remove(aExcluir)}
            >
              {t.comum.acoes.excluir}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>

      <ExportDialog
        open={exportar !== null}
        onOpenChange={(open) => !open && setExportar(null)}
        alvo={exportar}
      />
    </div>
  )
}

/**
 * Variáveis de um ambiente, com rascunho local.
 *
 * Sem ele o campo mostraria o que o servidor devolveu, e não o que foi
 * digitado: cada tecla vira uma gravação, e esperar a ida e volta para refletir
 * o texto faz o React reatribuir o valor do input — o que joga o cursor para o
 * fim e atropela qualquer seleção. É o mesmo arranjo da aba de coleção.
 */
function EnvironmentVariables({ env }: { env: Environment }) {
  const ws = useWorkspace()
  const t = useTextos()
  const [variables, setVariables] = useState<KeyValue[]>(env.variables ?? [])

  const save = async (proximas: KeyValue[]) => {
    setVariables(proximas)
    try {
      // Só as variáveis: o PUT mescla, e o resto do ambiente não é desta tela.
      await api.environments.update(env.id, { variables: proximas })
      await ws.reloadEnvironments()
    } catch (err) {
      reportError(err, t.configuracoes.ambientes.erroAoSalvar)
    }
  }

  return (
    <KeyValueEditor
      items={variables}
      onChange={(vars) => void save(vars)}
      keyPlaceholder={t.comum.campos.nome}
      emptyHint={t.configuracoes.ambientes.variaveisVazio}
      // O valor pode citar outra variável (a execução resolve até 19
      // passadas), mas o balão gravaria a nova no lugar errado: ver a aba de
      // coleção.
      suggestVars={false}
      secretColumn
    />
  )
}
