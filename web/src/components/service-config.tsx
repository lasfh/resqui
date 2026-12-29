import { useEffect, useId, useState, type ReactNode } from 'react'
import { Loader2, Plus, Search, Trash2 } from 'lucide-react'
import { ReferenciaDoServico } from '@/components/service-reference'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { Switch } from '@/components/ui/switch'
import { Textarea } from '@/components/ui/textarea'
import { useWorkspace } from '@/hooks/use-workspace'
import { usePredefinicoes } from '@/hooks/workspace/use-predefinicoes'
import { formatarLista, useTextos, type Textos } from '@/i18n'
import { ApiError } from '@/lib/api'
import { apiServicos, semMotorNaLista } from '@/lib/api-servicos'
import { normalizarCaminho } from '@/lib/mock-codigo'
import {
  PADROES_DO_SERVICO,
  argsDoTexto,
  arquivosEmOrdem,
  construcaoTemInternet,
  mudancaDePrefixo,
  porqueDaRedeDaConstrucao,
  prefixoEhRaiz,
  problemaDaVariavel,
  problemasDoServico,
  textoDosArgs,
  voltarParaPredefinicao,
  type ProblemaDoServico,
} from '@/lib/servicos'
import {
  SERVICE_BUILD_NETWORKS,
  SERVICE_CORS,
  SERVICE_MODES,
  MAX_SERVICE_ENV,
  semMotorParaImagem,
  type MockService,
  type ServiceBuildNetwork,
  type ServiceEnv,
  type ServiceImageInfo,
  type ServicePreset,
} from '@/lib/servicos-types'
import type { ServiceTab } from '@/lib/tabs'
import { cn } from '@/lib/utils'

/**
 * Painel Configuração da aba de serviço: ambiente, imagem, comando, porta,
 * prefixo, CORS, variáveis (com segredo), rede da construção e opções
 * avançadas. Tudo altera o rascunho até salvar; erros de validação aparecem
 * junto ao campo (`problemasDoServico`).
 */
