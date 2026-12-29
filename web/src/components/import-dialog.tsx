import { useRef, useState } from 'react'
import {
  CheckCircle2,
  FileUp,
  Loader2,
  Terminal,
  Upload,
  X,
  XCircle,
} from 'lucide-react'
import { ImportWarnings } from '@/components/import-warnings'
import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Label } from '@/components/ui/label'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { Textarea } from '@/components/ui/textarea'
import { useTextos, type Textos } from '@/i18n'
import {
  apiPortable,
  avisosDetalhados,
  destinoDoTipo,
  motivoDaRecusa,
  pareceCurl,
  rotaAusente,
  ROTULO_DO_TIPO,
  type Destino,
} from '@/lib/api-portable'
import { comoFrase } from '@/lib/format'
import type {
  GlobalsImportReport,
  ImportDetection,
  Importado,
  ImportWarning,
} from '@/lib/portable-types'
import type { Collection, RequestModel } from '@/lib/types'
import { cn } from '@/lib/utils'

/** O limite do servidor: um arquivo maior nem é lido, para não travar a aba. */
const MAX_BYTES = 64 << 20

interface ImportDialogProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  /** As coleções, para escolher onde entra um ambiente do Postman. */
  collections: Pick<Collection, 'id' | 'name'>[]
  /** A coleção ativa: o destino sugerido para um ambiente. */
  collectionId: string | null
  /**
   * Chamado a cada coisa que entrou — uma coleção, um ambiente, as globais —
   * para quem abriu o diálogo recarregar o que mudou e, numa coleção, ativá-la.
   */
  onImported: (importado: Importado) => void
  /**
   * Um comando cURL vira rascunho numa aba nova: o servidor interpreta, nada
   * é gravado, e quem abriu o diálogo abre a aba.
   */
  onDraft: (request: Partial<RequestModel>) => void
}

/**
 * Importar arquivos e texto colado: coleções do resqui e do Postman, OpenAPI e
 * Swagger, ambientes e globais do Postman, e comandos cURL.
 *
 * O servidor diz o que cada arquivo é antes de qualquer gravação, e é isso que
 * decide por onde ele entra; a tela mostra o que foi reconhecido e pede o que
 * falta (a coleção de um ambiente) antes de importar. Os avisos ficam aqui
 * dentro, por arquivo, até alguém fechar o diálogo.
 */
export function ImportDialog({ open, onOpenChange, ...props }: ImportDialogProps) {
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      {/* Montado só aberto: cada abertura começa com a lista vazia. */}
      {open && <ImportForm onOpenChange={onOpenChange} {...props} />}
    </Dialog>
  )
}

type Fase = 'detectando' | 'pronto' | 'importando' | 'feito' | 'erro' | 'recusado'

interface Item {
  id: number
  arquivo: string
  /**
   * Veio do texto colado: não há nome de arquivo, e o rótulo (`nomeDoItem`) é
   * montado a cada desenho, no idioma em vigor. Nada disso vai ao servidor.
   */
  colado?: { numero: number }
  conteudo: string
  fase: Fase
  /** Nulo quando o servidor não tem a detecção: vai como coleção, como antes. */
  deteccao: ImportDetection | null
  destino: Destino
  /** Onde entra um ambiente. */
  colecaoDestino: string | null
  /**
   * O que aconteceu, numa frase: o resumo do que entrou, ou o motivo da falha.
   * Guarda a função, e não o texto, para a frase acompanhar a troca de idioma;
   * a frase do servidor vem como chegou.
   */
  relato?: Relato
  avisos: ImportWarning[]
}

type Relato = (t: Textos) => string

/** O que o diálogo mostra de um item ainda em andamento. */
const ROTULO_DA_FASE: Partial<Record<Fase, Relato>> = {
  detectando: (t) => t.transferencia.importacao.reconhecendo,
  importando: (t) => t.transferencia.importacao.importando,
}

/** O nome do item na lista: o do arquivo, ou o rótulo do texto colado. */
function nomeDoItem(item: Pick<Item, 'arquivo' | 'colado'>, t: Textos): string {
  if (!item.colado) return item.arquivo
  const rotulo = t.transferencia.importacao.textoColado
  // Numerado, para a lista não ter três linhas iguais quando se cola mais de um texto.
  return item.colado.numero > 1 ? `${rotulo} (${item.colado.numero})` : rotulo
}

