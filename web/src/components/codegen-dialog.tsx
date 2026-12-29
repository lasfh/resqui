import { useEffect, useRef, useState } from 'react'
import { AlertTriangle, Loader2 } from 'lucide-react'
import { CodeBlock } from '@/components/code-block'
import { CopyButton } from '@/components/copy-button'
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
import { useTextos, type Textos } from '@/i18n'
import {
  aceitaShell,
  alvoInicial,
  CHAVE_DO_ALVO,
  CHAVE_DO_SHELL,
  carregarAlvos,
  corpoDoCodigo,
  ehShell,
  gerarCodigo,
  gravarPreferencia,
  lerPreferencia,
  realceDoAlvo,
  ROTULO_DO_SHELL,
  SHELLS,
} from '@/lib/api-codegen'
import { comoFrase } from '@/lib/format'
import type { CodegenResult, CodegenShell, CodegenTarget } from '@/lib/portable-types'
import type { Environment, RequestModel } from '@/lib/types'

interface CodegenDialogProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  /** Nome da requisição, para o título. */
  name: string
  /**
   * O id da requisição salva. Um id de rascunho (`draft:N`) ou nulo é um
   * rascunho nunca salvo: vale só o `draft`.
   */
  requestId?: string | null
  /** O que está na tela, com as edições ainda não salvas. */
  draft?: RequestModel | null
  /** Os ambientes da coleção, para o seletor. */
  environments: Pick<Environment, 'id' | 'name'>[]
  /** O ambiente com que o diálogo abre — o ativo. */
  environmentId: string | null
}

/**
 * Um erro para a tela: a frase do servidor como veio (já no idioma do pedido),
 * ou a de reserva, lida do dicionário a cada desenho para acompanhar a troca.
 */
type Erro = (t: Textos) => string

/** A frase do servidor, ou a reserva quando o erro não traz nenhuma. */
function erroDe(err: unknown, reserva: Erro): Erro {
  if (err instanceof Error) {
    const mensagem = err.message
    return () => mensagem
  }
  return reserva
}

/** Valor do seletor para "sem ambiente": o Select do Radix não aceita vazio. */
const SEM_AMBIENTE = '__nenhum__'

/**
 * A lista de alvos muda só quando o servidor muda: buscada uma vez por página,
 * e não a cada abertura do diálogo. Uma falha esquece a promessa, para a
 * próxima abertura tentar de novo.
 */
let alvosEmCache: Promise<CodegenTarget[]> | null = null

function alvos(): Promise<CodegenTarget[]> {
  alvosEmCache ??= carregarAlvos().catch((err: unknown) => {
    alvosEmCache = null
    throw err
  })
  return alvosEmCache
}

/**
 * Gera o código equivalente à requisição em várias linguagens — cURL, fetch,
 * Python, Go, HTTPie... — para rodar fora do resqui.
 *
 * Mostra o código antes de copiar, em vez de mandá-lo direto para a área de
 * transferência: ele leva token, cookies e variáveis já resolvidos, e quem vai
 * colar isso num terminal ou num chamado merece ver o que está levando junto.
 * Vale também para um rascunho nunca salvo — o que vai ao servidor é o que
 * está na tela.
 */
export function CodegenDialog({ open, onOpenChange, ...props }: CodegenDialogProps) {
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      {open && <CodegenForm onOpenChange={onOpenChange} {...props} />}
    </Dialog>
  )
}

