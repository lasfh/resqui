import { useMemo, useState } from 'react'
import { ArrowLeft, Bookmark, Loader2, Pencil, Server, Trash2 } from 'lucide-react'
import { toast } from 'sonner'
import { Button } from '@/components/ui/button'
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
import { Input } from '@/components/ui/input'
import { reportError } from '@/hooks/workspace/feedback'
import { useTextos } from '@/i18n'
import { apiExamples, exemploComoResposta } from '@/lib/api-examples'
import { statusTone, statusToneClass } from '@/lib/format'
import { ehRascunho } from '@/lib/tabs'
import type { Example, Mock, RequestModel, ResponseModel } from '@/lib/types'
import { cn } from '@/lib/utils'

interface ExamplesPanelProps {
  /** A requisição salva dona dos exemplos; um rascunho ainda não tem onde guardá-los. */
  requestId: string | null
  examples: Example[]
  /**
   * Chamado com a requisição como o servidor a devolveu depois de renomear ou
   * excluir um exemplo: quem monta o painel atualiza a aba (a cópia salva e o
   * rascunho), senão o próximo Salvar mandaria a lista antiga por cima.
   */
  onChanged: (request: RequestModel) => void
  /** Chamado com o mock criado de um exemplo, para recarregar a lista de mocks. */
  onMockCreated?: (mock: Mock) => void
  /**
   * O servidor mock da coleção está desligado: criar um mock avisa que falta
   * ligá-lo. Ausente (não se sabe), o aviso só diz onde o mock foi criado.
   */
  servidorMockDesligado?: boolean
  /**
   * Os exemplos são de uma coleção sincronizada com um arquivo: vêm dele, e
   * aqui não se renomeiam nem se excluem. Criar um mock a partir de um
   * continua — o mock é da pessoa.
   */
  somenteLeitura?: boolean
  /**
   * Desenha um exemplo aberto. É uma render prop, e não o `ResponseView`
   * importado aqui, para quem monta decidir as abas e o que fica oculto — e
   * para este painel não depender do painel de resposta.
   */
  renderResponse: (response: ResponseModel, example: Example) => React.ReactNode
}

/**
 * Os exemplos da requisição — as respostas guardadas com ela, os "examples" do
 * Postman: a lista com status e nome, e o exemplo aberto no mesmo painel em que
 * se lê uma resposta. Renomear, excluir e criar um mock a partir de um deles
 * acontecem aqui; salvar um novo é do painel de resposta (`SaveExampleDialog`).
 */