let sequencia = 0

function ImportForm({
  onOpenChange,
  collections,
  collectionId,
  onImported,
  onDraft,
}: Omit<ImportDialogProps, 'open'>) {
  const t = useTextos()
  const [items, setItems] = useState<Item[]>([])
  const [texto, setTexto] = useState('')
  const [aba, setAba] = useState('arquivos')
  const [arrastando, setArrastando] = useState(false)
  const [importando, setImportando] = useState(false)
  const input = useRef<HTMLInputElement>(null)
  const colados = useRef(0)

  const destinoPadrao = collectionId ?? collections[0]?.id ?? null

  const alterar = (id: number, patch: Partial<Item>) =>
    setItems((prev) => prev.map((it) => (it.id === id ? { ...it, ...patch } : it)))

  const reconhecer = async (id: number, conteudo: string) => {
    try {
      const deteccao = await apiPortable.detectar(conteudo)
      const destino = destinoDoTipo(deteccao.kind)
      alterar(id, {
        deteccao,
        destino,
        fase: destino === 'recusado' ? 'recusado' : 'pronto',
        relato: destino === 'recusado' ? () => motivoDaRecusa(deteccao) : undefined,
      })
    } catch (err) {
      // Um servidor sem a detecção ainda importa coleções, e ele mesmo
      // reconhece o formato na hora: o arquivo segue por esse caminho.
      if (rotaAusente(err)) {
        alterar(id, { deteccao: null, destino: 'colecao', fase: 'pronto' })
        return
      }
      alterar(id, {
        fase: 'recusado',
        relato: mensagem(err, (t) => t.comum.erros.naoFoiPossivelLerArquivo),
      })
    }
  }

  const acrescentar = (
    entradas: { arquivo: string; conteudo: string; erro?: Relato; colado?: Item['colado'] }[],
  ) => {
    const novos: Item[] = entradas.map((e) => {
      sequencia += 1
      return {
        id: sequencia,
        arquivo: e.arquivo,
        colado: e.colado,
        conteudo: e.conteudo,
        fase: e.erro ? 'recusado' : 'detectando',
        deteccao: null,
        destino: 'colecao',
        colecaoDestino: destinoPadrao,
        relato: e.erro,
        avisos: [],
      }
    })
    setItems((prev) => [...prev, ...novos])
    for (const it of novos) if (it.fase === 'detectando') void reconhecer(it.id, it.conteudo)
  }

  const lerArquivos = async (lista: FileList | File[]) => {
    const entradas = await Promise.all(
      [...lista].map(async (file) => {
        if (file.size > MAX_BYTES) {
          return {
            arquivo: file.name,
            conteudo: '',
            erro: (t: Textos) => t.transferencia.importacao.passaDoLimite,
          }
        }
        try {
          return { arquivo: file.name, conteudo: await file.text() }
        } catch {
          return {
            arquivo: file.name,
            conteudo: '',
            erro: (t: Textos) => t.comum.erros.naoFoiPossivelLerArquivo,
          }
        }
      }),
    )
    acrescentar(entradas)
  }

  const reconhecerTexto = () => {
    const conteudo = texto.trim()
    if (!conteudo) return
    colados.current += 1
    const colado = { numero: colados.current }
    // O nome guardado é o da hora de colar; a lista desenha `nomeDoItem`.
    acrescentar([{ arquivo: nomeDoItem({ arquivo: '', colado }, t), conteudo, colado }])
    setTexto('')
    setAba('arquivos')
  }

  const importarUm = async (item: Item) => {
    alterar(item.id, { fase: 'importando' })
    try {
      switch (item.destino) {
        case 'colecao': {
          // O nome do arquivo dá nome a um OpenAPI sem título e situa o erro
          // de um JSON quebrado; o rótulo de um texto colado não serve a isso.
          const result = await apiPortable.importarColecao(
            item.conteudo,
            item.colado ? undefined : item.arquivo,
          )
          alterar(item.id, {
            fase: 'feito',
            relato: (t) =>
              t.transferencia.importacao.colecaoCriada(
                result.collection.name,
                result.folders,
                result.requests,
              ),
            avisos: avisosDetalhados(result.warnings, result.warningDetails),
          })
          onImported({ tipo: 'colecao', result })
          return
        }
        case 'ambiente': {
          const destino = item.colecaoDestino
          if (!destino) {
            alterar(item.id, {
              fase: 'erro',
              relato: (t) => t.transferencia.importacao.escolhaOndeEntra,
            })
            return
          }
          const result = await apiPortable.importarAmbiente(destino, item.conteudo)
          const nomeDaColecao = collections.find((c) => c.id === destino)?.name
          alterar(item.id, {
            fase: 'feito',
            relato: (t) =>
              t.transferencia.importacao.ambienteCriado(
                result.environment.name,
                nomeDaColecao ?? t.transferencia.importacao.colecaoSemNome,
              ),
            avisos: avisosDetalhados(result.warnings, result.warningDetails),
          })
          onImported({ tipo: 'ambiente', collectionId: destino, result })
          return
        }
        case 'globais': {
          const result = await apiPortable.importarGlobais(item.conteudo)
          alterar(item.id, {
            fase: 'feito',
            relato: (t) => resumoDasGlobais(t, result.globals.variables.length, result.report),
            avisos: avisosDetalhados(result.report?.warnings, result.report?.warningDetails),
          })
          onImported({ tipo: 'globais', result })
          return
        }
        case 'rascunho': {
          const result = await apiPortable.importarCurl(item.conteudo)
          onDraft(result.request)
          alterar(item.id, {
            fase: 'feito',
            relato: (t) => t.transferencia.importacao.rascunhoAberto,
            avisos: avisosDetalhados(result.warnings, undefined),
          })
          return
        }
        case 'recusado':
          return
      }
    } catch (err) {
      alterar(item.id, {
        fase: 'erro',
        relato: mensagem(err, (t) => t.transferencia.importacao.naoFoiPossivelImportar),
      })
    }
  }

  const importarTudo = async () => {
    const fila = items.filter((it) => it.fase === 'pronto')
    if (fila.length === 0) return
    setImportando(true)
    // Um de cada vez: a ordem da lista é a ordem em que as coleções aparecem,
    // e o progresso por arquivo fica legível.
    for (const item of fila) await importarUm(item)
    setImportando(false)
  }

  const detectando = items.some((it) => it.fase === 'detectando')
  const prontos = items.filter((it) => it.fase === 'pronto')
  const faltaDestino = prontos.some((it) => it.destino === 'ambiente' && !it.colecaoDestino)
  // Um item recusado não tem como entrar: não segura um "Importar" que nunca liga.
  const terminou =
    items.some((it) => it.fase === 'feito') &&
    items.every((it) => it.fase === 'feito' || it.fase === 'erro' || it.fase === 'recusado')
  const avisos = items
    .filter((it) => it.avisos.length > 0)
    .map((it) => ({ arquivo: nomeDoItem(it, t), avisos: it.avisos }))

  return (
    <DialogContent className="flex max-h-[85vh] flex-col sm:max-w-2xl">
      <DialogHeader>
        <DialogTitle>{t.comum.acoes.importar}</DialogTitle>
        <DialogDescription>{t.transferencia.importacao.descricao}</DialogDescription>
      </DialogHeader>

      <div className="-mx-1 min-h-0 flex-1 space-y-4 overflow-y-auto px-1">
        <Tabs value={aba} onValueChange={setAba} className="gap-3">
          <TabsList>
            <TabsTrigger value="arquivos">{t.transferencia.importacao.abaArquivos}</TabsTrigger>
            <TabsTrigger value="texto">{t.transferencia.importacao.textoColado}</TabsTrigger>
          </TabsList>

          <TabsContent value="arquivos">
            <div
              onDragOver={(e) => {
                e.preventDefault()
                e.dataTransfer.dropEffect = 'copy'
                setArrastando(true)
              }}
              onDragLeave={() => setArrastando(false)}
              onDrop={(e) => {
                e.preventDefault()
                setArrastando(false)
                if (e.dataTransfer.files.length > 0) void lerArquivos(e.dataTransfer.files)
              }}
              className={cn(
                'flex items-center justify-center gap-2 rounded-lg border border-dashed text-center transition-colors',
                // Com itens na lista, a área encolhe: o que importa agora está abaixo dela.
                items.length > 0 ? 'flex-row flex-wrap p-3' : 'flex-col p-6',
                arrastando ? 'border-primary bg-primary/5' : 'bg-muted/30',
              )}
            >
              {items.length === 0 && <FileUp className="text-muted-foreground size-6" aria-hidden />}
              <p className="text-muted-foreground text-sm">{t.transferencia.importacao.solteAqui}</p>
              <Button variant="outline" size="sm" onClick={() => input.current?.click()}>
                <Upload /> {t.transferencia.importacao.escolherArquivos}
              </Button>
              <input
                ref={input}
                type="file"
                multiple
                className="hidden"
                aria-hidden
                tabIndex={-1}
                onChange={(e) => {
                  const files = e.target.files
                  if (files && files.length > 0) void lerArquivos([...files])
                  // Zera o campo para o mesmo arquivo poder ser escolhido de novo.
                  e.target.value = ''
                }}
              />
            </div>
          </TabsContent>

          <TabsContent value="texto" className="grid gap-2">
            <Label htmlFor="importar-texto">{t.transferencia.importacao.rotuloDoTexto}</Label>
            <Textarea
              id="importar-texto"
              value={texto}
              onChange={(e) => setTexto(e.target.value)}
              onKeyDown={(e) => {
                if (e.key === 'Enter' && (e.metaKey || e.ctrlKey)) {
                  e.preventDefault()
                  reconhecerTexto()
                }
              }}
              placeholder={t.transferencia.importacao.exemploDeCurl}
              spellCheck={false}
              className="min-h-36 font-mono text-xs"
            />
            <div className="flex items-center justify-between gap-2">
              <p className="text-muted-foreground text-xs">
                {pareceCurl(texto)
                  ? t.transferencia.importacao.pareceCurl
                  : t.transferencia.importacao.atalho}
              </p>
              <Button size="sm" onClick={reconhecerTexto} disabled={!texto.trim()}>
                {t.transferencia.importacao.reconhecer}
              </Button>
            </div>
          </TabsContent>
        </Tabs>

        {items.length > 0 && (
          <ul
            aria-label={t.transferencia.importacao.lista}
            aria-live="polite"
            className="overflow-hidden rounded-lg border"
          >
            {items.map((item) => (
              <Linha
                key={item.id}
                item={item}
                collections={collections}
                bloqueado={importando}
                onDestino={(colecaoDestino) => alterar(item.id, { colecaoDestino })}
                onRemover={() => setItems((prev) => prev.filter((it) => it.id !== item.id))}
              />
            ))}
          </ul>
        )}

        <ImportWarnings porArquivo={avisos} />
      </div>

      <DialogFooter>
        {terminou ? (
          <Button onClick={() => onOpenChange(false)}>{t.comum.acoes.fechar}</Button>
        ) : (
          <>
            <Button variant="outline" onClick={() => onOpenChange(false)}>
              {items.some((it) => it.fase === 'feito') ? t.comum.acoes.fechar : t.comum.acoes.cancelar}
            </Button>
            <Button
              onClick={() => void importarTudo()}
              disabled={importando || detectando || prontos.length === 0 || faltaDestino}
            >
              {importando && <Loader2 className="animate-spin" />}
              {prontos.length > 1
                ? t.transferencia.importacao.importarArquivos(prontos.length)
                : t.comum.acoes.importar}
            </Button>
          </>
        )}
      </DialogFooter>
    </DialogContent>
  )
}

