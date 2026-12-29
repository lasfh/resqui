import { useState } from 'react'
import { AlertTriangle, Download, Loader2 } from 'lucide-react'
import { toast } from 'sonner'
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
import { useTextos, type Textos } from '@/i18n'
import { apiPortable, salvarArquivo, type AvisosDoArquivo } from '@/lib/api-portable'
import { comoFrase } from '@/lib/format'
import type { ArquivoExportado, CollectionExportFormat } from '@/lib/portable-types'
import type { Environment } from '@/lib/types'
import { cn } from '@/lib/utils'

/** O que exportar. */
export type AlvoDaExportacao =
  | {
      tipo: 'colecao'
      id: string
      nome: string
      /**
       * Os ambientes da coleção. No formato do Postman eles não cabem na
       * coleção, e o diálogo oferece exportá-los um a um.
       */
      environments?: Pick<Environment, 'id' | 'name'>[]
    }
  | { tipo: 'ambiente'; id: string; nome: string }
  | { tipo: 'globais' }

interface ExportDialogProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  /** Nulo com o diálogo fechado. */
  alvo: AlvoDaExportacao | null
}

// Os nomes dos formatos são nomes de produto, iguais em toda língua; a
// descrição é lida do dicionário a cada desenho.
const FORMATOS: {
  valor: CollectionExportFormat
  rotulo: string
  descricao: (t: Textos) => string
}[] = [
  { valor: 'resqui', rotulo: 'Resqui', descricao: (t) => t.transferencia.exportacao.formatoResqui },
  {
    valor: 'postman',
    rotulo: 'Postman v2.1',
    descricao: (t) => t.transferencia.exportacao.formatoPostman,
  },
]

/**
 * O que não tem lugar numa coleção do Postman, e o que acontece com cada coisa.
 * É a mesma lista dos avisos de `postman.Export`, no servidor: mostrada antes
 * de exportar, para a escolha do formato ser informada, e não descoberta depois.
 * Montada na hora de desenhar, no idioma em vigor. Sem ambientes na coleção, a
 * linha deles sai: ela manda exportar cada um na lista abaixo, que não existe.
 */
function perdasNoPostman(t: Textos, temAmbientes: boolean): [string, string][] {
  const p = t.transferencia.exportacao.perdas
  return [
    [p.headers, p.headersDestino],
    [p.cookies, p.cookiesDestino],
    [p.opcoes, p.opcoesDestino],
    ...(temAmbientes ? [[p.ambientes, p.ambientesDestino] as [string, string]] : []),
    [p.mocks, p.mocksDestino],
    [p.arquivos, p.arquivosDestino],
  ]
}

/**
 * Um erro para a tela: a frase do servidor como veio (já no idioma do pedido),
 * ou a de reserva, lida do dicionário a cada desenho.
 */
type Erro = (t: Textos) => string

/**
 * Exportar uma coleção (no formato do resqui ou no do Postman), um ambiente ou
 * as globais (nos formatos do Postman). O arquivo é montado pelo servidor e
 * baixado como veio.
 */
export function ExportDialog({ open, onOpenChange, alvo }: ExportDialogProps) {
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      {open && alvo && <ExportForm alvo={alvo} onOpenChange={onOpenChange} />}
    </Dialog>
  )
}

