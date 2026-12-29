import { useRef, useState } from 'react'
import { Code2, Container, Plus, Sparkles, Trash2 } from 'lucide-react'
import { MethodBadge } from '@/components/method-badge'
import { PontoDoEstado } from '@/components/service-header'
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
import { Switch } from '@/components/ui/switch'
import { useTabs, useWorkspace } from '@/hooks/use-workspace'
import { useReleituraDosServicos } from '@/hooks/workspace/use-servicos'
import { useTextos } from '@/i18n'
import { pedirGeracao } from '@/lib/abrir-geracao'
import type { AlvoInicial } from '@/lib/geracao'
import { nomeDoStatus, releituraNecessaria, statusEfetivo } from '@/lib/servicos'
import { MAX_SERVICES_PER_COLLECTION, type ServiceWithStatus } from '@/lib/servicos-types'
import { ehRascunho, mockIdDaAba, servicoIdDaAba } from '@/lib/tabs'
import { mockComCodigo, type Mock } from '@/lib/types'
import { cn } from '@/lib/utils'

/**
 * Lista os mocks da coleção na barra lateral, separados das requisições.
 * Acima dos mocks exibe "Serviços" (servidores em contêiner, ocultada quando o
 * backend responde 503). Em coleções sincronizadas, mocks e geração com IA
 * continuam editáveis localmente.
 */
export function MockList({ collectionId }: { collectionId: string }) {
  const ws = useWorkspace()
  const t = useTextos()
  const [removendo, setRemovendo] = useState<string | null>(null)

  // A lista vem do workspace: o rodapé mostra a contagem, e as duas telas não
  // podem discordar sobre quantos mocks existem.
  const mocks = ws.mocks

  // O mock que se quer excluir continua guardado ao fechar o diálogo: ele some
  // com uma animação, e o nome não pode sumir da pergunta antes dela.
  const [exclusao, setExclusao] = useState<{ aberta: boolean; mock: Mock | null }>({ aberta: false, mock: null })
  // Confirmado, a lixeira que abriu o diálogo some com o mock: o foco vai para
  // o "Novo mock", e não para o nada.
  const novoMock = useRef<HTMLButtonElement>(null)
  const confirmou = useRef(false)

  const remover = async (mock: Mock) => {
    setRemovendo(mock.id)
    try {
      // Fecha a aba do mock e relê a lista; a falha é avisada pelo workspace.
      await ws.deleteMock(mock.id)
    } finally {
      setRemovendo(null)
    }
  }

  return (
    <div className="flex min-h-0 flex-1 flex-col">
      <div className="flex flex-col gap-1 border-b p-2">
        <Button ref={novoMock} variant="outline" size="xs" className="w-full" onClick={() => ws.openNewMock()}>
          <Plus /> {t.fluxos.listaDeMocks.novoMock}
        </Button>
        <BotaoGerarComIA collectionId={collectionId} onAbrir={(alvo) => pedirGeracao({ collectionId, alvo })} />
      </div>

      <div className="min-h-0 flex-1 overflow-y-auto p-1">
        {ws.servicosDisponiveis && <SecaoDeServicos servicos={ws.servicos} />}
        {/* Sempre com título: sem ele, os mocks pareciam itens de "Serviços". */}
        <p className="text-muted-foreground px-2 pt-2 pb-1 text-[11px] font-medium">{t.servicos.lista.mocks}</p>
        {mocks.length === 0 ? (
          <p className="text-muted-foreground px-3 py-6 text-center text-xs">
            {t.fluxos.listaDeMocks.vazia}
          </p>
        ) : (
          <ItensDaLista mocks={mocks} removendo={removendo} onRemover={(mock) => setExclusao({ aberta: true, mock })} />
        )}
      </div>

      <AlertDialog open={exclusao.aberta} onOpenChange={(aberta) => setExclusao((atual) => ({ ...atual, aberta }))}>
        <AlertDialogContent
          onCloseAutoFocus={(e) => {
            if (!confirmou.current) return
            confirmou.current = false
            e.preventDefault()
            novoMock.current?.focus()
          }}
        >
          <AlertDialogHeader>
            <AlertDialogTitle>{exclusao.mock && t.fluxos.listaDeMocks.excluirTitulo(exclusao.mock.name)}</AlertDialogTitle>
            <AlertDialogDescription>{t.fluxos.listaDeMocks.excluirDescricao}</AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>{t.comum.acoes.cancelar}</AlertDialogCancel>
            <AlertDialogAction
              className="bg-destructive text-destructive-foreground hover:bg-destructive/90"
              onClick={() => {
                if (!exclusao.mock) return
                confirmou.current = true
                void remover(exclusao.mock)
              }}
            >
              {t.comum.acoes.excluir}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </div>
  )
}

