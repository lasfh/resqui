import { useId, useState } from 'react'
import { Braces, ChevronRight, Sparkles } from 'lucide-react'
import { BodyFieldsEditor } from '@/components/body-fields-editor'
import { FilePicker } from '@/components/file-picker'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { CodeEditor } from '@/components/code-editor'
import { GraphQLEditor, OperacaoGraphQL } from '@/components/graphql-editor'
import { useTextos, type Textos } from '@/i18n'
import { prettyJson, prettyXml } from '@/lib/format'
import { corpoGraphQL } from '@/lib/graphql-body'
import type { Language } from '@/lib/highlight'
import type { Body, BodyField, BodyMode, RawType } from '@/lib/types'
import { cn } from '@/lib/utils'

/**
 * O nome de cada modo no seletor. Raw, Form URL-encoded, Multipart e GraphQL
 * são nomes de formato, iguais em toda língua. A tabela guarda funções, e não
 * o texto, para acompanhar a troca de idioma.
 */
const MODE_LABELS: Record<BodyMode, (t: Textos) => string> = {
  none: (t) => t.requisicao.corpo.semCorpo,
  raw: () => 'Raw',
  form: () => 'Form URL-encoded',
  multipart: () => 'Multipart',
  binary: (t) => t.requisicao.corpo.binario,
  graphql: () => 'GraphQL',
  grpc: () => 'gRPC',
}

/**
 * Os modos que o seletor oferece: os que têm editor aqui. Um modo que o modelo
 * conhece e este componente ainda não edita só aparece quando a requisição já
 * veio nele — de uma importação —, para o seletor não ficar em branco.
 */
const MODOS_COM_EDITOR: BodyMode[] = ['none', 'raw', 'form', 'multipart', 'binary', 'graphql']

/** Os modos em que o editor ocupa a altura toda do painel. */
const MODOS_ALTOS: BodyMode[] = ['raw', 'graphql']

const RAW_LABELS: Record<RawType, (t: Textos) => string> = {
  json: () => 'JSON',
  text: (t) => t.requisicao.corpo.texto,
  xml: () => 'XML',
  html: () => 'HTML',
  javascript: () => 'JavaScript',
}

/** Tipo de corpo escolhido pelo usuário para o tokenizador correspondente. */
const LINGUAGEM: Record<RawType, Language> = {
  json: 'json',
  xml: 'xml',
  html: 'xml',
  javascript: 'javascript',
  text: 'plain',
}

interface BodyEditorProps {
  body: Body
  onChange: (b: Body) => void
  /**
   * Chamado quando a pessoa escolhe o corpo GraphQL no seletor, depois do
   * `onChange`. É a deixa para o painel sugerir POST e o Content-Type JSON
   * (`sugestaoGraphQL`, lib/graphql-body.ts): método e headers não são deste
   * editor, que só conhece o corpo.
   */
  onGraphQLChosen?: () => void
  /**
   * Quando definido (a requisição tem schema OpenAPI/Swagger de corpo), exibe
   * o botão para gerar um rascunho de corpo com IA.
   */
  onGenerateWithAI?: () => void
}

/**
 * O corpo da requisição, no modo escolhido. Trocar de modo não apaga o que foi
 * escrito no anterior: voltar a ele encontra tudo como estava, e só o modo em
 * vigor é enviado.
 */
