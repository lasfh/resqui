import { useEffect, useId, useRef, useState } from 'react'
import { PanelRightClose, PanelRightOpen } from 'lucide-react'
import { CodeEditor, type CodeEditorError } from '@/components/code-editor'
import { aplicarEdicao } from '@/components/code-editor-comandos'
import { usePmAutocomplete } from '@/components/script-autocomplete'
import { ScriptSnippets } from '@/components/script-snippets'
import { Button } from '@/components/ui/button'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { useTextos, type Textos } from '@/i18n'
import { apiScripts } from '@/lib/api-scripts'
import { comScript, contarLinhas } from '@/lib/script-results'
import { inserirTrecho } from '@/lib/script-snippets'
import type {
  CampoDoScript,
  NivelDoScript,
  ScriptSyntaxError,
  TrechoPronto,
  VerificarScript,
} from '@/lib/scripts-types'
import type { Scripts } from '@/lib/types'
import { cn } from '@/lib/utils'

/**
 * Quanto esperar depois da última tecla para conferir a sintaxe. Curto o
 * bastante para o erro aparecer enquanto se olha para a linha, longo o
 * bastante para não conferir no meio de uma palavra.
 */
const ATRASO_DA_VERIFICACAO = 600

/** A fase do campo, no nome que a API de scripts usa. */
const FASE: Record<CampoDoScript, 'prerequest' | 'test'> = { preRequest: 'prerequest', test: 'test' }


/** O erro de sintaxe como marca do editor. */
function marcaDe(erro: ScriptSyntaxError): CodeEditorError {
  return {
    line: Math.max(1, erro.line),
    column: erro.column > 0 ? erro.column : undefined,
    message: erro.name ? `${erro.name}: ${erro.message}` : erro.message,
  }
}

/** "12 linhas", "1 linha", "vazio". */
function textoDasLinhas(t: Textos, total: number): string {
  return total === 0 ? t.comum.estados.vazio : t.comum.contagens.linhas(total)
}

export interface ScriptsEditorProps {
  value: Scripts | undefined
  onChange: (scripts: Scripts) => void
  /** Só leitura: o código aparece, mas não se edita nem se insere trecho. */
  disabled?: boolean
  /** Onde o script está guardado; muda só o texto que explica a ordem de execução. */
  nivel?: NivelDoScript
  /**
   * Erros vindos de fora, por fase — os da última execução, por exemplo —, a
   * marcar além dos de sintaxe que o próprio editor confere. Só passe os que
   * são deste script: uma linha de erro do script da coleção marcada no da
   * requisição apontaria o lugar errado.
   */
  erros?: Partial<Record<CampoDoScript, readonly CodeEditorError[]>>
  /** A aba aberta, quando quem monta quer decidir. Sem isto o editor cuida sozinho. */
  aba?: CampoDoScript
  onAba?: (aba: CampoDoScript) => void
  /**
   * Quem confere a sintaxe enquanto se digita; o padrão é a API do Resqui, e
   * `null` desliga. Precisa ser estável (definida fora do componente ou num
   * `useCallback`): trocar de identidade confere de novo.
   */
  verificar?: VerificarScript | null
  /**
   * Prefixo dos ids dos campos, para o mesmo editor poder aparecer duas vezes
   * na tela — o da requisição e o da coleção, no diálogo por cima.
   */
  idPrefix?: string
  className?: string
}

/**
 * O editor dos scripts de um nível — requisição, pasta ou coleção: uma aba
 * para o de pré-requisição e outra para o de pós-resposta, com numeração de
 * linhas, conferência de sintaxe com atraso, trechos prontos e autocompletar
 * de `pm.*`.
 *
 * Só recebe e devolve `Scripts`; quem guarda, e quando, é quem o monta. O
 * estado local — aba aberta, painel de trechos, último erro de sintaxe — não
 * sobrevive a uma troca de requisição, então monte-o com `key` da aba.
 */