function Linha({
  item,
  collections,
  bloqueado,
  onDestino,
  onRemover,
}: {
  item: Item
  collections: Pick<Collection, 'id' | 'name'>[]
  bloqueado: boolean
  onDestino: (collectionId: string) => void
  onRemover: () => void
}) {
  const t = useTextos()
  const andamento = ROTULO_DA_FASE[item.fase]?.(t)
  const falhou = item.fase === 'erro' || item.fase === 'recusado'
  const feito = item.fase === 'feito' ? item.relato?.(t) : undefined
  const tipo = item.deteccao ? ROTULO_DO_TIPO[item.deteccao.kind](t) : t.comum.termos.colecao
  const nomeDeclarado = item.deteccao?.name
  const nome = nomeDoItem(item, t)

  return (
    <li className="grid gap-1.5 border-b px-3 py-2 last:border-b-0">
      <div className="flex min-w-0 items-center gap-2">
        <Icone fase={item.fase} curl={item.destino === 'rascunho'} />
        <div className="min-w-0 flex-1">
          <p className="truncate text-sm" title={nome}>
            {nome}
          </p>
          {/* Pronto, o relato já diz o que entrou e o nome: toma o lugar do tipo. */}
          <p className={cn('text-muted-foreground text-xs', feito ? 'break-words' : 'truncate')}>
            {feito ??
              andamento ??
              (nomeDeclarado ? t.transferencia.importacao.tipoComNome(tipo, nomeDeclarado) : tipo)}
          </p>
        </div>
        {(item.fase === 'pronto' || falhou) && !bloqueado && (
          <Button
            variant="ghost"
            size="icon-xs"
            onClick={onRemover}
            aria-label={t.transferencia.importacao.tirarDaLista(nome)}
            title={t.transferencia.importacao.tirarDaListaDica}
          >
            <X />
          </Button>
        )}
      </div>

      {item.destino === 'ambiente' && item.fase === 'pronto' && (
        <div className="flex items-center gap-2 pl-6">
          {collections.length === 0 ? (
            <p className="text-destructive text-xs">
              {t.transferencia.importacao.ambienteSemColecao}
            </p>
          ) : (
            <>
              <Label htmlFor={`destino-${item.id}`} className="text-xs font-normal">
                {t.transferencia.importacao.entraNaColecao}
              </Label>
              <Select
                value={item.colecaoDestino ?? undefined}
                onValueChange={onDestino}
                disabled={bloqueado}
              >
                <SelectTrigger id={`destino-${item.id}`} size="sm" className="max-w-64 text-xs">
                  <SelectValue placeholder={t.transferencia.importacao.escolhaAColecao} />
                </SelectTrigger>
                <SelectContent>
                  {collections.map((c) => (
                    <SelectItem key={c.id} value={c.id}>
                      {c.name}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </>
          )}
        </div>
      )}

      {falhou && item.relato && (
        <p className="text-destructive pl-6 text-xs break-words" role="alert">
          {comoFrase(item.relato(t))}
        </p>
      )}
    </li>
  )
}

function Icone({ fase, curl }: { fase: Fase; curl: boolean }) {
  const t = useTextos()
  if (fase === 'detectando' || fase === 'importando') {
    return <Loader2 className="text-muted-foreground size-4 shrink-0 animate-spin" aria-hidden />
  }
  if (fase === 'feito') {
    return (
      <CheckCircle2
        className="text-status-ok size-4 shrink-0"
        aria-label={t.transferencia.importacao.importado}
      />
    )
  }
  if (fase === 'erro' || fase === 'recusado') {
    return (
      <XCircle
        className="text-destructive size-4 shrink-0"
        aria-label={t.transferencia.importacao.naoImportado}
      />
    )
  }
  return curl ? (
    <Terminal className="text-muted-foreground size-4 shrink-0" aria-hidden />
  ) : (
    <FileUp className="text-muted-foreground size-4 shrink-0" aria-hidden />
  )
}

/** O resumo da mescla das globais: quantas entraram, mudaram ou ficaram. */
function resumoDasGlobais(t: Textos, total: number, relato: GlobalsImportReport | undefined): string {
  const novas = relato?.created?.length ?? 0
  const mudadas = (relato?.overwritten?.length ?? 0) + (relato?.filled?.length ?? 0)
  return t.transferencia.importacao.globaisImportadas(total, novas, mudadas)
}

/** A frase do servidor como veio (já no idioma do pedido), ou a de reserva. */
function mensagem(err: unknown, padrao: Relato): Relato {
  if (err instanceof Error && err.message) {
    const doServidor = err.message
    return () => doServidor
  }
  return padrao
}