export function BodyEditor({ body, onChange, onGraphQLChosen, onGenerateWithAI }: BodyEditorProps) {
  const t = useTextos()
  const c = t.requisicao.corpo
  const set = (patch: Partial<Body>) => onChange({ ...body, ...patch })
  const rawType = body.rawType ?? 'json'
  const semEditor = !MODOS_COM_EDITOR.includes(body.mode)
  const modos = semEditor ? [...MODOS_COM_EDITOR, body.mode] : MODOS_COM_EDITOR

  const escolherModo = (mode: BodyMode) => {
    if (mode !== 'graphql') {
      set({ mode })
      return
    }
    // Os três campos vão sempre escritos, mesmo vazios: o PUT do servidor
    // mescla, e um campo ausente manteria o valor antigo que se quis apagar.
    set({ mode, graphql: corpoGraphQL(body) })
    if (body.mode !== 'graphql') onGraphQLChosen?.()
  }

  return (
    // Só os modos de editor de código esticam: o editor deve ocupar a altura
    // toda, enquanto uma lista de campos fica com a altura do seu conteúdo.
    <div className={cn('flex flex-col gap-3', MODOS_ALTOS.includes(body.mode) && 'h-full')}>
      <div className="flex flex-wrap items-center gap-2">
        <Select value={body.mode} onValueChange={(v) => escolherModo(v as BodyMode)}>
          <SelectTrigger size="sm" className="w-48" aria-label={c.tipoDoCorpo}>
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            {modos.map((m) => (
              <SelectItem key={m} value={m}>
                {MODE_LABELS[m]?.(t) ?? m}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>

        {body.mode === 'raw' && (
          <>
            <Select value={rawType} onValueChange={(v) => set({ rawType: v as RawType })}>
              <SelectTrigger size="sm" className="w-36" aria-label={t.comum.campos.formato}>
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                {(Object.keys(RAW_LABELS) as RawType[]).map((tipo) => (
                  <SelectItem key={tipo} value={tipo}>
                    {RAW_LABELS[tipo](t)}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
            {(rawType === 'json' || rawType === 'xml') && (
              <Button
                variant="ghost"
                size="sm"
                onClick={() =>
                  set({
                    raw: rawType === 'json' ? prettyJson(body.raw ?? '') : prettyXml(body.raw ?? ''),
                  })
                }
              >
                <Braces /> {c.formatar}
              </Button>
            )}
          </>
        )}

        {body.mode === 'graphql' && (
          <OperacaoGraphQL value={corpoGraphQL(body)} onChange={(graphql) => set({ graphql })} />
        )}

        {onGenerateWithAI && (
          <Button
            variant="outline"
            size="sm"
            className="ml-auto"
            onClick={onGenerateWithAI}
            title={c.gerarIA.botaoDica}
          >
            <Sparkles /> {c.gerarIA.botao}
          </Button>
        )}
      </div>

      {semEditor && (
        <p className="text-muted-foreground py-6 text-center text-sm">
          {c.semEditor}
        </p>
      )}

      {body.mode === 'raw' && (
        <CodeEditor
          value={body.raw ?? ''}
          onChange={(raw) => set({ raw })}
          language={LINGUAGEM[rawType]}
          suggestVars
          placeholder={rawType === 'json' ? c.jsonPlaceholder : ''}
          // Ocupa a altura do painel; o mínimo só evita que ele suma quando a
          // divisória é arrastada para muito perto do topo.
          className="min-h-40 flex-1"
        />
      )}

      {(body.mode === 'form' || body.mode === 'multipart') && (
        <BodyFieldsEditor
          items={body.fields ?? []}
          onChange={(fields) => set({ fields })}
          allowFiles={body.mode === 'multipart'}
          emptyHint={c.semCampos}
        />
      )}

      {body.mode === 'multipart' && (body.fields ?? []).length > 0 && (
        <PartContentTypes fields={body.fields ?? []} onChange={(fields) => set({ fields })} />
      )}

      {body.mode === 'graphql' && (
        <GraphQLEditor value={corpoGraphQL(body)} onChange={(graphql) => set({ graphql })} />
      )}

      {body.mode === 'binary' && (
        <div className="flex flex-col gap-2">
          <FilePicker fileId={body.fileId} onChange={(fileId) => set({ fileId })} />
          <p className="text-muted-foreground text-xs">
            {c.binarioExplicacao}
          </p>
        </div>
      )}
    </div>
  )
}

/**
 * O Content-Type de cada parte de um multipart. Fica recolhido: quase sempre o
 * padrão serve — texto vai como texto, arquivo com o tipo do próprio arquivo —,
 * e uma coluna a mais na tabela de campos apertaria o que se usa toda hora
 * para mostrar o que se usa quase nunca. Fica aberta enquanto alguma parte
 * tiver tipo, para ele não ficar escondido de quem abre a requisição.
 */
function PartContentTypes({
  fields,
  onChange,
}: {
  fields: BodyField[]
  onChange: (fields: BodyField[]) => void
}) {
  const t = useTextos()
  const c = t.requisicao.corpo
  const algumTipo = fields.some((f) => (f.contentType ?? '') !== '')
  const [aberto, setAberto] = useState(false)
  const lista = useId()
  const visivel = aberto || algumTipo

  const update = (index: number, contentType: string) =>
    onChange(fields.map((f, i) => (i === index ? { ...f, contentType } : f)))

  return (
    <div className="flex flex-col gap-2">
      {algumTipo ? (
        // Com uma parte tipada a lista não recolhe: esconder um valor que muda
        // o envio é a surpresa que o recolhimento existe para evitar.
        <span className="text-muted-foreground px-1 text-xs font-medium">
          {c.contentTypeDasPartes}
        </span>
      ) : (
        <Button
          variant="ghost"
          size="xs"
          className="text-muted-foreground self-start"
          aria-expanded={aberto}
          aria-controls={lista}
          onClick={() => setAberto(!aberto)}
        >
          <ChevronRight className={cn('transition-transform', aberto && 'rotate-90')} />
          {c.contentTypeDasPartes}
        </Button>
      )}

      {visivel && (
        <div id={lista} className="overflow-hidden rounded-lg border">
          {fields.map((field, index) => {
            const arquivo = field.type === 'file'
            return (
              <div
                key={index}
                className="grid grid-cols-[minmax(6rem,0.8fr)_1.4fr] items-center gap-2 border-b px-2 py-1.5 last:border-b-0"
              >
                <span
                  className={cn(
                    'truncate px-3 font-mono text-xs',
                    (!field.enabled || field.key === '') && 'text-muted-foreground',
                  )}
                >
                  {field.key || t.comum.estados.semNome}
                </span>
                <Input
                  value={field.contentType ?? ''}
                  onChange={(e) => update(index, e.target.value)}
                  placeholder={arquivo ? c.contentTypeDoArquivo : 'text/plain'}
                  aria-label={c.contentTypeDaParte(field.key || String(index + 1))}
                  className="h-8 border-0 font-mono text-xs shadow-none focus-visible:ring-1"
                />
              </div>
            )
          })}
        </div>
      )}
    </div>
  )
}
