import { useMemo, useState } from 'react'
import { Code2, FileText, Save, Send, Sparkles } from 'lucide-react'
import { CodeEditor } from '@/components/code-editor'
import { KeyValueEditor } from '@/components/key-value-editor'
import { ReferenciaDoManipulador } from '@/components/mock-handler-reference'
import { TrustBanner } from '@/components/trust-banner'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import {
  Select,
  SelectContent,
  SelectGroup,
  SelectItem,
  SelectLabel,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { Switch } from '@/components/ui/switch'
import { armazemDoChat } from '@/hooks/use-chat-de-ia'
import { useWorkspace } from '@/hooks/use-workspace'
import { useTextos, type Textos } from '@/i18n'
import { STATUS_HTTP, statusText, statusTone, statusToneClass } from '@/lib/format'
import { alvoDaGeracaoDoMock } from '@/lib/geracao'
import {
  MANIPULADOR_INICIAL,
  MAX_ATRASO_MS,
  MAX_BYTES_DO_CODIGO,
  atrasoDoCampo,
  bytesDoTexto,
  outroMockNaFrente,
  tipoPeloCodigo,
} from '@/lib/mock-codigo'
import { mesmaAbaDoTeste } from '@/lib/sessao-do-teste'
import { mockAlterado, type MockTab } from '@/lib/tabs'
import { HTTP_METHODS, MOCK_HEADER, mockComCodigo, type Mock } from '@/lib/types'
import { cn } from '@/lib/utils'

/**
 * Os verbos do seletor. Um verbo fora da lista — gravado por outra versão, ou
 * pela geração com IA — entra no fim: sem ele o seletor ficaria em branco,
 * escondendo a rota que o mock atende.
 */
function metodosDoSeletor(atual: string): readonly string[] {
  return !atual || (HTTP_METHODS as readonly string[]).includes(atual) ? HTTP_METHODS : [...HTTP_METHODS, atual]
}

/**
 * Primeiro painel da aba de mock: definição da rota, interruptor e tipo
 * (resposta fixa ou manipulador JS isolado). Trocar de tipo preserva o rascunho
 * do outro, enviando apenas o selecionado ao salvar na coleção do próprio mock.
 */
export function MockPanel({ tab }: { tab: MockTab }) {
  const ws = useWorkspace()
  const t = useTextos()
  const m = t.fluxos.mock
  const { draft, saved } = tab
  const alterado = useMemo(() => mockAlterado(tab), [tab])
  // A aba que está salvando: o painel é um só para as abas de mock, e o
  // Salvar de uma não desliga o da outra. Num mock novo o Salvar troca o id
  // da aba antes de o "Salvar e abrir requisição" terminar (o servidor de mock ainda
  // sobe), e os botões continuam desligados até o fim: a aba é seguida pela
  // regra do Testar (`mesmaAbaDoTeste`: o mesmo id, ou o mesmo teste) e pelas
  // trocas de id do workspace. Só a regra do Testar não basta: se o teste
  // muda durante o pedido (chega o resultado de um Testar, ou mexer no código
  // apaga a marca do erro) e depois o id troca, nenhum dos dois é o do clique.
  const [salvandoA, setSalvandoA] = useState<Pick<MockTab, 'id' | 'teste'> | null>(null)
  const salvando =
    salvandoA !== null && (mesmaAbaDoTeste(salvandoA, tab) || ws.idEmVigor(salvandoA.id) === tab.id)

  const update = (patch: Parameters<typeof ws.updateMockDraft>[1]) => ws.updateMockDraft(tab.id, patch)
  const comCodigo = mockComCodigo(draft)
  const codigoGrande = comCodigo && bytesDoTexto(draft.code ?? '') > MAX_BYTES_DO_CODIGO
  const colecao = ws.collections.find((c) => c.id === draft.collectionId)
  const nomeLimpo = draft.name.trim()
  const nomeVazio = nomeLimpo === ''
  const nomeRepetido =
    !nomeVazio &&
    draft.collectionId === ws.activeCollectionId &&
    (ws.mocks ?? []).some((outro) => outro.id !== draft.id && outro.name.trim() === nomeLimpo)
  const geracao = alvoDaGeracaoDoMock(draft, saved)
  // Um mock de SSE ou de WebSocket atrás de outro na mesma rota não é achado
  // pelo navegador, que não manda X-Resqui-Mock. A lista conhecida é a da
  // coleção ativa: num mock de outra coleção não há como saber, e não se avisa.
  const avisoDeRota =
    comCodigo &&
    tipoPeloCodigo(draft.code ?? '') !== 'http' &&
    draft.collectionId === ws.activeCollectionId &&
    outroMockNaFrente(ws.mocks ?? [], draft)

  const mudarTipo = (kind: '' | 'code') =>
    // O mock nasce com um código que já responde: o "Testar" tem o que
    // rodar, e a forma da resposta fica à vista de quem nunca escreveu um.
    update((atual) => (kind === 'code' && !atual.code?.trim() ? { kind, code: MANIPULADOR_INICIAL } : { kind }))

  /**
   * O Salvar e o "Salvar e abrir requisição". As recusas (caminho vazio, código acima
   * do teto) são do workspace, que as diz num aviso — valem também para o
   * Ctrl/Cmd+S, que não passa por aqui.
   */
  const salvar = async (eTestar: boolean) => {
    const origem = { id: tab.id, teste: tab.teste }
    setSalvandoA(origem)
    try {
      await (eTestar ? ws.saveAndTestMock(tab.id) : ws.saveTab(tab.id))
    } finally {
      setSalvandoA((atual) => (atual === origem ? null : atual))
    }
  }

  /**
   * A geração é o chat da aba IA, no segundo painel: o botão o traz à frente
   * com o foco no campo. O chat é da aba (do id dela) e acompanha o que
   * gravar: recarrega o mock reescrito, ou dá lugar ao mock criado na rota.
   */
  const gerarComIA = () => {
    ws.setMockTab(tab.id, { painel: 'ia' })
    armazemDoChat.pedirFoco(tab.id)
  }

  return (
    // A raiz rola quando a parte de baixo não cabe na altura mínima dela: num
    // painel baixo (arranjo "abaixo", divisória no mínimo, janela estreita) o
    // topo, com a rota e os botões quebrados em linhas, ocuparia o painel
    // inteiro e esconderia o tipo, o status e o código sem barra de rolagem.
    <div className="flex h-full min-h-0 flex-col overflow-y-auto">
      <div className="flex shrink-0 flex-col gap-2 border-b p-3">
        <div className="flex items-center gap-2">
          <Input
            id="mock-nome"
            value={draft.name}
            onChange={(e) => update({ name: e.target.value })}
            placeholder={m.placeholderNome}
            aria-label={t.comum.campos.nome}
            aria-invalid={nomeVazio || nomeRepetido || undefined}
            aria-describedby={nomeRepetido ? 'mock-nome-erro' : undefined}
            // Da largura do nome, para o "não salvo" ficar encostado nele.
            className="h-7 w-auto max-w-md min-w-12 [field-sizing:content] border-0 text-ellipsis bg-transparent px-1 text-sm font-medium shadow-none focus-visible:ring-1"
          />
          {alterado && (
            <Badge variant="secondary" className="shrink-0 text-[10px]">
              {m.naoSalvo}
            </Badge>
          )}
        </div>
        {nomeRepetido && (
          <p id="mock-nome-erro" role="alert" className="text-destructive text-xs">
            {m.nomeRepetido}
          </p>
        )}

        {/* Quebra em vez de esconder: num painel estreito o interruptor e os
            botões descem para a linha de baixo, e o caminho fica inteiro. */}
        <div className="flex flex-wrap items-center gap-2">
          <Select value={draft.method} onValueChange={(method) => update({ method })}>
            <SelectTrigger
              aria-label={t.comum.campos.metodo}
              className="method-color w-[7.5rem] shrink-0 font-mono text-xs font-bold"
              data-method={draft.method}
            >
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              {metodosDoSeletor(draft.method).map((metodo) => (
                <SelectItem key={metodo} value={metodo}>
                  <span className="method-color font-mono text-xs font-bold" data-method={metodo}>
                    {metodo}
                  </span>
                </SelectItem>
              ))}
            </SelectContent>
          </Select>

          <Input
            id="mock-caminho"
            value={draft.path}
            onChange={(e) => update({ path: e.target.value })}
            placeholder={m.placeholderCaminho}
            aria-label={m.caminho}
            aria-describedby="mock-caminho-ajuda"
            aria-invalid={draft.path.trim() === '' || undefined}
            spellCheck={false}
            className="min-w-40 flex-1 font-mono text-xs"
          />

          <div className="flex shrink-0 items-center gap-2 px-1">
            <Label htmlFor="mock-ligado" className="text-sm">
              {draft.enabled ? m.servir : m.desligado}
            </Label>
            <Switch id="mock-ligado" checked={draft.enabled} onCheckedChange={(enabled) => update({ enabled })} />
          </div>

          <div className="flex shrink-0 items-center gap-2">
            <Button onClick={() => void salvar(false)} disabled={!alterado || salvando} title={m.salvarDica}>
              <Save /> {salvando ? t.comum.mensagens.salvando : t.comum.acoes.salvar}
            </Button>
            <Button
              variant="outline"
              onClick={() => void salvar(true)}
              disabled={salvando}
              title={m.dicaSalvarETestar}
            >
              <Send /> {m.salvarETestar}
            </Button>
          </div>
        </div>
        <p id="mock-caminho-ajuda" className="text-muted-foreground text-xs">
          {m.ajudaCaminho(<code>{'{{id}}'}</code>)}
        </p>
      </div>

      {/* Container de tamanho (`cqh`): define a altura mínima do editor de código
          sem deixar textos de apoio empurrarem o editor para fora no arranjo "abaixo". */}
      <div className="flex min-h-32 flex-1 flex-col gap-3 overflow-y-auto p-3 [container-type:size]">
        {/* Uma linha só: o tipo à esquerda e, no mock com código, a IA à
            direita; num painel estreito o botão desce. */}
        <div className="flex flex-wrap items-center justify-between gap-2">
          {/* A legenda e o rótulo do código saem da vista — o seletor
              [Resposta fixa | Código] já diz o que é —, mas continuam para o
              leitor de tela. No mock com código, a dica sob o editor é a
              descrição do grupo; a resposta fixa dispensa dica. */}
          <fieldset className="min-w-0" aria-describedby={comCodigo ? 'mock-tipo-dica' : undefined}>
            <legend className="sr-only">{m.tipo}</legend>
            <div className="inline-flex rounded-md border p-0.5">
              {(
                [
                  ['', m.tipos.fixa, FileText],
                  ['code', m.tipos.codigo, Code2],
                ] as const
              ).map(([kind, rotulo, Icone]) => (
                <label
                  key={kind || 'fixa'}
                  className={cn(
                    // relative: o rádio sr-only é absoluto e, sem um ancestral posicionado,
                    // fica fora do painel que rola, e focá-lo pelo teclado rola a página inteira.
                    'relative flex cursor-pointer items-center gap-1.5 rounded px-3 py-1 text-xs',
                    'has-[:focus-visible]:ring-ring/50 has-[:focus-visible]:ring-2',
                    (draft.kind ?? '') === kind
                      ? 'bg-accent text-accent-foreground font-medium'
                      : 'text-muted-foreground hover:text-foreground',
                  )}
                >
                  <input
                    type="radio"
                    name="mock-tipo"
                    value={kind}
                    checked={(draft.kind ?? '') === kind}
                    onChange={() => mudarTipo(kind)}
                    className="sr-only"
                  />
                  <Icone className="size-3.5" aria-hidden />
                  {rotulo}
                </label>
              ))}
            </div>
          </fieldset>
          {comCodigo && (
            <Button
              variant="outline"
              size="xs"
              onClick={gerarComIA}
              title={m.dicaGerarComIA}
            >
              <Sparkles />
              {geracao.refinar ? m.refinarComIA : m.gerarComIA}
            </Button>
          )}
        </div>

        {comCodigo && colecao?.origin === 'mcp' && (
          <TrustBanner nome={colecao.name} aviso={m.naoConfiavel} onTrust={() => ws.trustCollection(colecao.id)} />
        )}

        {comCodigo ? (
          // Mínimo entre 11rem (cabe em 1280×800 "abaixo") e metade do container
          // (evita que dicas quebrem e engulam o editor num painel estreito).
          <div className="flex flex-1 flex-col gap-2">
            <Label htmlFor="mock-codigo" className="sr-only">
              {m.codigo}
            </Label>
            <CodeEditor
              id="mock-codigo"
              value={draft.code ?? ''}
              // Mexer no código apaga a marca do último teste (mockEditado).
              onChange={(code) => update({ code })}
              language="javascript"
              lineNumbers
              wrap={false}
              errors={tab.teste.marca ? [tab.teste.marca] : undefined}
              className="min-h-[max(11rem,50cqh)] flex-1"
            />
            {codigoGrande && <p className="text-destructive text-xs">{m.codigoGrande}</p>}
            {/* O que pede ação vem antes do que só explica. */}
            {avisoDeRota && (
              <p className="text-status-warn text-xs">
                {m.avisoDeRota(<code className="font-mono">{MOCK_HEADER}</code>)}
              </p>
            )}
            {geracao.refinar && draft.code !== saved?.code && (
              <p className="text-muted-foreground text-xs">{m.versaoSalva}</p>
            )}
            <div className="text-muted-foreground flex flex-col gap-1 text-xs">
              <p id="mock-tipo-dica">{m.tipoCodigoDica}</p>
              <p>{m.reiniciaEstado}</p>
            </div>
            <ReferenciaDoManipulador />
          </div>
        ) : (
          <RespostaFixa draft={draft} update={update} t={t} />
        )}
      </div>
    </div>
  )
}

/** Os campos do mock de resposta fixa, fora o corpo, que é do segundo painel. */
function RespostaFixa({
  draft,
  update,
  t,
}: {
  draft: Mock
  update: (patch: Partial<Mock>) => void
  t: Textos
}) {
  const m = t.fluxos.mock
  return (
    <>
      <div className="flex flex-wrap items-end gap-3">
        <div className="grid gap-2">
          <Label htmlFor="mock-status">{t.comum.campos.status}</Label>
          <Select value={String(draft.status)} onValueChange={(v) => update({ status: Number(v) })}>
            <SelectTrigger id="mock-status" className="w-60 max-w-full">
              {/* O valor escrito, e não o do Radix: desenhado no servidor, o
                  SelectValue só conhece o item escolhido depois de aberto. */}
              <SelectValue>
                <StatusDoValor code={draft.status} />
              </SelectValue>
            </SelectTrigger>
            <SelectContent>
              {/* Um código fora do catálogo já gravado continua escolhível:
                  abrir o mock não pode trocar o status dele em silêncio. */}
              {statusText(draft.status) === '' && (
                <SelectGroup>
                  <SelectLabel>{m.statusAtual}</SelectLabel>
                  <StatusItem code={draft.status} texto="" />
                </SelectGroup>
              )}
              {STATUS_HTTP.map((grupo) => (
                <SelectGroup key={grupo.codigos[0]?.[0]}>
                  <SelectLabel>{classeDeStatus(t, grupo.codigos[0]?.[0] ?? 0)}</SelectLabel>
                  {grupo.codigos.map(([code, texto]) => (
                    <StatusItem key={code} code={code} texto={texto} />
                  ))}
                </SelectGroup>
              ))}
            </SelectContent>
          </Select>
        </div>
        <div className="grid gap-2">
          <Label htmlFor="mock-ct">Content-Type</Label>
          <Input
            id="mock-ct"
            value={draft.contentType ?? ''}
            onChange={(e) => update({ contentType: e.target.value })}
            placeholder="application/json"
            className="w-56 max-w-full font-mono text-xs"
          />
        </div>
        <div className="grid gap-2">
          <Label htmlFor="mock-atraso">{m.atraso}</Label>
          <Input
            id="mock-atraso"
            type="number"
            min={0}
            max={MAX_ATRASO_MS}
            step={1}
            value={draft.delayMs ?? 0}
            onChange={(e) => update({ delayMs: atrasoDoCampo(e.target.value) })}
            className="w-24"
          />
        </div>
      </div>

      <div className="grid gap-2">
        <Label>{m.headersDaResposta}</Label>
        <KeyValueEditor
          items={draft.headers}
          onChange={(headers) => update({ headers })}
          keyPlaceholder="Header"
          emptyHint={m.semHeaders}
          // O mock devolve o que está escrito: nada aqui é substituído.
          suggestVars={false}
        />
      </div>
    </>
  )
}

/**
 * O nome do grupo de um código na lista de status ("2xx — sucesso"), pela
 * classe dele. Vem do dicionário, e não do catálogo de lib/format.ts, para
 * acompanhar o idioma em vigor.
 */
function classeDeStatus(t: Textos, code: number): string {
  const classe = `${Math.floor(code / 100)}xx`
  const classes = t.fluxos.mock.classesDeStatus
  return classe in classes ? classes[classe as keyof typeof classes] : classe
}

/** O código colorido pela classe, e o texto padrão dele. */
function StatusDoValor({ code }: { code: number }) {
  const texto = statusText(code)
  return (
    // O gap do SelectItem não alcança daqui: o Radix embrulha os filhos num
    // ItemText só, então o espaçamento é deste flex.
    <span className="flex items-center gap-2">
      <span className={cn('font-mono font-semibold', statusToneClass[statusTone(code)])}>{code}</span>
      {texto && <span className="text-muted-foreground">{texto}</span>}
    </span>
  )
}

/** Uma opção de status. */
function StatusItem({ code, texto }: { code: number; texto: string }) {
  return (
    <SelectItem value={String(code)}>
      <span className="flex items-center gap-2">
        <span className={cn('font-mono font-semibold', statusToneClass[statusTone(code)])}>{code}</span>
        {texto && <span className="text-muted-foreground">{texto}</span>}
      </span>
    </SelectItem>
  )
}