function ExportForm({
  alvo,
  onOpenChange,
}: {
  alvo: AlvoDaExportacao
  onOpenChange: (open: boolean) => void
}) {
  const t = useTextos()
  const [formato, setFormato] = useState<CollectionExportFormat>('resqui')
  // O que está sendo baixado agora: 'principal' ou o id de um ambiente.
  const [baixando, setBaixando] = useState<string | null>(null)
  const [erro, setErro] = useState<Erro | null>(null)
  // Os avisos reais do que já foi exportado, quando o servidor mandou algum: o
  // diálogo fica aberto para eles serem lidos, em vez de fechar no download.
  const [avisos, setAvisos] = useState<AvisosDoArquivo[]>([])
  // O arquivo pedido já saiu, com avisos: a tela passa a ser a deles, e o
  // formulário dá lugar. Baixar um ambiente da lista não a desfaz.
  const [exportado, setExportado] = useState(false)

  const baixar = async (chave: string, buscar: () => Promise<ArquivoExportado>, fechar: boolean) => {
    setBaixando(chave)
    setErro(null)
    try {
      const arquivo = await buscar()
      salvarArquivo(arquivo)
      toast.success(t.transferencia.exportacao.arquivoSalvo(arquivo.nome))
      const novos = arquivo.avisos ?? []
      // Baixar de novo troca os avisos daquele arquivo, em vez de repeti-los.
      setAvisos((atuais) => [
        ...atuais.filter((a) => a.arquivo !== arquivo.nome),
        ...(novos.length > 0 ? [{ arquivo: arquivo.nome, avisos: novos }] : []),
      ])
      if (!fechar) return
      if (novos.length > 0) setExportado(true)
      else onOpenChange(false)
    } catch (err) {
      if (err instanceof Error) {
        const doServidor = err.message
        setErro(() => () => doServidor)
      } else {
        setErro(() => (t: Textos) => t.transferencia.exportacao.naoFoiPossivelExportar)
      }
    } finally {
      setBaixando(null)
    }
  }

  const exportarPrincipal = () => {
    switch (alvo.tipo) {
      case 'colecao':
        return baixar('principal', () => apiPortable.exportarColecao(alvo.id, formato, alvo.nome), true)
      case 'ambiente':
        return baixar('principal', () => apiPortable.exportarAmbiente(alvo.id, alvo.nome), true)
      case 'globais':
        return baixar('principal', () => apiPortable.exportarGlobais(), true)
    }
  }

  const ex = t.transferencia.exportacao
  const titulo =
    alvo.tipo === 'globais'
      ? ex.tituloGlobais
      : alvo.tipo === 'ambiente'
        ? ex.tituloAmbiente(alvo.nome)
        : ex.tituloColecao(alvo.nome)

  const descricao =
    alvo.tipo === 'colecao'
      ? ex.descricaoColecao
      : alvo.tipo === 'ambiente'
        ? ex.descricaoAmbiente
        : ex.descricaoGlobais

  const ambientes = alvo.tipo === 'colecao' ? (alvo.environments ?? []) : []

  const listaDeAmbientes = formato === 'postman' && ambientes.length > 0 && (
    <div className="grid gap-1.5">
      <p className="text-muted-foreground text-xs">{ex.ambientesDaColecao}</p>
      <ul className="overflow-hidden rounded-lg border">
        {ambientes.map((env) => (
          <li key={env.id} className="flex items-center gap-2 border-b px-3 py-1.5 last:border-b-0">
            <span className="min-w-0 flex-1 truncate text-sm">{env.name}</span>
            <Button
              variant="outline"
              size="xs"
              disabled={baixando !== null}
              onClick={() =>
                void baixar(env.id, () => apiPortable.exportarAmbiente(env.id, env.name), false)
              }
              aria-label={ex.exportarAmbiente(env.name)}
            >
              {baixando === env.id ? <Loader2 className="animate-spin" /> : <Download />}
              {t.comum.acoes.exportar}
            </Button>
          </li>
        ))}
      </ul>
    </div>
  )

  return (
    <DialogContent className="flex max-h-[85vh] flex-col sm:max-w-2xl">
      <DialogHeader>
        <DialogTitle>{titulo}</DialogTitle>
        <DialogDescription className={cn(exportado && 'sr-only')}>{descricao}</DialogDescription>
      </DialogHeader>

      <div className="-mx-1 min-h-0 flex-1 space-y-4 overflow-y-auto px-1">
        {alvo.tipo === 'colecao' && !exportado && (
          <>
            <div role="group" aria-label={t.comum.campos.formato} className="grid gap-2 sm:grid-cols-2">
              {FORMATOS.map((f) => (
                <button
                  key={f.valor}
                  type="button"
                  aria-pressed={formato === f.valor}
                  onClick={() => setFormato(f.valor)}
                  className={cn(
                    'focus-visible:ring-ring/40 rounded-lg border p-3 text-left transition-colors outline-none focus-visible:ring-[3px]',
                    formato === f.valor ? 'border-primary bg-primary/5' : 'hover:bg-muted/50',
                  )}
                >
                  <span className="block text-sm font-medium">{f.rotulo}</span>
                  <span className="text-muted-foreground mt-1 block text-xs">{f.descricao(t)}</span>
                </button>
              ))}
            </div>

            {formato === 'postman' && (
              <section aria-labelledby="perdas-postman" className="grid gap-2">
                <h3 id="perdas-postman" className="text-sm font-medium">
                  {ex.oQueMuda}
                </h3>
                <div className="overflow-hidden rounded-lg border">
                  <table className="w-full text-xs">
                    <tbody>
                      {perdasNoPostman(t, ambientes.length > 0).map(([coisa, destino]) => (
                        <tr key={coisa} className="border-b last:border-b-0">
                          <th scope="row" className="w-44 px-3 py-1.5 text-left align-top font-medium">
                            {coisa}
                          </th>
                          <td className="text-muted-foreground px-3 py-1.5">{destino}</td>
                        </tr>
                      ))}
                    </tbody>
                  </table>
                </div>

                {listaDeAmbientes}
              </section>
            )}
          </>
        )}

        {avisos.length > 0 && (
          <section aria-live="polite" className="grid gap-1.5">
            {exportado && <p className="text-sm font-medium">{ex.salvoComAvisos}</p>}
            <ImportWarnings porArquivo={avisos} />
          </section>
        )}

        {exportado && listaDeAmbientes}
      </div>

      {/* Fora da área que rola: o aviso e o erro valem para o botão logo abaixo.
          Depois de exportar, o aviso fica enquanto houver um ambiente a baixar. */}
      {(!exportado || listaDeAmbientes) && (
        <p className="text-muted-foreground flex items-start gap-2 text-xs">
          <AlertTriangle className="text-status-warn mt-px size-3.5 shrink-0" aria-hidden />
          <span>{ex.textoClaro}</span>
        </p>
      )}

      {erro && (
        <p role="alert" className="text-destructive text-sm">
          {comoFrase(erro(t))}
        </p>
      )}

      <DialogFooter>
        {exportado ? (
          <Button onClick={() => onOpenChange(false)}>{t.comum.acoes.fechar}</Button>
        ) : (
          <>
            <Button variant="outline" onClick={() => onOpenChange(false)}>
              {t.comum.acoes.cancelar}
            </Button>
            <Button onClick={() => void exportarPrincipal()} disabled={baixando !== null}>
              {baixando === 'principal' ? <Loader2 className="animate-spin" /> : <Download />}
              {t.comum.acoes.exportar}
            </Button>
          </>
        )}
      </DialogFooter>
    </DialogContent>
  )
}
