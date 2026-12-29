import { useEffect, useMemo, useState } from 'react'
import { Loader2, RefreshCw, RotateCcw, Save } from 'lucide-react'
import { toast } from 'sonner'
import { CodeEditor } from '@/components/code-editor'
import { Section } from '@/components/settings/section'
import { Button } from '@/components/ui/button'
import { reportError } from '@/hooks/workspace/feedback'
import { formatarBytes, useTextos, type Textos } from '@/i18n'
import { ApiError, api } from '@/lib/api'
import { apiMockCodigo } from '@/lib/api-ia'
import type { MockState } from '@/lib/ia-types'
import { cortarParaATela, estadoFormatado, problemaDoEstado } from '@/lib/mock-codigo'
import type { MockServer } from '@/lib/types'

/** A mensagem do servidor, quando ele mandou uma; senão, a da tela. */
function mensagemDe(err: unknown, padrao: string): string {
  return err instanceof ApiError && err.message ? err.message : padrao
}

/**
 * O estado dos mocks com código da coleção, na aba Mock: o inicial (gravado,
 * editável, conferido na tela antes de ir) e o atual (o que os mocks
 * guardaram no mock que está no ar), com "Voltar ao inicial".
 *
 * Gravar o estado inicial — como salvar ou excluir um mock com código — volta
 * o estado do mock no ar a ele: a tela diz isso antes, e não depois.
 */
export function MockStateSettings({
  mock,
  onSalvo,
}: {
  mock: MockServer
  /** Depois de gravar o estado inicial: quem desenha a aba relê a configuração. */
  onSalvo: () => void
}) {
  const t = useTextos()
  const l = t.fluxos.servidorMock
  const gravado = mock.seed ?? ''
  const [rascunho, setRascunho] = useState(() => estadoFormatadoOuVazio(gravado))
  const [salvando, setSalvando] = useState(false)
  const [atual, setAtual] = useState<MockState | null>(null)
  const [erroDoAtual, setErroDoAtual] = useState<string | null>(null)
  const [lendo, setLendo] = useState(true)

  // Cada coleção tem o seu estado inicial: trocar de coleção (ou alguém gravar
  // outro, como a geração com IA) troca o que o campo mostra. Ajustado no
  // desenho, e não num efeito, para o campo nunca mostrar o da coleção anterior.
  const origem = `${mock.collectionId}\u0000${gravado}`
  const [origemDoRascunho, setOrigemDoRascunho] = useState(origem)
  if (origem !== origemDoRascunho) {
    setOrigemDoRascunho(origem)
    setRascunho(estadoFormatadoOuVazio(gravado))
  }

  // O estado chega a 4 MiB: formatado uma vez por leitura, e cortado para a tela.
  const estadoNaTela = useMemo(() => cortarParaATela(atual ? estadoFormatado(atual.state) : ''), [atual])

  const problema = problemaDoEstado(t, rascunho)
  const mudou = normalizado(rascunho) !== normalizado(gravado)

  // Cada "Atualizar" (e cada gravação) é uma leitura nova.
  const [leitura, setLeitura] = useState(0)
  const ler = () => {
    setLendo(true)
    setLeitura((n) => n + 1)
  }

  // Relido também quando o mock liga ou desliga: o estado em memória nasce e
  // morre com ele.
  useEffect(() => {
    let vivo = true
    apiMockCodigo
      .state(mock.collectionId)
      .then((s) => {
        if (!vivo) return
        setAtual(s)
        setErroDoAtual(null)
      })
      .catch((err) => {
        if (!vivo) return
        setAtual(null)
        setErroDoAtual(mensagemDe(err, t.fluxos.servidorMock.erroNoEstado))
      })
      .finally(() => {
        if (vivo) setLendo(false)
      })
    return () => {
      vivo = false
    }
  }, [mock.collectionId, mock.running, leitura, t])

  const salvar = async () => {
    if (problema) return
    setSalvando(true)
    try {
      // Vazio vale {}: grava vazio, que é como o servidor guarda "sem estado".
      const texto = rascunho.trim() === '' ? '' : rascunho
      await api.mockServer.update(mock.collectionId, { seed: texto })
      toast.success(l.estadoSalvo)
      onSalvo()
      ler()
    } catch (err) {
      reportError(err, l.erroAoSalvarEstado)
    } finally {
      setSalvando(false)
    }
  }

  const zerar = async () => {
    setLendo(true)
    try {
      setAtual(await apiMockCodigo.resetState(mock.collectionId))
      setErroDoAtual(null)
      toast.success(l.estadoZerado)
    } catch (err) {
      reportError(err, l.erroAoVoltarAoInicial)
    } finally {
      setLendo(false)
    }
  }

  return (
    <>
      <Section
        title={l.estadoInicial}
        hint={l.estadoInicialDica}
        action={
          <Button size="xs" onClick={() => void salvar()} disabled={salvando || !mudou || Boolean(problema)}>
            {salvando ? <Loader2 className="animate-spin" /> : <Save />} {l.salvarEstado}
          </Button>
        }
      >
        <CodeEditor
          aria-label={l.estadoInicial}
          value={rascunho}
          onChange={setRascunho}
          language="json"
          placeholder="{}"
          lineNumbers
          className="h-40"
        />
        {problema && (
          <p role="alert" className="text-destructive text-xs">
            {problema}
          </p>
        )}
        <p className="text-muted-foreground text-xs">{l.reinicia}</p>
      </Section>

      <Section
        title={l.estadoAtual}
        hint={l.estadoAtualDica}
        action={
          <div className="flex items-center gap-1">
            <Button variant="ghost" size="xs" onClick={ler} disabled={lendo}>
              <RefreshCw className={lendo ? 'animate-spin' : undefined} /> {t.comum.acoes.atualizar}
            </Button>
            <Button variant="outline" size="xs" onClick={() => void zerar()} disabled={lendo}>
              <RotateCcw /> {l.zerar}
            </Button>
          </div>
        }
      >
        <EstadoAtual t={t} atual={atual} erro={erroDoAtual} estadoNaTela={estadoNaTela} />
      </Section>
    </>
  )
}