/**
 * Os itens da lista. Num componente próprio porque leem as abas, para
 * destacar o mock da aba da frente: elas mudam a cada tecla, e só os itens
 * precisam redesenhar com elas.
 */
function ItensDaLista({
  mocks,
  removendo,
  onRemover,
}: {
  mocks: Mock[]
  removendo: string | null
  onRemover: (mock: Mock) => void
}) {
  const ws = useWorkspace()
  const t = useTextos()
  const { abaAtiva } = useTabs()
  const daFrente = abaAtiva ? mockIdDaAba(abaAtiva.id) : null

  return mocks.map((mock) => {
    const ativo = mock.id === daFrente
    return (
      <div
        key={mock.id}
        className={cn(
          'group hover:bg-accent/60 flex items-center gap-1.5 rounded-md px-2 py-1.5 text-xs',
          ativo && 'bg-accent text-accent-foreground',
          removendo === mock.id && 'opacity-40',
        )}
      >
        <button
          type="button"
          onClick={() => ws.openMock(mock)}
          aria-current={ativo || undefined}
          className={cn(
            // Sem o contorno do navegador, mas com o anel no foco por teclado:
            // é por aqui que se abre a aba de um mock.
            'focus-visible:ring-ring/50 flex min-w-0 flex-1 items-center gap-1.5 rounded-sm text-left outline-none focus-visible:ring-2',
            !mock.enabled && 'opacity-50',
          )}
          title={`${mock.method} ${mock.path}\n${mock.name}`}
        >
          <MethodBadge method={mock.method} />
          <span className="truncate font-mono">{mock.path}</span>
          {mockComCodigo(mock) ? (
            // No mock com código o status é do código: o ícone (o do tipo
            // "Código" na aba) diz quem responde, e o status gravado (que
            // não vale) some.
            <span className="text-muted-foreground shrink-0" title={t.fluxos.listaDeMocks.comCodigoDica}>
              <Code2 className="size-3.5" role="img" aria-label={t.fluxos.listaDeMocks.comCodigoDica} />
            </span>
          ) : (
            <span className="text-muted-foreground shrink-0 font-mono">{mock.status}</span>
          )}
        </button>

        <div className="relative flex shrink-0 items-center">
          <Switch
            checked={mock.enabled}
            onCheckedChange={(enabled) => void ws.setMockEnabled(mock.id, enabled)}
            aria-label={
              mock.enabled
                ? t.fluxos.listaDeMocks.pararDeServir(mock.name)
                : t.fluxos.listaDeMocks.servir(mock.name)
            }
            className="-my-1 scale-75"
          />
          {/* Por cima do status, e não ao lado do interruptor: reservar o
              espaço dela o tempo todo cortava o caminho numa barra estreita. */}
          <Button
            variant="ghost"
            size="icon-xs"
            aria-label={t.fluxos.listaDeMocks.remover(mock.name)}
            title={t.comum.acoes.excluir}
            onClick={() => onRemover(mock)}
            className="bg-accent text-muted-foreground hover:text-destructive pointer-events-none absolute right-full size-6 opacity-0 group-hover:pointer-events-auto group-hover:opacity-100 focus-visible:pointer-events-auto focus-visible:opacity-100"
          >
            <Trash2 className="size-3" />
          </Button>
        </div>
      </div>
    )
  })
}