function CodegenForm({
  onOpenChange,
  name,
  requestId,
  draft,
  environments,
  environmentId,
}: Omit<CodegenDialogProps, 'open'>) {
  const t = useTextos()
  const [lista, setLista] = useState<CodegenTarget[] | null>(null)
  const [alvo, setAlvo] = useState<string | null>(null)
  const [shell, setShell] = useState<CodegenShell>(() => {
    const lembrado = lerPreferencia(CHAVE_DO_SHELL)
    return ehShell(lembrado) ? lembrado : 'bash'
  })
  const [ambiente, setAmbiente] = useState<string>(
    environmentId && environments.some((e) => e.id === environmentId) ? environmentId : SEM_AMBIENTE,
  )
  const [resultado, setResultado] = useState<CodegenResult | null>(null)
  const [erro, setErro] = useState<Erro | null>(null)
  const [gerando, setGerando] = useState(false)
  // Cada pedido tem um número; só a resposta do último entra na tela. Trocar
  // de alvo depressa não pode deixar o código de um com o rótulo de outro.
  const pedido = useRef(0)

  /**
   * Pede o código com as escolhas dadas. Chamado por quem muda uma escolha —
   * e não por um efeito que observa as três —, para cada troca disparar um
   * pedido só.
   */
  const gerar = (escolha: { alvo: string; shell: CodegenShell; ambiente: string }) => {
    const numero = ++pedido.current
    setGerando(true)
    setErro(null)
    const payload = corpoDoCodigo({ requestId, draft }, escolha.alvo, {
      environmentId: escolha.ambiente === SEM_AMBIENTE ? null : escolha.ambiente,
      shell: escolha.shell,
    })
    gerarCodigo(payload)
      .then((r) => {
        if (numero === pedido.current) setResultado(r)
      })
      .catch((err: unknown) => {
        if (numero !== pedido.current) return
        setResultado(null)
        setErro(() => erroDe(err, (t) => t.transferencia.codigo.naoFoiPossivelGerar))
      })
      .finally(() => {
        if (numero === pedido.current) setGerando(false)
      })
  }

  // A primeira geração sai quando a lista de alvos chega. O rascunho é o do
  // momento em que o diálogo abriu: ele não acompanha a digitação na aba.
  const primeira = useRef({ shell, ambiente, gerar })
  useEffect(() => {
    let vivo = true
    alvos()
      .then((recebidos) => {
        if (!vivo) return
        const inicial = alvoInicial(recebidos, lerPreferencia(CHAVE_DO_ALVO))
        setLista(recebidos)
        setAlvo(inicial)
        const { shell: s, ambiente: a, gerar: g } = primeira.current
        g({ alvo: inicial, shell: s, ambiente: a })
      })
      .catch((err: unknown) => {
        if (vivo) setErro(() => erroDe(err, (t) => t.transferencia.codigo.naoFoiPossivelListar))
      })
    return () => {
      vivo = false
    }
  }, [])

  const escolherAlvo = (id: string) => {
    setAlvo(id)
    gravarPreferencia(CHAVE_DO_ALVO, id)
    gerar({ alvo: id, shell, ambiente })
  }

  const escolherShell = (valor: string) => {
    if (!ehShell(valor)) return
    setShell(valor)
    gravarPreferencia(CHAVE_DO_SHELL, valor)
    if (alvo) gerar({ alvo, shell: valor, ambiente })
  }

  const escolherAmbiente = (valor: string) => {
    setAmbiente(valor)
    if (alvo) gerar({ alvo, shell, ambiente: valor })
  }

  const alvoAtual = lista?.find((a) => a.id === alvo)
  const linguagem = realceDoAlvo(resultado?.language || alvoAtual?.language || '')

  return (
    <DialogContent className="flex max-h-[85vh] flex-col sm:max-w-3xl">
      <DialogHeader>
        <DialogTitle>{t.transferencia.codigo.titulo(name)}</DialogTitle>
        <DialogDescription>{t.transferencia.codigo.descricao}</DialogDescription>
      </DialogHeader>

      <div className="flex flex-wrap items-end gap-3">
        <div className="grid gap-1.5">
          <Label htmlFor="codegen-alvo" className="text-xs">
            {t.transferencia.codigo.linguagem}
          </Label>
          <Select value={alvo ?? ''} onValueChange={escolherAlvo} disabled={!lista}>
            <SelectTrigger id="codegen-alvo" size="sm" className="w-56 text-xs">
              <SelectValue placeholder={t.comum.mensagens.carregando} />
            </SelectTrigger>
            <SelectContent>
              {lista?.map((a) => (
                <SelectItem key={a.id} value={a.id}>
                  {a.label}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </div>

        {alvo && aceitaShell(alvo) && (
          <div className="grid gap-1.5">
            <Label htmlFor="codegen-shell" className="text-xs">
              {t.transferencia.codigo.shell}
            </Label>
            <Select value={shell} onValueChange={escolherShell}>
              <SelectTrigger id="codegen-shell" size="sm" className="w-52 text-xs">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                {SHELLS.map((s) => (
                  <SelectItem key={s} value={s}>
                    {ROTULO_DO_SHELL[s](t)}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </div>
        )}

        <div className="grid gap-1.5">
          <Label htmlFor="codegen-ambiente" className="text-xs">
            {t.comum.termos.ambiente}
          </Label>
          <Select value={ambiente} onValueChange={escolherAmbiente}>
            <SelectTrigger id="codegen-ambiente" size="sm" className="w-48 text-xs">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value={SEM_AMBIENTE}>{t.comum.termos.semAmbiente}</SelectItem>
              {environments.map((e) => (
                <SelectItem key={e.id} value={e.id}>
                  {e.name}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </div>

        {gerando && (
          <Loader2
            className="text-muted-foreground mb-2 size-4 animate-spin"
            aria-label={t.transferencia.codigo.gerando}
          />
        )}
      </div>

      <div className="min-h-0 flex-1 overflow-y-auto" aria-busy={gerando}>
        {erro ? (
          // A recusa de um alvo — o fetch não manda corpo em GET, o HTTPie não
          // escreve certo campo — é frase do servidor, e diz o motivo exato.
          <p role="alert" className="text-destructive rounded-lg border p-3 text-sm">
            {comoFrase(erro(t))}
          </p>
        ) : resultado ? (
          <CodeBlock
            code={resultado.code}
            language={linguagem}
            className={gerando ? 'opacity-60 transition-opacity' : undefined}
          />
        ) : (
          <p className="text-muted-foreground py-8 text-center text-sm">
            {t.transferencia.codigo.montando}
          </p>
        )}

        {!erro &&
          resultado?.warnings?.map((nota) => (
            <p key={nota} className="text-muted-foreground mt-3 flex items-start gap-2 text-xs">
              <AlertTriangle className="text-status-warn mt-px size-3.5 shrink-0" aria-hidden />
              {nota}
            </p>
          ))}
      </div>

      <DialogFooter>
        <Button variant="outline" onClick={() => onOpenChange(false)}>
          {t.comum.acoes.fechar}
        </Button>
        {resultado && !erro && (
          <CopyButton
            text={resultado.code}
            variant="default"
            size="default"
            label={t.transferencia.codigo.copiar}
          />
        )}
      </DialogFooter>
    </DialogContent>
  )
}