export function ServiceConfig({ tab }: { tab: ServiceTab }) {
  const ws = useWorkspace()
  const t = useTextos()
  const c = t.servicos.config
  const d = tab.draft
  const update = (patch: Partial<MockService>) => ws.updateServiceDraft(tab.id, patch)
  const problemas = new Set(problemasDoServico(d))
  const { predefinicoes } = usePredefinicoes()
  const preset = predefinicoes?.find((p) => p.id === d.preset) ?? null
  const id = useId()
  const [stripManual, setStripManual] = useState<{ aba: string; salvo: MockService | null }>({ aba: '', salvo: null })
  const escolhaManualDoPrefixo = stripManual.aba === tab.id && stripManual.salvo === tab.saved

  const problema = (campo: ProblemaDoServico) =>
    problemas.has(campo) ? <p className="text-destructive text-[11px]">{c.problemas[campo]}</p> : null

  // O Avançado abre sozinho quando há nele o que ver: um problema ou, na
  // predefinição, um campo mudado. Daí em diante quem abre e fecha é a pessoa:
  // apagar o comando não pode fechar o bloco com o cursor dentro. O painel não
  // tem `key` pela aba (App.tsx), então o estado guarda de qual aba ele é.
  const pedeAvancado =
    (['usuario', 'pasta', 'memoria', 'cpus', 'prazo'] as const).some((campo) => problemas.has(campo)) ||
    (d.mode === 'preset' &&
      (!!d.command?.length || !!d.install?.length || !!d.overrideEntrypoint || (d.buildNetwork || 'auto') !== 'auto'))
  const [avancado, setAvancado] = useState({ aba: tab.id, pede: pedeAvancado, aberto: pedeAvancado })
  if (avancado.aba !== tab.id) setAvancado({ aba: tab.id, pede: pedeAvancado, aberto: pedeAvancado })
  else if (avancado.pede !== pedeAvancado) {
    setAvancado({ ...avancado, pede: pedeAvancado, aberto: avancado.aberto || pedeAvancado })
  }

  const comando = (
    <>
      <CampoDeArgs
        id={`${id}-comando`}
        rotulo={c.comando}
        dica={c.comandoDica}
        args={d.command}
        placeholder={d.mode === 'preset' ? textoDosArgs(preset?.command) : undefined}
        onChange={(command) => update({ command, overrideEntrypoint: command ? d.overrideEntrypoint : undefined })}
      />
      {/* Sem comando não há primeiro argumento para pôr no lugar da entrada. */}
      {!!d.command?.length && (
        <Interruptor
          id={`${id}-entrada`}
          rotulo={c.trocarEntrada}
          marcado={!!d.overrideEntrypoint}
          onChange={(v) => update({ overrideEntrypoint: v || undefined })}
        />
      )}
    </>
  )
  const redeDaConstrucao = (
    <RedeDaConstrucao id={`${id}-rede-construcao`} t={t} servico={d} preset={preset} onChange={(buildNetwork) => update({ buildNetwork })} />
  )

  return (
    <div className="flex flex-col gap-4 text-sm">
      <fieldset className="flex flex-col gap-1.5">
        <legend className="mb-1 text-xs font-medium">{c.modo}</legend>
        <div className="inline-flex w-fit rounded-md border p-0.5">
          {SERVICE_MODES.map((modo) => (
            <label
              key={modo}
              className={cn(
                // relative: o rádio sr-only é absoluto e, sem um ancestral posicionado,
                // fica fora do painel que rola e faz a página inteira rolar.
                'relative flex cursor-pointer items-center rounded px-3 py-1 text-xs',
                'has-[:focus-visible]:ring-ring/50 has-[:focus-visible]:ring-2',
                d.mode === modo ? 'bg-accent text-accent-foreground font-medium' : 'text-muted-foreground hover:text-foreground',
              )}
            >
              <input
                type="radio"
                name={`${id}-modo`}
                value={modo}
                checked={d.mode === modo}
                onChange={() =>
                  update(modo === 'preset' ? voltarParaPredefinicao(d, tab.saved, predefinicoes) : { mode: modo, preset: undefined })
                }
                className="sr-only"
              />
              {c.modos[modo]}
            </label>
          ))}
        </div>
        {/* Sem manifesto (PHP) nada é instalado sozinho: a dica diz isso, e o que fazer. */}
        <p className="text-muted-foreground text-[11px]">
          {d.mode === 'preset' && preset && !preset.manifests?.length ? c.instalacaoDica('') : c.modosDica[d.mode]}
        </p>
      </fieldset>

      {d.mode === 'preset' && (
        <Campo id={`${id}-predefinicao`} rotulo={c.predefinicao}>
          <Select
            value={d.preset ?? ''}
            onValueChange={(valor) => {
              const escolhida = predefinicoes?.find((p) => p.id === valor)
              update(escolhida ? { preset: escolhida.id, image: escolhida.image } : {})
            }}
          >
            <SelectTrigger id={`${id}-predefinicao`} className="h-8 w-56 max-w-full text-xs">
              <SelectValue>{preset?.name ?? d.preset}</SelectValue>
            </SelectTrigger>
            <SelectContent>
              {(predefinicoes ?? []).map((p) => (
                <SelectItem key={p.id} value={p.id}>
                  {p.name}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </Campo>
      )}

      {d.mode !== 'dockerfile' ? (
        <CampoDaImagem tab={tab} t={t} problema={problema('imagem')} />
      ) : (
        <Campo id={`${id}-dockerfile`} rotulo={c.dockerfile} problema={problema('dockerfile')}>
          <Select value={d.dockerfile || PADROES_DO_SERVICO.dockerfile} onValueChange={(dockerfile) => update({ dockerfile })}>
            <SelectTrigger id={`${id}-dockerfile`} className="h-8 w-56 max-w-full font-mono text-xs">
              <SelectValue>{d.dockerfile || PADROES_DO_SERVICO.dockerfile}</SelectValue>
            </SelectTrigger>
            <SelectContent>
              {arquivosEmOrdem(d.files ?? []).map((f) => (
                <SelectItem key={f.path} value={f.path} className="font-mono text-xs">
                  {f.path}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </Campo>
      )}

      {d.mode !== 'preset' && comando}

      <div className="flex flex-wrap gap-3">
        <Campo id={`${id}-porta`} rotulo={c.porta} dica={c.portaDica} problema={problema('porta')}>
          <Input
            id={`${id}-porta`}
            type="number"
            min={1}
            max={65535}
            value={Number.isFinite(d.port) ? d.port : ''}
            onChange={(e) => update({ port: e.target.value === '' ? 0 : Number(e.target.value) })}
            aria-invalid={problemas.has('porta') || undefined}
            className="h-8 w-28 font-mono text-xs"
          />
        </Campo>
        <Campo id={`${id}-prefixo`} rotulo={c.prefixo} dica={c.prefixoDica} problema={problema('prefixo')}>
          <Input
            id={`${id}-prefixo`}
            value={d.pathPrefix}
            onChange={(e) => update(mudancaDePrefixo(d, e.target.value, tab.saved, escolhaManualDoPrefixo))}
            aria-invalid={problemas.has('prefixo') || undefined}
            spellCheck={false}
            className="h-8 w-48 font-mono text-xs"
          />
        </Campo>
      </div>
      {(!prefixoEhRaiz(d.pathPrefix) || !!d.stripPrefix) && (
        <Interruptor
          id={`${id}-tirar`}
          rotulo={c.tirarPrefixo}
          dica={!prefixoEhRaiz(d.pathPrefix) ? c.tirarPrefixoDica(normalizarCaminho(d.pathPrefix), !!d.stripPrefix) : undefined}
          marcado={!!d.stripPrefix}
          onChange={(v) => {
            setStripManual({ aba: tab.id, salvo: tab.saved })
            update({ stripPrefix: v || undefined })
          }}
        />
      )}

      <fieldset className="flex flex-col gap-1.5">
        <legend className="mb-1 text-xs font-medium">{c.cors}</legend>
        <div className="inline-flex w-fit rounded-md border p-0.5">
          {SERVICE_CORS.map((cors) => (
            <label
              key={cors}
              className={cn(
                // relative: o rádio sr-only é absoluto e, sem um ancestral posicionado,
                // fica fora do painel que rola e faz a página inteira rolar.
                'relative flex cursor-pointer items-center rounded px-3 py-1 text-xs',
                'has-[:focus-visible]:ring-ring/50 has-[:focus-visible]:ring-2',
                d.cors === cors ? 'bg-accent text-accent-foreground font-medium' : 'text-muted-foreground hover:text-foreground',
              )}
            >
              <input
                type="radio"
                name={`${id}-cors`}
                value={cors}
                checked={d.cors === cors}
                onChange={() => update({ cors })}
                className="sr-only"
              />
              {c.corsModos[cors]}
            </label>
          ))}
        </div>
        {d.cors === 'resqui' && (
          <p className="text-muted-foreground text-[11px]">
            {c.corsDica(<code className="font-mono text-[11px]">credentials: &apos;include&apos;</code>)}
          </p>
        )}
      </fieldset>

      <Variaveis tab={tab} t={t} />

      {/* Imagem pronta nunca passa por construção (precisaConstruir). */}
      {d.mode === 'dockerfile' && redeDaConstrucao}

      <details
        className="rounded-md border px-2.5 py-1.5"
        open={avancado.aberto}
        onToggle={(e) => {
          const aberto = e.currentTarget.open
          setAvancado((a) => (a.aberto === aberto ? a : { ...a, aberto }))
        }}
      >
        <summary className="cursor-pointer text-xs font-medium">{c.avancado}</summary>
        <div className="mt-2 flex flex-col gap-3">
          {d.mode === 'preset' && (
            <>
              {comando}
              {/* Sem manifesto (PHP) o campo não faz nada; o que já foi escrito não se esconde. */}
              {(!!preset?.manifests?.length || !!d.install?.length) && (
                <CampoDeArgs
                  id={`${id}-instalacao`}
                  rotulo={c.instalacao}
                  dica={preset ? c.instalacaoDica(formatarLista(preset.manifests ?? [], 'ou')) : ''}
                  args={d.install}
                  placeholder={textoDosArgs(preset?.install)}
                  onChange={(install) => update({ install })}
                />
              )}
              {redeDaConstrucao}
            </>
          )}
          <Campo id={`${id}-pasta`} rotulo={c.pasta} dica={c.pastaDica} problema={problema('pasta')}>
            <Input
              id={`${id}-pasta`}
              value={d.workdir}
              onChange={(e) => update({ workdir: e.target.value })}
              spellCheck={false}
              className="h-8 w-56 font-mono text-xs"
            />
          </Campo>
          <Campo id={`${id}-usuario`} rotulo={c.usuario} dica={c.usuarioDica} problema={problema('usuario')}>
            <Input
              id={`${id}-usuario`}
              value={d.user ?? ''}
              onChange={(e) => update({ user: e.target.value || undefined })}
              placeholder="1000:1000"
              spellCheck={false}
              className="h-8 w-40 font-mono text-xs"
            />
          </Campo>
          <div className="flex flex-wrap gap-3">
            <Numero id={`${id}-memoria`} rotulo={c.memoria} valor={d.memoryMiB} min={128} max={4096} passo={128} problema={problema('memoria')} onChange={(memoryMiB) => update({ memoryMiB })} />
            <Numero id={`${id}-cpus`} rotulo={c.cpus} valor={d.cpus} min={0.25} max={4} passo={0.25} problema={problema('cpus')} onChange={(cpus) => update({ cpus })} />
            <Numero id={`${id}-prazo`} rotulo={c.prazo} valor={d.readyTimeoutSec} min={1} max={300} passo={1} problema={problema('prazo')} onChange={(readyTimeoutSec) => update({ readyTimeoutSec })} />
          </div>
        </div>
      </details>

      <ReferenciaDoServico nome={d.name} />
    </div>
  )
}

/**
 * A internet na construção, em três: Automática (o padrão — tem internet
 * quando há o que instalar), Sempre e Nunca. Só a Automática tem frase
 * embaixo: o que ela decide AGORA, com o porquê; é a mesma conta do servidor
 * (`construcaoTemInternet`, espelho de BuildNeedsInternet). A regra dela
 * inteira está na referência.
 */
function RedeDaConstrucao({
  id,
  t,
  servico,
  preset,
  onChange,
}: {
  id: string
  t: Textos
  servico: MockService
  preset: ServicePreset | null
  onChange: (rede: ServiceBuildNetwork) => void
}) {
  const c = t.servicos.config
  const atual = servico.buildNetwork || 'auto'
  const efetiva = construcaoTemInternet(servico, preset)
  return (
    <fieldset className="flex flex-col gap-1.5">
      <legend className="mb-1 text-xs font-medium">{c.redeConstrucao}</legend>
      <div className="inline-flex w-fit rounded-md border p-0.5">
        {SERVICE_BUILD_NETWORKS.map((rede) => (
          <label
            key={rede}
            className={cn(
              // relative: o rádio sr-only é absoluto e, sem um ancestral posicionado,
              // fica fora do painel que rola e faz a página inteira rolar.
              'relative flex cursor-pointer items-center rounded px-3 py-1 text-xs',
              'has-[:focus-visible]:ring-ring/50 has-[:focus-visible]:ring-2',
              atual === rede ? 'bg-accent text-accent-foreground font-medium' : 'text-muted-foreground hover:text-foreground',
            )}
          >
            <input
              type="radio"
              name={id}
              value={rede}
              checked={atual === rede}
              onChange={() => onChange(rede)}
              className="sr-only"
            />
            {c.redeConstrucaoModos[rede]}
          </label>
        ))}
      </div>
      {atual === 'auto' && (
        <p className="text-muted-foreground text-[11px]">
          {c.redeConstrucaoAgora(efetiva.internet, porqueDaRedeDaConstrucao(t, efetiva))}
        </p>
      )}
    </fieldset>
  )
}

/** Um campo com rótulo em cima, a dica e o problema embaixo. */
function Campo({
  id,
  rotulo,
  dica,
  problema,
  children,
}: {
  id: string
  rotulo: string
  dica?: ReactNode
  problema?: ReactNode
  children: ReactNode
}) {
  return (
    <div className="flex min-w-0 flex-col gap-1">
      <Label htmlFor={id} className="text-xs">
        {rotulo}
      </Label>
      {children}
      {dica && <p className="text-muted-foreground text-[11px]">{dica}</p>}
      {problema}
    </div>
  )
}

/** Um número; o campo vazio vale zero, que o problema do campo aponta. */
function Numero({
  id,
  rotulo,
  valor,
  min,
  max,
  passo,
  problema,
  onChange,
}: {
  id: string
  rotulo: string
  valor: number
  min: number
  max: number
  passo: number
  problema: ReactNode
  onChange: (n: number) => void
}) {
  return (
    <Campo id={id} rotulo={rotulo} problema={problema}>
      <Input
        id={id}
        type="number"
        min={min}
        max={max}
        step={passo}
        value={Number.isFinite(valor) ? valor : ''}
        onChange={(e) => onChange(e.target.value === '' ? 0 : Number(e.target.value))}
        aria-invalid={problema ? true : undefined}
        className="h-8 w-28 font-mono text-xs"
      />
    </Campo>
  )
}

/** Um interruptor com o rótulo ao lado e a dica embaixo. */
function Interruptor({
  id,
  rotulo,
  dica,
  marcado,
  onChange,
}: {
  id: string
  rotulo: string
  dica?: ReactNode
  marcado: boolean
  onChange: (v: boolean) => void
}) {
  return (
    <div className={cn('flex gap-2', dica ? 'items-start' : 'items-center')}>
      <Switch id={id} checked={marcado} onCheckedChange={onChange} className={dica ? 'mt-0.5' : undefined} />
      <div className="grid gap-0.5">
        <Label htmlFor={id} className="text-xs font-normal">
          {rotulo}
        </Label>
        {dica && <p className="text-muted-foreground text-[11px]">{dica}</p>}
      </div>
    </div>
  )
}

/**
 * Uma lista de argumentos como texto, um por linha. O texto fica com a
 * pessoa enquanto ela digita — a lista sem linhas em branco é o que vai para
 * o rascunho —, para uma linha nova no meio não sumir antes de ser escrita.
 */
function CampoDeArgs({
  id,
  rotulo,
  dica,
  args,
  placeholder,
  onChange,
}: {
  id: string
  rotulo: string
  dica: string
  args: string[] | undefined
  placeholder?: string
  onChange: (args: string[] | undefined) => void
}) {
  const [texto, setTexto] = useState(() => textoDosArgs(args))
  // Uma mudança que não veio daqui (outra predefinição, a versão salva)
  // troca o texto. Ajustado durante o desenho, e não num efeito, para não
  // haver um quadro com o texto velho.
  // Os dois lados passam pela mesma ida e volta: um argumento vazio (ou com
  // quebra de linha) vindo do servidor não vira diferença eterna.
  const normal = (x: string) => textoDosArgs(argsDoTexto(x))
  if (normal(texto) !== normal(textoDosArgs(args))) setTexto(textoDosArgs(args))
  return (
    <Campo id={id} rotulo={rotulo} dica={dica}>
      <Textarea
        id={id}
        value={texto}
        placeholder={placeholder}
        onChange={(e) => {
          setTexto(e.target.value)
          onChange(argsDoTexto(e.target.value))
        }}
        // Vazio, a altura é a da sugestão (o comando da predefinição, um
        // argumento por linha): com duas linhas fixas, o terceiro argumento
        // ficava cortado. Um argumento comprido (o roteiro de um `sh -c`)
        // quebra em mais de uma linha, e conta por quantas ocupa.
        rows={Math.min(
          6,
          Math.max(
            2,
            (texto || placeholder || '').split('\n').reduce((n, linha) => n + Math.max(1, Math.ceil(linha.length / 70)), 0),
          ),
        )}
        spellCheck={false}
        className="font-mono text-xs"
      />
    </Campo>
  )
}

/**
 * A imagem, com o "Verificar" (`GET /api/services/image`) e as imagens do computador para escolher.
 * A de outra arquitetura roda emulada, com o aviso, construída ou não: quem decide se ela serve é o
 * Docker, como num `docker run`.
 */
function CampoDaImagem({ tab, t, problema }: { tab: ServiceTab; t: Textos; problema: ReactNode }) {
  const ws = useWorkspace()
  const c = t.servicos.config
  const d = tab.draft
  const id = useId()
  const [info, setInfo] = useState<{ ref: string; info: ServiceImageInfo } | null>(null)
  const [verificando, setVerificando] = useState(false)
  const [erro, setErro] = useState<string | null>(null)
  const [locais, setLocais] = useState<string[]>([])

  // As imagens do computador, para o campo sugerir: é o caso comum de quem
  // escolhe "Imagem pronta" (a da empresa, baixada no terminal).
  useEffect(() => {
    let vivo = true
    apiServicos
      .images()
      .then((r) => vivo && setLocais(semMotorNaLista(r) ? [] : (r ?? [])))
      .catch(() => {})
    return () => {
      vivo = false
    }
  }, [])

  const verificar = async () => {
    const ref = d.image.trim()
    if (!ref) return
    setVerificando(true)
    setErro(null)
    try {
      const r = await apiServicos.image(ref)
      if (semMotorParaImagem(r)) {
        setInfo(null)
        setErro(t.servicos.semMotor.titulo)
      } else setInfo({ ref, info: r })
    } catch (err) {
      setInfo(null)
      setErro(err instanceof ApiError && err.message ? err.message : t.servicos.imagem.erroAoVerificar)
    } finally {
      setVerificando(false)
    }
  }

  const atual = info && info.ref === d.image.trim() ? info.info : null
  const plataforma = atual ? [atual.os, atual.arch].filter(Boolean).join('/') : ''

  /** Preenche a porta (a única exposta), a pasta e o comando pelo que a imagem diz. */
  const usarDaImagem = (i: ServiceImageInfo) =>
    ws.updateServiceDraft(tab.id, (draft) => ({
      port: i.exposedPorts?.length === 1 ? i.exposedPorts[0] : draft.port,
      workdir: i.workdir && i.workdir !== '/' ? i.workdir : draft.workdir,
      command: undefined,
      overrideEntrypoint: undefined,
    }))

  return (
    <Campo
      id={id}
      rotulo={c.imagem}
      dica={d.mode === 'preset' ? c.imagemDicaPredefinicao : undefined}
      problema={problema}
    >
      <div className="flex items-center gap-2">
        <Input
          id={id}
          value={d.image}
          onChange={(e) => ws.updateServiceDraft(tab.id, { image: e.target.value })}
          placeholder={d.mode === 'preset' ? undefined : c.imagemDicaPronta}
          list={`${id}-locais`}
          spellCheck={false}
          aria-invalid={problema ? true : undefined}
          className="h-8 min-w-0 flex-1 font-mono text-xs"
        />
        <datalist id={`${id}-locais`}>
          {locais.map((ref) => (
            <option key={ref} value={ref} />
          ))}
        </datalist>
        <Button variant="outline" size="xs" onClick={() => void verificar()} disabled={verificando || !d.image.trim()}>
          {verificando ? <Loader2 className="animate-spin" /> : <Search />} {verificando ? c.verificando : c.verificar}
        </Button>
      </div>
      {erro && <p className="text-destructive text-[11px]">{erro}</p>}
      {atual && (
        <div className="flex flex-col gap-1 text-[11px]">
          <p className={atual.present ? 'text-status-ok' : 'text-status-warn'}>
            {atual.present ? c.imagemPresente(plataforma) : c.imagemAusente}
          </p>
          {atual.emulated && <p className="text-status-warn">{t.servicos.frases.avisoEmulada(plataforma)}</p>}
          {atual.present && d.mode === 'image' && (
            <Button variant="ghost" size="xs" className="w-fit" onClick={() => usarDaImagem(atual)}>
              {c.usarDaImagem}
            </Button>
          )}
        </div>
      )}
    </Campo>
  )
}

/** As variáveis de ambiente: nome, valor, segredo; `PORT`, `HOME` e `RESQUI_*` são do Resqui. */
function Variaveis({ tab, t }: { tab: ServiceTab; t: Textos }) {
  const ws = useWorkspace()
  const c = t.servicos.config
  const env = tab.draft.env ?? []
  const mudar = (lista: ServiceEnv[]) => ws.updateServiceDraft(tab.id, { env: lista })
  const editar = (i: number, patch: Partial<ServiceEnv>) => mudar(env.map((e, j) => (j === i ? { ...e, ...patch } : e)))
  return (
    <div className="flex flex-col gap-1.5">
      <div className="flex items-center justify-between gap-2">
        <span className="text-xs font-medium">{c.variaveis}</span>
        <Button
          variant="ghost"
          size="xs"
          onClick={() => mudar([...env, { name: '', value: '' }])}
          disabled={env.length >= MAX_SERVICE_ENV}
        >
          <Plus /> {c.adicionarVariavel}
        </Button>
      </div>
      {env.length === 0 ? (
        <p className="text-muted-foreground text-[11px]">{c.semVariaveis}</p>
      ) : (
        <div className="overflow-hidden rounded-md border">
          {env.map((e, i) => {
            const problema = problemaDaVariavel(e, env)
            return (
              <div key={i} className="flex flex-col border-b last:border-b-0">
                <div className="flex items-center gap-1 px-1 py-1">
                  <Input
                    value={e.name}
                    onChange={(ev) => editar(i, { name: ev.target.value })}
                    placeholder={c.variavelNome}
                    aria-label={c.variavelNome}
                    aria-invalid={problema ? true : undefined}
                    spellCheck={false}
                    title={e.name || undefined}
                    // Nomes como PYTHONDONTWRITEBYTECODE não cabiam em 9rem: o
                    // nome leva 2/5 da linha, entre 7rem e 18rem.
                    className="h-7 w-2/5 max-w-72 min-w-28 shrink-0 border-0 font-mono text-xs shadow-none focus-visible:ring-1"
                  />
                  <Input
                    type={e.secret ? 'password' : 'text'}
                    value={e.value}
                    onChange={(ev) => editar(i, { value: ev.target.value })}
                    placeholder={c.variavelValor}
                    aria-label={c.variavelValor}
                    spellCheck={false}
                    autoComplete="off"
                    className="h-7 min-w-0 flex-1 border-0 font-mono text-xs shadow-none focus-visible:ring-1"
                  />
                  <label className="text-muted-foreground flex shrink-0 items-center gap-1 text-[11px]" title={c.segredoDica}>
                    <input
                      type="checkbox"
                      checked={!!e.secret}
                      onChange={(ev) => editar(i, { secret: ev.target.checked || undefined })}
                      className="accent-primary size-3"
                    />
                    {c.segredo}
                  </label>
                  <Button
                    variant="ghost"
                    size="icon-xs"
                    aria-label={c.removerVariavel(e.name)}
                    title={c.removerVariavel(e.name)}
                    onClick={() => mudar(env.filter((_, j) => j !== i))}
                    className="text-muted-foreground hover:text-destructive size-6"
                  >
                    <Trash2 className="size-3" />
                  </Button>
                </div>
                {problema && (
                  <p className="text-destructive px-2 pb-1 text-[11px]">
                    {problema === 'doResqui'
                      ? c.variavelDoResqui
                      : problema === 'repetida'
                        ? c.variavelRepetida
                        : c.variavelInvalida}
                  </p>
                )}
              </div>
            )
          })}
        </div>
      )}
    </div>
  )
}
