import { useState, type ReactNode } from 'react'
import { Loader2 } from 'lucide-react'
import { AuthEditor } from '@/components/auth-editor'
import { KeyValueEditor } from '@/components/key-value-editor'
import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { Textarea } from '@/components/ui/textarea'
import { useTextos } from '@/i18n'
import { ApiError } from '@/lib/api'
import type { AuthHerdada } from '@/lib/auth-fields'
import { comoFrase } from '@/lib/format'
import type { Auth, Folder, KeyValue, Scripts } from '@/lib/types'

/** Os campos da pasta que o diálogo edita — e os únicos que ele manda gravar. */
export type FolderPatch = Pick<Folder, 'name' | 'description' | 'headers'> & {
  auth: Auth
  scripts: Scripts
}

/** O que a aba de scripts recebe: o rascunho e onde escrevê-lo. */
export interface ScriptsDaPasta {
  value: Scripts
  onChange: (scripts: Scripts) => void
  /** Prefixo para os ids da aba não colidirem com os do editor da requisição, aberto embaixo. */
  idPrefix: string
}

/** As abas do diálogo, para quem quiser abri-lo direto numa delas. */
export type AbaDaPasta = 'geral' | 'headers' | 'auth' | 'scripts'

interface FolderDialogProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  /**
   * A pasta como GET /api/folders/{id} a devolve (com auth e scripts). Null
   * enquanto ela carrega: o diálogo abre antes, com a espera no lugar onde o
   * formulário vai aparecer.
   */
  folder: Folder | null
  /**
   * Grava o que mudou. Recebe só os campos do modelo que o diálogo edita.
   * Rejeitar mantém o diálogo aberto, com o que falhou e a causa embaixo.
   */
  onSave: (patch: FolderPatch) => Promise<void> | void
  /**
   * De onde vem a autenticação quando a pasta herda: `resolverHeranca`
   * (lib/auth-fields.ts) sobre as pastas ACIMA desta e a coleção. Ausente, o
   * texto de herança fica genérico.
   */
  heranca?: AuthHerdada | null
  /** O ambiente ativo, para o OAuth 2.0 da pasta resolver variáveis ao pedir token. */
  environmentId?: string
  /**
   * A aba de scripts, que vem de fora (é de outra parte da interface). Uma
   * função recebe o rascunho e o grava junto com o resto ao salvar; um nó
   * pronto é desenhado como está. Ausente, a aba não aparece.
   */
  scripts?: ReactNode | ((props: ScriptsDaPasta) => ReactNode)
  /** A aba que abre primeiro; o padrão é a geral. */
  abaInicial?: AbaDaPasta
}

/**
 * As configurações de uma pasta: nome, descrição, headers, autenticação e
 * scripts — o que vale para todas as requisições dentro dela.
 *
 * Só props: quem monta carrega a pasta, diz de onde vem a autenticação herdada
 * e grava. O diálogo edita um rascunho local e manda tudo de uma vez ao
 * salvar; cancelar descarta.
 */
export function FolderDialog({ open, onOpenChange, folder, ...props }: FolderDialogProps) {
  const t = useTextos()
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      {/* Ancorado no alto, como o de configurações: a altura muda com a aba. */}
      {open && (
        <DialogContent className="top-[7.5vh] flex max-h-[85vh] translate-y-0 flex-col sm:max-w-3xl">
          {folder ? (
            // A `key` recomeça o rascunho a cada pasta aberta, para nunca
            // mostrar a edição abandonada de outra.
            <Formulario key={folder.id} folder={folder} onOpenChange={onOpenChange} {...props} />
          ) : (
            <>
              <DialogHeader>
                <DialogTitle>{t.comum.termos.pasta}</DialogTitle>
                <DialogDescription className="sr-only">{t.auth.pasta.carregandoPasta}</DialogDescription>
              </DialogHeader>
              <p className="text-muted-foreground flex items-center justify-center gap-2 p-6 text-sm">
                <Loader2 className="size-4 animate-spin" /> {t.comum.mensagens.carregando}
              </p>
            </>
          )}
        </DialogContent>
      )}
    </Dialog>
  )
}

/** Os valores que uma pasta gravada antes de existirem chega sem. */
function rascunhoDe(folder: Folder): FolderPatch {
  return {
    name: folder.name,
    description: folder.description ?? '',
    headers: folder.headers ?? [],
    auth: folder.auth?.type ? folder.auth : { ...folder.auth, type: 'inherit' },
    scripts: folder.scripts ?? {},
  }
}