export function ScriptsEditor({
  value,
  onChange,
  disabled = false,
  nivel = 'request',
  erros,
  aba,
  onAba,
  verificar = apiScripts.check,
  idPrefix,
  className,
}: ScriptsEditorProps) {
  // O nome das abas, a ajuda de cada nível e o exemplo do campo vazio vêm do
  // dicionário: o nome da aba é o que o Postman usa hoje, e a ajuda explica a
  // ordem de execução, que é o que mais confunde.
  const t = useTextos()
  const textosDoEditor = t.scripts.editor
  // Abre no que tem conteúdo: quem só escreveu testes não quer cair no vazio.
  const [abaLocal, setAbaLocal] = useState<CampoDoScript>(() =>
    value?.test && !value?.preRequest ? 'test' : 'preRequest',
  )
  const campo = aba ?? abaLocal
  const trocarAba = (proxima: string) => {
    const nova = proxima as CampoDoScript
    if (aba === undefined) setAbaLocal(nova)
    onAba?.(nova)
  }
  const [comTrechos, setComTrechos] = useState(true)

  const codigo = value?.[campo] ?? ''
  const base = useId()
  const prefixo = idPrefix ?? base

  // O último erro de sintaxe de cada fase; null quando a conferência passou.
  const [sintaxe, setSintaxe] = useState<Partial<Record<CampoDoScript, CodeEditorError | null>>>(
    {},
  )

  useEffect(() => {
    if (!verificar || codigo.trim() === '') return
    const controle = new AbortController()
    const espera = setTimeout(() => {
      verificar(codigo, controle.signal)
        .then((r) => {
          setSintaxe((atual) => ({ ...atual, [campo]: r.ok ? null : marcaDe(r.error) }))
        })
        .catch(() => {
          // Conferir é ajuda, não requisito: servidor fora do ar, rota que esta
          // versão do servidor ainda não tem ou conferência cancelada não
          // merecem aviso. O erro de verdade aparece quando o script roda.
        })
    }, ATRASO_DA_VERIFICACAO)
    return () => {
      clearTimeout(espera)
      controle.abort()
    }
  }, [codigo, campo, verificar])

  // Um erro de sintaxe vale até a próxima conferência, mesmo com o código já
  // mudado: apagar a marca a cada tecla faria ela piscar enquanto se corrige.
  // Script apagado não tem erro nenhum.
  const erroDeSintaxe = codigo.trim() === '' ? null : (sintaxe[campo] ?? null)
  const marcas: CodeEditorError[] = [
    ...(erroDeSintaxe ? [erroDeSintaxe] : []),
    ...(erros?.[campo] ?? []),
  ]

  const moldura = useRef<HTMLDivElement>(null)
  const autocompletar = usePmAutocomplete({ moldura, fase: FASE[campo], enabled: !disabled })

  const mudar = (fase: CampoDoScript, texto: string) => {
    if (disabled) return
    onChange(comScript(value, fase, texto))
  }

  /**
   * Insere o trecho no cursor do editor aberto. O campo guarda a seleção mesmo
   * sem foco, então o lugar é o último onde se clicou; num campo que nunca
   * recebeu foco, é o fim do texto.
   */
  const inserir = (trecho: TrechoPronto) => {
    const area = moldura.current?.querySelector('textarea')
    if (!area || disabled) return
    autocompletar.fechar()
    const { value: texto, selectionStart: inicio, selectionEnd: fim } = area
    aplicarEdicao(area, inserirTrecho(texto, inicio, fim, trecho.codigo))
  }

  return (
    <Tabs
      value={campo}
      onValueChange={trocarAba}
      className={cn('flex h-full min-h-0 flex-col gap-2', className)}
    >
      <div className="flex shrink-0 flex-wrap items-center gap-2">
        <TabsList aria-label={textosDoEditor.rotuloDasFases}>
          {(['preRequest', 'test'] as const).map((c) => (
            <TabsTrigger key={c} value={c} className="text-xs">
              {textosDoEditor.fases[c]}
              {value?.[c]?.trim() && (
                <>
                  <span aria-hidden className="bg-primary size-1.5 rounded-full" />
                  <span className="sr-only">{textosDoEditor.comScript}</span>
                </>
              )}
            </TabsTrigger>
          ))}
        </TabsList>
        <span className="text-muted-foreground ml-auto font-mono text-[11px] tabular-nums">
          {textoDasLinhas(t, contarLinhas(codigo))}
        </span>
        <Button
          variant="ghost"
          size="xs"
          onClick={() => setComTrechos((v) => !v)}
          aria-pressed={comTrechos}
          title={comTrechos ? textosDoEditor.esconderTrechos : textosDoEditor.mostrarTrechos}
        >
          {comTrechos ? <PanelRightClose /> : <PanelRightOpen />}
          {textosDoEditor.trechos}
        </Button>
      </div>

      {(['preRequest', 'test'] as const).map((c) => (
        <TabsContent key={c} value={c} className="flex min-h-0 flex-1 flex-col gap-2">
          <p className="text-muted-foreground shrink-0 text-xs">
            {textosDoEditor.ajuda[nivel][c]}
          </p>
          <div className="flex min-h-0 flex-1 gap-3">
            <div
              ref={moldura}
              className="relative flex min-h-0 min-w-0 flex-1 flex-col"
              onKeyDownCapture={autocompletar.onKeyDownCapture}
              onKeyUp={autocompletar.onKeyUp}
              onClick={autocompletar.fechar}
              onScrollCapture={autocompletar.fechar}
              onBlur={(e) => {
                if (!e.currentTarget.contains(e.relatedTarget as Node | null)) autocompletar.fechar()
              }}
            >
              {/* Um fieldset desligado desliga o campo do editor sem o editor
                  precisar saber de "só leitura". */}
              <fieldset
                disabled={disabled}
                className="m-0 flex min-h-0 min-w-0 flex-1 flex-col border-0 p-0"
              >
                <CodeEditor
                  id={`${prefixo}-${c}`}
                  aria-label={textosDoEditor.nomeDoCampo[c]}
                  value={value?.[c] ?? ''}
                  onChange={(texto) => mudar(c, texto)}
                  language="javascript"
                  lineNumbers
                  wrap={false}
                  errors={marcas}
                  placeholder={textosDoEditor.exemplo[c]}
                  className={cn('min-h-40 flex-1', disabled && 'opacity-70')}
                />
              </fieldset>
              {autocompletar.popup}
              {autocompletar.anuncio}
            </div>
            {comTrechos && (
              <ScriptSnippets
                fase={FASE[c]}
                onInserir={inserir}
                disabled={disabled}
                className="w-52 shrink-0"
              />
            )}
          </div>
        </TabsContent>
      ))}
    </Tabs>
  )
}