/**
 * A seção "Serviços": um item por serviço da coleção e o "+ Serviço", que abre
 * a aba de um serviço novo nos cartões das predefinições. Lê as abas para
 * destacar o serviço da aba da frente, como os itens dos mocks.
 *
 * Enquanto a seção está na tela e o mock da coleção está ligado, a lista é
 * relida de tempos em tempos: o ponto acompanha o servidor (a queda com a aba
 * fechada, o "dormindo" que virou "no ar"), e não só o que esta tela fez.
 */
function SecaoDeServicos({ servicos }: { servicos: ServiceWithStatus[] }) {
  const ws = useWorkspace()
  useReleituraDosServicos(
    releituraNecessaria(
      !!ws.mockServer?.running,
      servicos.map((s) => s.status.state),
    ),
    ws.reloadServicos,
  )
  const t = useTextos()
  const l = t.servicos.lista
  const { abaAtiva } = useTabs()
  const daFrente = abaAtiva ? servicoIdDaAba(abaAtiva.id) : null
  const cheio = servicos.length >= MAX_SERVICES_PER_COLLECTION
  return (
    <div className="mb-1 flex flex-col border-b pb-1">
      <div className="flex items-center justify-between gap-1 px-2 py-1">
        <span className="text-muted-foreground text-[11px] font-medium">{l.titulo}</span>
        <Button
          variant="ghost"
          size="xs"
          onClick={() => ws.openNewService()}
          disabled={cheio}
          title={cheio ? l.limite(MAX_SERVICES_PER_COLLECTION) : l.novoDica}
        >
          <Plus /> {l.novo}
        </Button>
      </div>
      {servicos.map(({ service, status: doServidor }) => {
        const ativo = service.id === daFrente
        // O importado que espera aprovação aparece assim, e não "Desligado".
        const status = statusEfetivo(service, doServidor) ?? doServidor
        const estado = nomeDoStatus(t, status)
        return (
          <button
            key={service.id}
            type="button"
            onClick={() => void ws.openService(service.id)}
            aria-current={ativo || undefined}
            aria-label={l.abrir(service.name)}
            title={l.dica(service.name, service.pathPrefix, estado)}
            className={cn(
              'hover:bg-accent/60 focus-visible:ring-ring/50 flex items-center gap-1.5 rounded-md px-2 py-1.5 text-left text-xs outline-none focus-visible:ring-2',
              ativo && 'bg-accent text-accent-foreground',
              !service.enabled && 'opacity-60',
            )}
          >
            <PontoDoEstado state={status.state} />
            <Container className="text-muted-foreground size-3 shrink-0" aria-hidden />
            <span className="min-w-0 truncate font-mono">{service.name}</span>
            <span className="text-muted-foreground ml-auto min-w-0 shrink-[10] truncate font-mono text-[10px]">
              {service.pathPrefix}
            </span>
          </button>
        )
      })}
    </div>
  )
}

/**
 * "Gerar mocks com IA", já com a requisição da aba ativa marcada quando ela é
 * desta coleção e está salva — é a "requisição de onde se veio". Lê as abas
 * num componente próprio: elas mudam a cada tecla, e só este botão precisa
 * redesenhar com elas.
 */
function BotaoGerarComIA({
  collectionId,
  onAbrir,
}: {
  collectionId: string
  onAbrir: (alvo: AlvoInicial) => void
}) {
  const t = useTextos()
  const { activeTab } = useTabs()
  const daColecao =
    activeTab && !ehRascunho(activeTab.id) && activeTab.saved?.collectionId === collectionId
      ? activeTab.id
      : null
  return (
    <Button
      variant="outline"
      size="xs"
      className="w-full"
      onClick={() => onAbrir(daColecao ? { requestIds: [daColecao] } : {})}
    >
      <Sparkles /> {t.ia.geracao.gerarComIA}
    </Button>
  )
}