function Formulario({
  folder,
  onOpenChange,
  onSave,
  heranca,
  environmentId,
  scripts,
  abaInicial = 'geral',
}: Omit<FolderDialogProps, 'open' | 'folder'> & { folder: Folder }) {
  const t = useTextos()
  const [original] = useState(() => rascunhoDe(folder))
  const [draft, setDraft] = useState(original)
  const [salvando, setSalvando] = useState(false)
  // A causa que o servidor deu; vazia quando não há uma, e null sem falha.
  const [erro, setErro] = useState<string | null>(null)

  const set = (patch: Partial<FolderPatch>) => setDraft((d) => ({ ...d, ...patch }))
  const mudou = JSON.stringify(draft) !== JSON.stringify(original)
  const nomeValido = draft.name.trim() !== ''
  const podeSalvar = nomeValido && mudou && !salvando

  const salvar = async () => {
    setSalvando(true)
    setErro(null)
    try {
      await onSave({ ...draft, name: draft.name.trim(), description: draft.description?.trim() })
      onOpenChange(false)
    } catch (err) {
      setErro(err instanceof ApiError ? err.message : '')
    } finally {
      setSalvando(false)
    }
  }

  const headersAtivos = draft.headers.filter((h: KeyValue) => h.enabled && h.key.trim()).length
  const authPropria = draft.auth.type !== 'inherit'
  const temScripts = Boolean(draft.scripts?.preRequest?.trim() || draft.scripts?.test?.trim())

  return (
    // Um div, e não um form: dentro dele há botões de outros componentes
    // (adicionar header, obter token, copiar) que não declaram type, e num form
    // cada um deles salvaria e fecharia o diálogo. Enter salva só no nome.
    <div className="flex min-h-0 flex-1 flex-col gap-4">
      <DialogHeader>
        <DialogTitle>{t.auth.pasta.titulo(original.name)}</DialogTitle>
        <DialogDescription>{t.auth.pasta.descricao}</DialogDescription>
      </DialogHeader>

      <Tabs defaultValue={abaInicial} className="min-h-0 flex-1">
        <TabsList className="self-start">
          <TabsTrigger value="geral">{t.auth.pasta.abaGeral}</TabsTrigger>
          <TabsTrigger value="headers">
            Headers <Contador valor={headersAtivos} />
          </TabsTrigger>
          <TabsTrigger value="auth">
            Auth {authPropria && <span className="bg-primary size-1.5 rounded-full" />}
          </TabsTrigger>
          {scripts !== undefined && (
            <TabsTrigger value="scripts">
              Scripts {temScripts && <span className="bg-primary size-1.5 rounded-full" />}
            </TabsTrigger>
          )}
        </TabsList>

        <div className="min-h-0 flex-1 overflow-y-auto pt-2 pr-1">
          <TabsContent value="geral" className="flex flex-col gap-4">
            <div className="grid gap-2">
              <Label htmlFor="pasta-nome">{t.comum.campos.nome}</Label>
              <Input
                id="pasta-nome"
                value={draft.name}
                onChange={(e) => set({ name: e.target.value })}
                aria-invalid={!nomeValido || undefined}
                autoFocus
                onKeyDown={(e) => {
                  if (e.key === 'Enter' && podeSalvar) {
                    e.preventDefault()
                    void salvar()
                  }
                }}
              />
            </div>
            <div className="grid gap-2">
              <Label htmlFor="pasta-descricao">{t.comum.campos.descricao}</Label>
              <Textarea
                id="pasta-descricao"
                value={draft.description ?? ''}
                onChange={(e) => set({ description: e.target.value })}
                placeholder={t.auth.pasta.descricaoDica}
                className="min-h-40 font-mono text-xs leading-relaxed"
              />
            </div>
          </TabsContent>

          <TabsContent value="headers" className="flex flex-col gap-2">
            <p className="text-muted-foreground text-xs">{t.auth.pasta.headersDica}</p>
            <KeyValueEditor
              items={draft.headers}
              onChange={(headers) => set({ headers })}
              keyPlaceholder="Header"
              emptyHint={t.auth.pasta.semHeaders}
            />
          </TabsContent>

          <TabsContent value="auth">
            <AuthEditor
              auth={draft.auth}
              onChange={(auth: Auth) => set({ auth })}
              idPrefix="pasta-auth"
              heranca={heranca}
              collectionId={folder.collectionId}
              environmentId={environmentId}
            />
          </TabsContent>

          {scripts !== undefined && (
            <TabsContent value="scripts">
              {typeof scripts === 'function'
                ? scripts({
                    value: draft.scripts ?? {},
                    onChange: (s) => set({ scripts: s }),
                    idPrefix: 'pasta-scripts',
                  })
                : scripts}
            </TabsContent>
          )}
        </div>
      </Tabs>

      {erro !== null && (
        <div className="text-sm" role="alert">
          <p className="text-destructive">{t.auth.pasta.naoFoiPossivelSalvar}</p>
          {erro && <p className="text-muted-foreground">{comoFrase(erro)}</p>}
        </div>
      )}

      <DialogFooter>
        <Button variant="outline" onClick={() => onOpenChange(false)}>
          {t.comum.acoes.cancelar}
        </Button>
        <Button onClick={() => void salvar()} disabled={!podeSalvar}>
          {salvando && <Loader2 className="animate-spin" />}
          {t.comum.acoes.salvar}
        </Button>
      </DialogFooter>
    </div>
  )
}

function Contador({ valor }: { valor: number }) {
  if (valor === 0) return null
  return (
    <span className="bg-muted-foreground/15 rounded px-1 font-mono text-[10px] tabular-nums">
      {valor}
    </span>
  )
}