/**
 * O estado atual: a linha de situação (no ar, com quanto; desligado; o erro)
 * e, com o servidor no ar, o estado em si — desligado, ele é o inicial, que já
 * está no editor logo acima. Só a linha de situação é região viva: o estado chega a
 * 256 Ki caracteres na tela, e seria lido inteiro a cada Atualizar ou Voltar ao inicial.
 */
export function EstadoAtual({
  t,
  atual,
  erro,
  estadoNaTela,
}: {
  t: Textos
  atual: MockState | null
  erro: string | null
  estadoNaTela: { texto: string; cortado: boolean }
}) {
  const l = t.fluxos.servidorMock
  return (
    <div className="flex flex-col gap-1.5 text-xs">
      <p role="status" aria-live="polite" className={erro ? 'text-destructive' : 'text-muted-foreground'}>
        {erro ?? (!atual ? l.estadoNaoLido : atual.running ? l.estadoNoAr(formatarBytes(atual.bytes)) : l.estadoDesligado)}
      </p>
      {!erro && atual?.running && (
        <>
          <pre className="bg-muted/40 max-h-60 overflow-auto rounded-md border px-2.5 py-1.5 font-mono text-[11px] whitespace-pre-wrap">
            {estadoNaTela.texto}
          </pre>
          {estadoNaTela.cortado && <p className="text-status-warn">{l.estadoCortado}</p>}
        </>
      )}
    </div>
  )
}

/** O estado gravado como o campo o mostra: indentado, e vazio quando não há. */
function estadoFormatadoOuVazio(texto: string): string {
  return texto.trim() === '' ? '' : estadoFormatado(texto)
}

/** Para comparar sem contar espaço: o JSON compacto, ou o texto como está. */
function normalizado(texto: string): string {
  if (texto.trim() === '') return ''
  try {
    return JSON.stringify(JSON.parse(texto))
  } catch {
    return texto
  }
}