export function ExamplesPanel({
  requestId,
  examples,
  onChanged,
  onMockCreated,
  servidorMockDesligado = false,
  somenteLeitura = false,
  renderResponse,
}: ExamplesPanelProps) {
  const t = useTextos()
  const te = t.resposta.exemplos
  const [abertoId, setAbertoId] = useState<string | null>(null)
  const [editando, setEditando] = useState<{ id: string; nome: string } | null>(null)
  const [apagar, setApagar] = useState<Example | null>(null)
  // A ação em andamento, por exemplo: desliga os botões dele enquanto o
  // servidor responde, para um duplo clique não criar dois mocks.
  const [ocupado, setOcupado] = useState<string | null>(null)

  const aberto = examples.find((e) => e.id === abertoId) ?? null
  const resposta = useMemo(() => (aberto ? exemploComoResposta(aberto) : null), [aberto])

  // Numa coleção sincronizada os textos de vazio não mandam usar o que lá
  // não existe: o rascunho não se salva, e os exemplos vêm do arquivo.
  const s = t.nucleo.sincronizada
  if (!requestId || ehRascunho(requestId)) {
    return <Vazio>{somenteLeitura ? s.rascunhoSemExemplos : te.salveAntes}</Vazio>
  }

  const agir = async (id: string, acao: () => Promise<void>, falha: string) => {
    setOcupado(id)
    try {
      await acao()
    } catch (err) {
      reportError(err, falha)
    } finally {
      setOcupado(null)
    }
  }

  const renomear = (example: Example, nome: string) => {
    setEditando(null)
    const limpo = nome.trim()
    if (!limpo || limpo === example.name) return
    void agir(
      example.id,
      async () => onChanged(await apiExamples.update(requestId, { ...example, name: limpo })),
      te.erroAoRenomear,
    )
  }

  const remover = (example: Example) =>
    void agir(
      example.id,
      async () => {
        onChanged(await apiExamples.remove(requestId, example.id))
        if (abertoId === example.id) setAbertoId(null)
      },
      te.erroAoApagar,
    )

  const criarMock = (example: Example) =>
    void agir(
      example.id,
      async () => {
        const mock = await apiExamples.createMock(requestId, example.id)
        onMockCreated?.(mock)
        toast.success(servidorMockDesligado ? te.mockCriadoDesligado : te.mockCriado(mock.method, mock.path))
      },
      te.erroAoCriarMock,
    )

  if (aberto && resposta) {
    return (
      <div className="flex h-full min-h-0 flex-col">
        <div className="flex items-center gap-2 border-b px-3 py-1.5">
          <Button
            variant="ghost"
            size="icon-xs"
            onClick={() => setAbertoId(null)}
            aria-label={te.voltarAria}
            title={te.voltarAria}
          >
            <ArrowLeft />
          </Button>
          <Bookmark className="text-muted-foreground size-3.5 shrink-0" aria-hidden />
          <span className="min-w-0 flex-1 truncate text-sm font-medium">{aberto.name}</span>
          <Button
            variant="outline"
            size="xs"
            onClick={() => criarMock(aberto)}
            disabled={ocupado === aberto.id}
          >
            <Server /> {te.criarMock}
          </Button>
        </div>
        <div className="min-h-0 flex-1">{renderResponse(resposta, aberto)}</div>
      </div>
    )
  }

  if (examples.length === 0) {
    return (
      <Vazio>{somenteLeitura ? s.semExemplos : te.nenhum}</Vazio>
    )
  }

  return (
    <div className="h-full min-h-0 overflow-y-auto">
      <ul aria-label={t.comum.termos.exemplos} className="overflow-hidden rounded-lg border">
        {examples.map((ex) => (
          <li
            key={ex.id}
            className="hover:bg-muted/50 flex items-center gap-2 border-b px-3 py-1.5 last:border-b-0"
          >
            <span
              className={cn(
                'w-10 shrink-0 font-mono text-xs font-semibold tabular-nums',
                statusToneClass[statusTone(ex.status)],
              )}
            >
              {ex.status}
            </span>

            {editando?.id === ex.id ? (
              <Input
                autoFocus
                aria-label={te.nome}
                value={editando.nome}
                onChange={(e) => setEditando({ id: ex.id, nome: e.target.value })}
                onBlur={() => renomear(ex, editando.nome)}
                onKeyDown={(e) => {
                  if (e.key === 'Enter') {
                    e.preventDefault()
                    renomear(ex, editando.nome)
                  } else if (e.key === 'Escape') {
                    // Esc aqui cancela a edição, e não fecha o que estiver em volta.
                    e.preventDefault()
                    e.stopPropagation()
                    setEditando(null)
                  }
                }}
                className="h-7 flex-1 text-sm"
              />
            ) : (
              <button
                type="button"
                onClick={() => setAbertoId(ex.id)}
                className="focus-visible:ring-ring/40 min-w-0 flex-1 rounded text-left outline-none focus-visible:ring-2"
                title={te.abrir}
              >
                <span className="block truncate text-sm">{ex.name || te.semNome}</span>
                {(ex.method || ex.url) && (
                  <span className="text-muted-foreground block truncate font-mono text-[11px]">
                    {ex.method} {ex.url}
                  </span>
                )}
              </button>
            )}

            {ocupado === ex.id ? (
              <Loader2 className="text-muted-foreground size-3.5 animate-spin" aria-label={te.aguardando} />
            ) : (
              editando?.id !== ex.id && (
                <div className="text-muted-foreground flex shrink-0 items-center gap-0.5">
                  {!somenteLeitura && (
                    <Button
                      variant="ghost"
                      size="icon-xs"
                      onClick={() => setEditando({ id: ex.id, nome: ex.name })}
                      aria-label={te.renomearAria(ex.name)}
                      title={t.comum.acoes.renomear}
                    >
                      <Pencil />
                    </Button>
                  )}
                  <Button
                    variant="ghost"
                    size="icon-xs"
                    onClick={() => criarMock(ex)}
                    aria-label={te.criarMockAria(ex.name)}
                    title={te.criarMock}
                  >
                    <Server />
                  </Button>
                  {!somenteLeitura && (
                    <Button
                      variant="ghost"
                      size="icon-xs"
                      onClick={() => setApagar(ex)}
                      aria-label={te.apagarAria(ex.name)}
                      title={te.apagar}
                      className="hover:text-destructive"
                    >
                      <Trash2 />
                    </Button>
                  )}
                </div>
              )
            )}
          </li>
        ))}
      </ul>

      <AlertDialog open={apagar !== null} onOpenChange={(o) => !o && setApagar(null)}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>{te.apagarTitulo(apagar?.name ?? '')}</AlertDialogTitle>
            <AlertDialogDescription>{te.apagarDescricao}</AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>{t.comum.acoes.cancelar}</AlertDialogCancel>
            <AlertDialogAction
              className="bg-destructive text-destructive-foreground hover:bg-destructive/90"
              onClick={() => {
                if (apagar) remover(apagar)
                setApagar(null)
              }}
            >
              {te.apagar}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </div>
  )
}

function Vazio({ children }: { children: React.ReactNode }) {
  return <p className="text-muted-foreground p-6 text-center text-sm">{children}</p>
}
