import { useId, useMemo } from 'react'
import { Braces } from 'lucide-react'
import { CodeEditor } from '@/components/code-editor'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { useIdioma, useTextos } from '@/i18n'
import { prettyJson } from '@/lib/format'
import {
  acompanharOperacao,
  errosDasVariaveis,
  operacaoInferida,
  operacoesGraphQL,
} from '@/lib/graphql-body'
import type { GraphQLBody } from '@/lib/types'
import { cn } from '@/lib/utils'

interface GraphQLEditorProps {
  value: GraphQLBody
  onChange: (value: GraphQLBody) => void
  className?: string
}

/** Os três campos sempre escritos: um ausente manteria, ao salvar, o valor antigo. */
function completo(value: GraphQLBody) {
  return {
    query: value.query ?? '',
    variables: value.variables ?? '',
    operationName: value.operationName ?? '',
  }
}

/**
 * O nome da operação a enviar. Fica fora do `GraphQLEditor` porque divide a
 * linha com o seletor do tipo de corpo: numa linha só dele, tirava altura da
 * consulta. Com várias operações na consulta, pede que se escolha uma.
 */
export function OperacaoGraphQL({ value, onChange }: Omit<GraphQLEditorProps, 'className'>) {
  const ids = useId()
  const t = useTextos()
  const corpo = completo(value)
  const { query, operationName } = corpo

  const operacoes = useMemo(() => operacoesGraphQL(query), [query])
  const inferida = useMemo(() => operacaoInferida(query), [query])
  const nomeadas = operacoes.flatMap((o) => (o.nome ? [o.nome] : []))
  // Com várias operações o servidor não tem como adivinhar qual executar.
  const precisaEscolher = operacoes.length > 1 && operationName === ''

  const escolher = (nome: string) => onChange({ ...corpo, operationName: nome })

  return (
    <>
      <div className="flex items-center gap-2">
        <Label htmlFor={`${ids}-operacao`} className="text-muted-foreground text-xs font-normal">
          {t.requisicao.graphql.operacao}
        </Label>
        <Input
          id={`${ids}-operacao`}
          value={operationName}
          onChange={(e) => escolher(e.target.value)}
          placeholder={inferida || t.comum.estados.opcional}
          className="h-8 w-56 font-mono text-xs"
          aria-describedby={precisaEscolher ? `${ids}-escolha` : undefined}
        />
      </div>
      {precisaEscolher && (
        <div id={`${ids}-escolha`} className="flex flex-wrap items-center gap-1 text-xs">
          <span className="text-status-warn">
            {t.requisicao.graphql.escolherOperacao(operacoes.length)}
          </span>
          {nomeadas.map((nome) => (
            <Button
              key={nome}
              variant="outline"
              size="xs"
              className="font-mono"
              onClick={() => escolher(nome)}
            >
              {nome}
            </Button>
          ))}
        </div>
      )}
    </>
  )
}

/**
 * O corpo GraphQL: a consulta e as variáveis em JSON. O nome da operação é o
 * `OperacaoGraphQL`, na linha do seletor. O Resqui envia os três num JSON
 * `{query, variables, operationName}`, que é o que todo servidor GraphQL sobre
 * HTTP entende.
 *
 * Consulta e variáveis ficam lado a lado quando há largura — é como se lê uma
 * operação, olhando o `$id` de um lado e o valor dele do outro — e empilhadas
 * num painel estreito. A largura que conta é a do painel, e não a da janela,
 * porque o painel da requisição pode ter um quinto da tela.
 *
 * As `{{variáveis}}` do Resqui valem nos dois editores; nas variáveis em JSON
 * elas são trocadas antes de o JSON ser lido, então `{"id": {{id}}}` é válido.
 */
export function GraphQLEditor({ value, onChange, className }: GraphQLEditorProps) {
  const ids = useId()
  const t = useTextos()
  const idioma = useIdioma()
  const { query, variables, operationName } = completo(value)

  // O idioma entra nas dependências porque a mensagem de cada erro é texto da
  // interface: trocar de língua tem de trocá-la sem esperar uma tecla. O
  // analisador não vê o idioma dentro da função, daí o aviso desligado.
  // oxlint-disable-next-line react-hooks/exhaustive-deps
  const erros = useMemo(() => errosDasVariaveis(variables), [variables, idioma])

  const set = (patch: Partial<GraphQLBody>) =>
    onChange({ query, variables, operationName, ...patch })

  return (
    <div className={cn('@container flex min-h-0 flex-1 flex-col gap-3', className)}>
      {/* A altura mínima de cada coluna é a do rótulo (2.125rem com o vão) mais
          a mínima do editor. Com min-h-0, num painel baixo a consulta cobria o
          rótulo das variáveis; sem mínimo nenhum, a coluna cresceria com o
          texto, e uma consulta longa empurraria as variáveis para longe. */}
      <div className="flex min-h-0 flex-1 flex-col gap-3 @2xl:flex-row">
        <div className="flex min-h-[12.125rem] min-w-0 flex-[3] flex-col gap-1.5">
          {/* A altura do botão Formatar, ao lado: os dois editores começam juntos. */}
          <Label
            htmlFor={`${ids}-consulta`}
            className="text-muted-foreground h-7 shrink-0 text-xs font-normal"
          >
            {t.requisicao.graphql.consulta}
          </Label>
          <CodeEditor
            id={`${ids}-consulta`}
            value={query}
            onChange={(novo) =>
              set({ query: novo, operationName: acompanharOperacao(query, novo, operationName) })
            }
            language="graphql"
            suggestVars
            lineNumbers
            placeholder={t.requisicao.graphql.consultaPlaceholder}
            className="min-h-40 flex-1"
          />
        </div>

        <div className="flex min-h-[9.125rem] min-w-0 flex-[2] flex-col gap-1.5">
          <div className="flex shrink-0 items-center justify-between gap-2">
            <Label
              htmlFor={`${ids}-variaveis`}
              className="text-muted-foreground text-xs font-normal"
            >
              {t.requisicao.graphql.variaveisJson}
            </Label>
            <Button
              variant="ghost"
              size="xs"
              onClick={() => set({ variables: prettyJson(variables) })}
              disabled={variables.trim() === '' || erros.length > 0}
            >
              <Braces /> {t.requisicao.corpo.formatar}
            </Button>
          </div>
          <CodeEditor
            id={`${ids}-variaveis`}
            value={variables}
            onChange={(novo) => set({ variables: novo })}
            language="json"
            suggestVars
            errors={erros}
            placeholder={t.requisicao.graphql.variaveisPlaceholder}
            className="min-h-28 flex-1"
          />
        </div>
      </div>
    </div>
  )
}
