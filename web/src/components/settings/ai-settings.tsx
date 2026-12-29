import { useEffect, useRef, useState, type FormEvent, type ReactNode } from 'react'
import { AlertTriangle, CheckCircle2, KeyRound, Loader2, RefreshCw, Server, Trash2, XCircle } from 'lucide-react'
import { toast } from 'sonner'
import { Section } from '@/components/settings/section'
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
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { reportError } from '@/hooks/workspace/feedback'
import { formatarNumero, textos, useTextos, type Textos } from '@/i18n'
import { ApiError } from '@/lib/api'
import { apiIA } from '@/lib/api-ia'
import {
  ENDERECOS_PADRAO,
  NOMES_DOS_PROVEDORES,
  ROTULOS_DOS_PROVEDORES,
  chaveParaEnvio,
  comoFrase,
  estadoDoProvedor,
  estadoDoServidor,
  filaDeEscolha,
  modelosParaEscolha,
  provedorLocal,
  resumoDoProvedor,
  textoDaConexaoOk,
  textoDoEndpointDeTeste,
  type EstadoDoProvedor,
} from '@/lib/ia-config'
import {
  ESFORCOS,
  PROVEDORES,
  provedorDe,
  type AICredential,
  type AIModel,
  type AIModelList,
  type AISettingsUpdate,
  type AIStatus,
  type EsforcoDaIA,
  type ProvedorDaIA,
} from '@/lib/ia-types'
import { cn } from '@/lib/utils'

/** O perfil que o ant usa quando nenhum foi escolhido; é um nome, não se traduz. */
const PERFIL_PADRAO_DO_ANT = 'default'

/**
 * Variável de ambiente usada como fallback quando o servidor não informa qual
 * credencial foi usada. São nomes de variável, não texto traduzível.
 */
const VARIAVEL_DA_CHAVE: Readonly<Partial<Record<ProvedorDaIA, string>>> = {
  anthropic: 'ANTHROPIC_API_KEY',
  openai: 'OPENAI_API_KEY',
  gemini: 'GEMINI_API_KEY',
}
const VARIAVEL_DO_TOKEN = 'ANTHROPIC_AUTH_TOKEN'

/** O comando que liga o servidor e o que baixa um modelo, em cada provedor local. São comandos, não texto. */
const COMANDOS_LOCAIS: Readonly<Partial<Record<ProvedorDaIA, { ligar: string; baixar: string }>>> = {
  lmstudio: { ligar: 'lms server start', baixar: 'lms get' },
  ollama: { ligar: 'ollama serve', baixar: 'ollama pull' },
}

/** A mensagem do servidor como frase, quando ele mandou uma; senão, a da tela. */
function mensagemDe(err: unknown, padrao: string): string {
  return err instanceof ApiError && err.message ? comoFrase(err.message) : padrao
}

/** O resultado de "Testar conexão". */
type EstadoDoTeste =
  | { estado: 'ocioso' }
  | { estado: 'testando' }
  | { estado: 'ok' }
  | { estado: 'erro'; mensagem: string }

/** O endereço que a tela mostra de um provedor local: o do servidor, ou o padrão. */
function enderecoDe(status: AIStatus | null, provedor: ProvedorDaIA): string {
  return status?.endpoint || status?.baseURL || ENDERECOS_PADRAO[provedor] || ''
}

/**
 * Aba "IA": escolhe o provedor (Claude, OpenAI, LM Studio ou Ollama) e gerencia
 * credencial/endereço, modelo, esforço, teste de conexão e aviso de privacidade.
 * Vale para toda a aplicação; a chave é só de escrita. `inicial` injeta estado
 * pronto para renderização sem efeitos nos testes.
 */
export function AISettings({ inicial }: { inicial?: { status: AIStatus; modelos?: AIModelList | null } } = {}) {
  const t = useTextos()
  const l = t.ia.aba
  const [status, setStatus] = useState<AIStatus | null>(inicial?.status ?? null)
  const [modelos, setModelos] = useState<AIModelList | null>(inicial?.modelos ?? null)
  // A causa da leitura que falhou, vazia quando não há uma que ajude; `null` é
  // sem erro. O que falhou é a tela que diz, no idioma em vigor.
  const [erroDeCarga, setErroDeCarga] = useState<string | null>(null)
  const [carregando, setCarregando] = useState(!inicial)

  // O campo da chave (e do token do LM Studio) não é controlado: o React copia
  // o valor de um campo controlado para o atributo value do DOM, e a chave
  // ficaria na marcação da página enquanto se digita. Aqui ela só existe no
  // próprio campo, até salvar.
  const campoDaChave = useRef<HTMLInputElement>(null)
  const [temChave, setTemChave] = useState(false)
  const [salvandoChave, setSalvandoChave] = useState(false)
  const [confirmarRemocao, setConfirmarRemocao] = useState(false)
  const [salvando, setSalvando] = useState(false)
  // A troca de provedor em andamento, e o provedor escolhido que o servidor
  // ainda não confirmou: o rádio dele já aparece marcado, sem voltar ao
  // anterior enquanto o pedido anda. O grupo de rádios nunca é desligado no
  // meio da troca: o foco de quem usa as setas ficaria sem lugar.
  const [trocando, setTrocando] = useState(false)
  const [pendente, setPendente] = useState<ProvedorDaIA | null>(null)
  // O endereço não é segredo, e o campo é controlado. `null` é "o que está
  // gravado": só a edição da pessoa vira rascunho.
  const [rascunhoDoEndereco, setRascunhoDoEndereco] = useState<string | null>(null)
  const [erroDoEndereco, setErroDoEndereco] = useState<string | null>(null)
  // "Listar modelos": nos de nuvem, o único caminho, além de
  // Testar e Gerar, pelo qual esta aba faz o Resqui falar com o provedor.
  const [listando, setListando] = useState(false)
  const [teste, setTeste] = useState<EstadoDoTeste>({ estado: 'ocioso' })
  // As trocas de provedor vão uma de cada vez: com as setas, a pessoa passa
  // por vários rádios, e o que fica no servidor (e na tela) é o último. Só
  // usa setters e refs, que não mudam entre desenhos.
  const [trocaDeProvedor] = useState(() =>
    filaDeEscolha<ProvedorDaIA>(async (p, aindaVale) => {
      try {
        const s = await apiIA.update({ provider: p })
        if (!aindaVale()) return
        setStatus(s)
        setErroDeCarga(null)
        // O que era do provedor anterior não vale para este.
        setModelos(null)
        const m = await apiIA.models({ provider: p }).catch(() => null)
        if (aindaVale()) setModelos(m)
      } catch (err) {
        if (aindaVale()) reportError(err, textos().ia.aba.erroAoTrocarProvedor)
      } finally {
        if (aindaVale()) {
          setPendente(null)
          setTrocando(false)
        }
      }
    }),
  )

  // Cada clique em Atualizar é uma leitura nova.
  const [leitura, setLeitura] = useState(0)
  const carregar = () => {
    setCarregando(true)
    setLeitura((n) => n + 1)
  }

  // Depende de `t` de propósito: o motivo de não haver credencial e o da lista
  // de reserva vêm do servidor no idioma do pedido, e trocar de idioma os relê.
  useEffect(() => {
    let vivo = true
    // Lidos juntos para refletir o mesmo instante; falha na lista não derruba a aba.
    // Sem `live`, o servidor usa cache/fallback para nuvem e só consulta loopback nos locais.
    Promise.all([apiIA.get(), apiIA.models().catch(() => null)])
      .then(([s, m]) => {
        if (!vivo) return
        setStatus(s)
        setModelos(m)
        setErroDeCarga(null)
        // A configuração pode ter mudado por fora: o teste era o da anterior.
        setTeste({ estado: 'ocioso' })
      })
      .catch((err) => {
        if (vivo) setErroDeCarga(mensagemDe(err, ''))
      })
      .finally(() => {
        if (vivo) setCarregando(false)
      })
    return () => {
      vivo = false
    }
  }, [t, leitura])

  const provedor = provedorDe(status)
  const local = provedorLocal(provedor)
  const padrao = ENDERECOS_PADRAO[provedor] ?? ''
  const tokenSalvo = provedor === 'lmstudio' && status?.credential.source === 'saved'

  // O provedor muda pelo rádio ou por uma releitura (outra aba o trocou), e em
  // qualquer dos dois o que se digitou e se testou era do anterior. O campo da
  // chave nasce de novo com o provedor (key), vazio: `temChave` volta com ele.
  const [provedorDoFormulario, setProvedorDoFormulario] = useState(provedor)
  if (provedorDoFormulario !== provedor) {
    setProvedorDoFormulario(provedor)
    setTemChave(false)
    setRascunhoDoEndereco(null)
    setErroDoEndereco(null)
    setTeste({ estado: 'ocioso' })
  }

  /** Relê a lista do provedor; sem `live`, nos de nuvem, sem chamar ninguém. */
  const relerModelos = async (p: ProvedorDaIA, live = false) => {
    setModelos(await apiIA.models({ provider: p, live }).catch(() => null))
  }

  /** Mostra o status novo, e avisa quando a troca do endereço levou o token junto. */
  const receber = (s: AIStatus) => {
    setStatus(s)
    // O servidor respondeu com o estado de agora: a leitura que falhou antes já não vale.
    setErroDeCarga(null)
    if (s.tokenRemoved) toast(l.tokenRemovidoPeloEndereco)
  }

  /** Escolher um provedor já o ativa: a próxima geração vai para ele. */
  const escolherProvedor = (p: ProvedorDaIA) => {
    if (!status) return
    // Voltar ao ativo no meio de uma troca é uma escolha como outra: vai.
    if (!trocaDeProvedor.ocupada() && p === provedor) return
    setPendente(p)
    setTrocando(true)
    void trocaDeProvedor.pedir(p)
  }

  const salvarChave = async (e: FormEvent) => {
    e.preventDefault()
    const pronta = chaveParaEnvio(campoDaChave.current?.value ?? '')
    if ('problema' in pronta) {
      if (pronta.problema === 'espaco') toast.error(local ? l.tokenComEspaco : l.chaveComEspaco)
      return
    }
    setSalvandoChave(true)
    try {
      // O provedor vai sempre: com outra aba aberta, o ativo do servidor pode
      // não ser o desta tela, e a chave cairia no provedor errado.
      receber(await apiIA.saveKey(pronta.chave, provedor))
      // O campo esvazia: a chave não volta, nem para a própria tela.
      if (campoDaChave.current) campoDaChave.current.value = ''
      setTemChave(false)
      setTeste({ estado: 'ocioso' })
      await relerModelos(provedor)
    } catch (err) {
      reportError(err, local ? l.erroAoSalvarToken : l.erroAoSalvarChave)
    } finally {
      setSalvandoChave(false)
    }
  }

  const removerChave = async () => {
    setConfirmarRemocao(false)
    setSalvandoChave(true)
    try {
      receber(await apiIA.deleteKey(provedor))
      setTeste({ estado: 'ocioso' })
      await relerModelos(provedor)
    } catch (err) {
      reportError(err, local ? l.erroAoRemoverToken : l.erroAoRemoverChave)
    } finally {
      setSalvandoChave(false)
    }
  }

  // O provedor vai junto pelo mesmo motivo da chave: o modelo escolhido aqui
  // é deste provedor, mesmo que outra aba tenha trocado o ativo.
  const aplicar = async (patch: Omit<AISettingsUpdate, 'provider'>) => {
    setSalvando(true)
    try {
      receber(await apiIA.update({ provider: provedor, ...patch }))
    } catch (err) {
      reportError(err, l.erroAoSalvar)
    } finally {
      setSalvando(false)
    }
  }

  const salvarEndereco = async (endereco: string) => {
    setSalvando(true)
    setErroDoEndereco(null)
    try {
      receber(await apiIA.update({ provider: provedor, baseURL: endereco.trim() }))
      setRascunhoDoEndereco(null)
      setTeste({ estado: 'ocioso' })
      await relerModelos(provedor)
    } catch (err) {
      // A recusa do endereço (400) fica junto do campo, onde a pessoa corrige.
      if (err instanceof ApiError && err.status === 400) setErroDoEndereco(mensagemDe(err, l.erroAoSalvarEndereco))
      else reportError(err, l.erroAoSalvarEndereco)
    } finally {
      setSalvando(false)
    }
  }

  /**
   * Pede ao provedor de nuvem a lista viva da conta: é um clique, e só ele faz
   * isso. Num local, é o Atualizar do bloco Servidor que consulta de novo.
   */
  const listarModelos = async () => {
    setListando(true)
    try {
      setModelos(await apiIA.models({ provider: provedor, live: true }))
    } catch (err) {
      reportError(err, l.erroAoListarModelos)
    } finally {
      setListando(false)
    }
  }

  const testar = async () => {
    const esteTeste: EstadoDoTeste = { estado: 'testando' }
    setTeste(esteTeste)
    // Trocar de provedor, de chave ou de endereço no meio descarta o teste: o
    // resultado que chega depois era da configuração de antes.
    const concluir = (fim: EstadoDoTeste) => setTeste((atual) => (atual === esteTeste ? fim : atual))
    try {
      await apiIA.test(provedor)
      concluir({ estado: 'ok' })
    } catch (err) {
      concluir({ estado: 'erro', mensagem: mensagemDe(err, l.erroAoTestar) })
    }
  }

  const escolhas = status ? modelosParaEscolha(modelos, status.model) : []
  const semCredencial = !status || status.credential.source === 'none'
  const comEsforco = status?.effortSupported !== false
  const servidor = estadoDoServidor(modelos, provedor)
  const enderecoSalvo = status?.baseURL || padrao
  const endereco = rascunhoDoEndereco ?? enderecoSalvo
  const foraDoPadrao = enderecoSalvo !== padrao
  // Salvar outro endereço e restaurar o padrão removem o token, sem perguntar:
  // o aviso aparece quando um dos dois está ao alcance.
  const avisarDoToken = tokenSalvo && (foraDoPadrao || endereco.trim() !== enderecoSalvo)
  const comandos = COMANDOS_LOCAIS[provedor]

  // O que se diz sob o seletor de modelo, quando há o que dizer: como baixar o
  // primeiro, num local sem nenhum; de onde veio a lista, nos de nuvem (sem
  // credencial, nada: a dica mandaria usar um botão que está desligado).
  let dicaDoModelo: ReactNode = null
  if (local) {
    if (servidor.tipo === 'semModelos' && comandos) {
      const comando = <code className="bg-muted rounded px-1 font-mono">{comandos.baixar}</code>
      dicaDoModelo = provedor === 'ollama' ? l.comoBaixarOllama(comando) : l.comoBaixarLMStudio(comando)
    }
  } else if (modelos && !semCredencial) {
    if (modelos.live) dicaDoModelo = l.listaViva
    else dicaDoModelo = modelos.detail ? l.listaDeReservaMotivo(comoFrase(modelos.detail)) : l.listaDeReserva
  }

  const botaoAtualizar = (
    // Reler no meio de uma troca (ou trocar no meio de uma releitura) poria na
    // tela um status lido antes do PUT: um espera o outro.
    <Button variant="ghost" size="xs" onClick={carregar} disabled={carregando || trocando}>
      <RefreshCw className={cn(carregando && 'animate-spin')} /> {t.comum.acoes.atualizar}
    </Button>
  )

  /** A caixa de estado do topo: o erro da leitura, "lendo…" ou o conteúdo. */
  const caixaDeEstado = (conteudo: ReactNode) => (
    <div role="status" aria-live="polite" className="rounded-lg border p-3 text-sm">
      {erroDeCarga !== null ? (
        <div className="flex flex-col gap-1 text-xs">
          <p className="text-destructive flex items-start gap-1.5 font-medium">
            <XCircle className="mt-px size-3.5 shrink-0" aria-hidden /> {l.erroAoCarregar}
          </p>
          {erroDeCarga && <p className="text-muted-foreground pl-5">{erroDeCarga}</p>}
        </div>
      ) : !status ? (
        <p className="text-muted-foreground flex items-center gap-1.5 text-xs">
          <Loader2 className="size-3.5 animate-spin" aria-hidden /> {l.carregando}
        </p>
      ) : (
        conteudo
      )}
    </div>
  )

  /** O campo só de escrita da chave (nuvem) ou do token (LM Studio), com salvar e remover. */
  const formularioDaChave = (
    rotulo: string,
    placeholder: string | undefined,
    salvar: string,
    remover: string,
    descritoPor?: string,
  ) => (
    <form onSubmit={(e) => void salvarChave(e)} className="flex flex-wrap items-end gap-2">
      <div className="grid min-w-64 flex-1 gap-2">
        <Label htmlFor="ia-chave" className="sr-only">
          {rotulo}
        </Label>
        <Input
          // Um campo por provedor: a chave digitada para um nunca fica no
          // campo do outro depois da troca (os dois de nuvem ocupam o mesmo
          // lugar da tela, e o React reaproveitaria o elemento).
          key={provedor}
          id="ia-chave"
          type="password"
          autoComplete="off"
          spellCheck={false}
          autoCapitalize="off"
          ref={campoDaChave}
          defaultValue=""
          onChange={(e) => setTemChave(e.target.value.trim() !== '')}
          placeholder={placeholder}
          aria-describedby={descritoPor}
          className="font-mono text-xs"
        />
      </div>
      <Button type="submit" disabled={salvandoChave || trocando || !temChave}>
        <KeyRound /> {salvar}
      </Button>
      {status?.credential.source === 'saved' && (
        <Button
          type="button"
          variant="outline"
          disabled={salvandoChave || trocando}
          onClick={() => setConfirmarRemocao(true)}
        >
          <Trash2 /> {remover}
        </Button>
      )}
    </form>
  )

  return (
    <div className="flex flex-col gap-5">
      <p className="text-muted-foreground text-xs">{l.explicacao}</p>

      <Section title={l.provedor} hint={l.provedorDica}>
        <SeletorDeProvedor
          t={t}
          status={status}
          modelos={modelos}
          escolhido={pendente}
          desligado={!status || carregando}
          onEscolher={escolherProvedor}
        />
      </Section>

      {status?.testEndpoint && (
        <p
          role="note"
          className="border-status-warn/40 bg-status-warn/10 flex items-start gap-1.5 rounded-md border px-2.5 py-2 text-xs"
        >
          <AlertTriangle className="text-status-warn mt-px size-3.5 shrink-0" aria-hidden />
          <span>{textoDoEndpointDeTeste(t, provedor)}</span>
        </p>
      )}

      {local ? (
        <Section title={l.servidor} action={botaoAtualizar}>
          {caixaDeEstado(
            <EstadoDoServidorLocal t={t} provedor={provedor} endereco={enderecoDe(status, provedor)} modelos={modelos} />,
          )}
          <form
            onSubmit={(e) => {
              e.preventDefault()
              void salvarEndereco(endereco)
            }}
            className="flex flex-wrap items-end gap-2"
          >
            <div className="grid min-w-64 flex-1 gap-2">
              <Label htmlFor="ia-endereco">{l.endereco}</Label>
              <Input
                id="ia-endereco"
                inputMode="url"
                autoComplete="off"
                spellCheck={false}
                autoCapitalize="off"
                value={endereco}
                onChange={(e) => {
                  setRascunhoDoEndereco(e.target.value)
                  setErroDoEndereco(null)
                }}
                placeholder={padrao}
                aria-invalid={erroDoEndereco ? true : undefined}
                aria-describedby={[
                  'ia-endereco-dica',
                  erroDoEndereco && 'ia-endereco-erro',
                  avisarDoToken && 'ia-endereco-token',
                ]
                  .filter(Boolean)
                  .join(' ')}
                className="font-mono text-xs"
              />
            </div>
            <Button
              type="submit"
              disabled={
                salvando || trocando || !status || endereco.trim() === '' || endereco.trim() === (status.baseURL ?? '')
              }
            >
              {l.salvarEndereco}
            </Button>
            {foraDoPadrao && (
              <Button
                type="button"
                variant="outline"
                disabled={salvando || trocando}
                onClick={() => void salvarEndereco(padrao)}
              >
                {l.restaurarPadrao}
              </Button>
            )}
          </form>
          {erroDoEndereco && (
            <p id="ia-endereco-erro" role="alert" className="text-destructive flex items-start gap-1.5 text-xs">
              <XCircle className="mt-px size-3.5 shrink-0" aria-hidden /> {erroDoEndereco}
            </p>
          )}
          <p id="ia-endereco-dica" className="text-muted-foreground text-xs">
            {l.enderecoDica(padrao)}
          </p>
          {avisarDoToken && (
            <p id="ia-endereco-token" className="text-status-warn flex items-start gap-1.5 text-xs">
              <AlertTriangle className="mt-px size-3.5 shrink-0" aria-hidden /> {l.trocarRemoveToken}
            </p>
          )}
        </Section>
      ) : (
        <Section
          title={l.credencial}
          hint={
            provedor === 'openai'
              ? l.credencialDicaOpenAI
              : provedor === 'gemini'
                ? l.credencialDicaGemini
                : l.credencialDica
          }
          action={botaoAtualizar}
        >
          {caixaDeEstado(status && <FonteDaCredencial t={t} credencial={status.credential} provedor={provedor} />)}
          {formularioDaChave(
            l.chave,
            provedor === 'openai'
              ? l.chavePlaceholderOpenAI
              : provedor === 'gemini'
                ? l.chavePlaceholderGemini
                : l.chavePlaceholder,
            l.salvarChave,
            l.removerChave,
            'ia-chave-dica',
          )}
          <p id="ia-chave-dica" className="text-muted-foreground text-xs">
            {l.chaveDica}
          </p>
        </Section>
      )}

      {provedor === 'lmstudio' && (
        <Section title={l.token} hint={l.tokenDica}>
          {/* A região existe mesmo vazia: sem isso, o leitor de tela não anuncia
              o token que acabou de ser salvo. Vazia, não ocupa o vão do bloco. */}
          <div role="status" aria-live="polite" className="text-xs empty:-mb-2">
            {tokenSalvo && (
              <p className="flex items-center gap-1.5">
                <KeyRound className="text-status-ok size-3.5 shrink-0" aria-hidden />
                {status?.credential.hint && status.credential.hint !== '…'
                  ? l.tokenSalvoComFinal(status.credential.hint)
                  : l.tokenSalvo}
              </p>
            )}
          </div>
          {formularioDaChave(l.token, undefined, l.salvarToken, l.removerToken)}
        </Section>
      )}

      <div className="flex flex-wrap gap-4">
        <div className="grid min-w-64 flex-1 content-start gap-2">
          <Label htmlFor="ia-modelo">{l.modelo}</Label>
          <div className="flex min-w-0 gap-2">
            <Select
              value={status?.model ?? ''}
              disabled={!status || salvando || trocando || escolhas.length === 0}
              onValueChange={(model) => void aplicar({ model })}
            >
              <SelectTrigger
                id="ia-modelo"
                // No gatilho, uma linha só: o que não couber dos detalhes é
                // cortado, e não quebrado por cima da borda.
                className="min-w-0 flex-1 [&_[data-slot=select-value]>span]:flex-nowrap"
                aria-describedby={dicaDoModelo ? 'ia-modelo-dica' : undefined}
              >
                <SelectValue
                  placeholder={escolhas.length > 0 ? l.semModeloEscolhido : local ? l.provedorEstados.semModeloEscolhido : undefined}
                />
              </SelectTrigger>
              <SelectContent>
                {escolhas.map((m) => (
                  <SelectItem key={m.id} value={m.id} disabled={Boolean(m.unavailable)}>
                    <ItemDoModelo t={t} modelo={m} provedor={provedor} />
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
            {/* Nos locais, o Atualizar do bloco Servidor já relê os modelos.
                O mínimo segura a largura quando o texto vira "Listando…". */}
            {!local && (
              <Button
                variant="outline"
                className="min-w-40"
                onClick={() => void listarModelos()}
                disabled={listando || semCredencial}
              >
                {listando ? <Loader2 className="animate-spin" /> : <RefreshCw />}
                {listando ? l.listandoModelos : modelos?.live ? l.atualizarModelos : l.listarModelos}
              </Button>
            )}
          </div>
          {dicaDoModelo && (
            <p id="ia-modelo-dica" className="text-muted-foreground text-xs">
              {dicaDoModelo}
            </p>
          )}
        </div>

        <div className="grid content-start gap-2">
          <Label htmlFor="ia-esforco">{l.esforco}</Label>
          {comEsforco ? (
            <Select
              value={status?.effort ?? ''}
              disabled={!status || salvando || trocando}
              onValueChange={(effort) => void aplicar({ effort: effort as EsforcoDaIA })}
            >
              <SelectTrigger id="ia-esforco" className="w-40">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                {ESFORCOS.map((e) => (
                  <SelectItem key={e} value={e}>
                    {l.esforcos[e]}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          ) : (
            // Desligado, e não escondido: a pessoa vê que o esforço existe e
            // por que aqui ele não muda nada. A largura acompanha o texto
            // (w-fit do gatilho, com o mínimo do seletor ligado): com w-40
            // fixo, "Padrão do modelo" saía cortado no navegador, e o
            // espanhol ("Predeterminado del modelo") é mais longo.
            <Select value="" disabled>
              <SelectTrigger id="ia-esforco" className="min-w-40" aria-describedby="ia-esforco-dica">
                <SelectValue placeholder={l.esforcoPadraoDoModelo} />
              </SelectTrigger>
              <SelectContent />
            </Select>
          )}
        </div>
      </div>
      <p id="ia-esforco-dica" className="text-muted-foreground -mt-3 text-xs">
        {comEsforco ? l.esforcoDica : l.esforcoDicaLocal}
      </p>

      <div className="flex flex-wrap items-center gap-3">
        <Button
          variant="outline"
          size="sm"
          onClick={() => void testar()}
          disabled={teste.estado === 'testando' || semCredencial}
        >
          {teste.estado === 'testando' ? <Loader2 className="animate-spin" /> : <CheckCircle2 />}
          {teste.estado === 'testando' ? l.testando : l.testar}
        </Button>
        <span role="status" aria-live="polite" className="text-xs">
          {teste.estado === 'ok' ? (
            <span className="text-status-ok flex items-center gap-1">
              <CheckCircle2 className="size-3.5" aria-hidden />{' '}
              {textoDaConexaoOk(t, provedor, status?.model ?? '')}
            </span>
          ) : teste.estado === 'erro' ? (
            <span className="text-destructive flex items-start gap-1">
              <XCircle className="mt-px size-3.5 shrink-0" aria-hidden /> {teste.mensagem}
            </span>
          ) : (
            !local && <span className="text-muted-foreground">{l.testeDica}</span>
          )}
        </span>
      </div>

      <Section title={l.privacidade}>
        <PrivacidadeDoProvedor t={t} status={status} />
      </Section>

      <AlertDialog open={confirmarRemocao} onOpenChange={setConfirmarRemocao}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>{local ? l.removerTokenTitulo : l.removerChaveTitulo}</AlertDialogTitle>
            <AlertDialogDescription>
              {local ? l.removerTokenDescricao : l.removerChaveDescricao}
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>{t.comum.acoes.cancelar}</AlertDialogCancel>
            <AlertDialogAction
              className="bg-destructive text-destructive-foreground hover:bg-destructive/90"
              onClick={() => void removerChave()}
            >
              {t.comum.acoes.remover}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </div>
  )
}

/**
 * Os quatro provedores em rádios de verdade (o mesmo grupo, as setas trocam,
 * cada um com rótulo e a descrição lida junto), com uma linha do que ele é e
 * o estado dele. Escolher um já o ativa: não há "usar este" à parte, porque
 * trocar não gasta nem envia nada. Sem status (lendo), a Anthropic aparece
 * marcada e o grupo fica desligado.
 */
export function SeletorDeProvedor({
  t,
  status,
  modelos,
  escolhido = null,
  desligado,
  onEscolher,
}: {
  t: Textos
  status: AIStatus | null
  modelos: AIModelList | null
  /** O provedor que a pessoa acabou de escolher, ainda sem a resposta do servidor. */
  escolhido?: ProvedorDaIA | null
  desligado: boolean
  onEscolher: (provedor: ProvedorDaIA) => void
}) {
  const l = t.ia.aba
  const ativo = escolhido ?? provedorDe(status)
  return (
    <fieldset className="grid gap-1.5 sm:grid-cols-2" disabled={desligado}>
      <legend className="sr-only">{l.provedor}</legend>
      {PROVEDORES.map((p) => {
        const id = `ia-provedor-${p}`
        const marcado = p === ativo
        const estado = status ? estadoDoProvedor(resumoDoProvedor(status, p), marcado, modelos) : null
        return (
          <div
            key={p}
            className={cn('flex items-start gap-2 rounded-md border px-2.5 py-2', marcado && 'border-primary bg-muted/40')}
          >
            <input
              id={id}
              type="radio"
              name="ia-provedor"
              value={p}
              checked={marcado}
              onChange={() => onEscolher(p)}
              aria-describedby={`${id}-dica`}
              className="accent-primary mt-0.5 size-3.5 shrink-0 cursor-pointer"
            />
            <div className="grid min-w-0 flex-1 gap-0.5">
              <label htmlFor={id} className="cursor-pointer text-sm font-medium">
                {ROTULOS_DOS_PROVEDORES[p]}
              </label>
              {/* O ponto vem antes do estado e é cortado quando ele cai para a
                  linha de baixo: sem isso, sobraria solto no fim da primeira. */}
              <p id={`${id}-dica`} className="text-muted-foreground overflow-hidden text-xs">
                <span className="-ml-3 flex flex-wrap items-center">
                  <span className="pl-3">{provedorLocal(p) ? l.provedorLinhas.local : l.provedorLinhas.nuvem}</span>
                  {estado && (
                    <span className="flex pl-1">
                      <span className="w-2 shrink-0" aria-hidden>
                        ·
                      </span>
                      <MarcaDoEstado t={t} estado={estado} ativo={marcado} />
                    </span>
                  )}
                </span>
              </p>
            </div>
          </div>
        )
      })}
    </fieldset>
  )
}

/**
 * O estado de um provedor com um ícone e a palavra: a cor nunca é a única
 * pista. O que falta só é alerta no provedor em uso; nos outros, é informação.
 */
function MarcaDoEstado({ t, estado, ativo }: { t: Textos; estado: EstadoDoProvedor; ativo: boolean }) {
  const texto = t.ia.aba.provedorEstados[estado]
  if (estado === 'consultando') {
    return (
      <span className="flex items-center gap-1">
        <Loader2 className="size-3 animate-spin" aria-hidden /> {texto}
      </span>
    )
  }
  const bom = estado === 'configurado' || estado === 'servidorEncontrado'
  if (!bom && !ativo) return <span>{texto}</span>
  return (
    <span className={cn('flex items-center gap-1', bom ? 'text-status-ok' : 'text-status-warn')}>
      {bom ? <CheckCircle2 className="size-3" aria-hidden /> : <AlertTriangle className="size-3" aria-hidden />}
      {texto}
    </span>
  )
}

/**
 * Um modelo no seletor: o nome, o id quando difere, e o que o provedor disse
 * dele. No LM Studio, a janela de um modelo que não está carregado é o máximo
 * dele, e não a que ele terá: carregado sob demanda, vale a janela padrão do
 * aplicativo, quase sempre bem menor.
 */
export function ItemDoModelo({ t, modelo, provedor }: { t: Textos; modelo: AIModel; provedor: ProvedorDaIA }) {
  const l = t.ia.aba
  const janela = modelo.contextLength ? formatarNumero(modelo.contextLength) : ''
  const detalhes = [
    modelo.detail ?? '',
    !janela ? '' : provedor === 'lmstudio' && !modelo.loaded ? l.modeloJanelaMaxima(janela) : l.modeloJanela(janela),
    modelo.loaded ? l.modeloCarregado : '',
    modelo.unavailable ?? '',
  ].filter(Boolean)
  return (
    <span className="flex flex-wrap items-baseline gap-x-2">
      <span>{modelo.name}</span>
      {modelo.name !== modelo.id && <span className="text-muted-foreground font-mono text-[10px]">{modelo.id}</span>}
      {detalhes.length > 0 && <span className="text-muted-foreground text-[10px]">{detalhes.join(' · ')}</span>}
    </span>
  )
}

/**
 * O que a consulta ao servidor local achou: encontrado (com quantos
 * modelos), no ar sem modelo nenhum, ou fora do ar (com a mensagem do
 * servidor, que diz o que fazer no outro aplicativo; sem ela, a da tela).
 */
export function EstadoDoServidorLocal({
  t,
  provedor,
  endereco,
  modelos,
}: {
  t: Textos
  provedor: ProvedorDaIA
  endereco: string
  modelos: AIModelList | null
}) {
  const l = t.ia.aba
  const nome = NOMES_DOS_PROVEDORES[provedor]
  const estado = estadoDoServidor(modelos, provedor)
  const comandos = COMANDOS_LOCAIS[provedor]
  const comando = (texto: string) => <code className="bg-muted rounded px-1 font-mono">{texto}</code>
  switch (estado.tipo) {
    case 'consultando':
      return (
        <p className="text-muted-foreground flex items-center gap-1.5 text-xs">
          <Loader2 className="size-3.5 animate-spin" aria-hidden /> {l.servidorConsultando}
        </p>
      )
    case 'encontrado':
      return (
        <p className="flex items-center gap-1.5">
          <Server className="text-status-ok size-3.5 shrink-0" aria-hidden />
          {l.servidorEncontrado(nome, endereco, estado.modelos)}
        </p>
      )
    // Como baixar um modelo fica na linha do seletor de modelo, onde ele faz falta.
    case 'semModelos':
      return (
        <p className="flex items-center gap-1.5 font-medium">
          <AlertTriangle className="text-status-warn size-3.5 shrink-0" aria-hidden />
          {l.servidorSemModelos(nome, endereco)}
        </p>
      )
    // Com o motivo do servidor, ele é a frase: já diz o endereço e o que fazer,
    // e nem sempre é "não respondeu" — um servidor que respondeu, mas não como
    // o LM Studio, ou que pediu um token, também chega aqui.
    case 'naoRespondeu':
      return estado.motivo ? (
        <p className="flex items-start gap-1.5 font-medium">
          <AlertTriangle className="text-status-warn mt-0.5 size-3.5 shrink-0" aria-hidden />
          {comoFrase(estado.motivo)}
        </p>
      ) : (
        <div className="flex flex-col gap-1.5">
          <p className="flex items-center gap-1.5 font-medium">
            <AlertTriangle className="text-status-warn size-3.5 shrink-0" aria-hidden />
            {l.servidorNaoRespondeu(nome, endereco)}
          </p>
          {comandos && (
            <p className="text-xs">
              {provedor === 'ollama'
                ? l.comoLigarOllama(comando(comandos.ligar))
                : l.comoLigarLMStudio(comando(comandos.ligar))}
            </p>
          )}
        </div>
      )
  }
}

/**
 * Aviso do que sai da máquina com o provedor ativo. "Só neste computador" só
 * aparece quando o servidor informa `this-machine` (a tela não deduz pelo
 * endereço). Sem status, exibe os textos da Anthropic.
 */
export function PrivacidadeDoProvedor({ t, status }: { t: Textos; status: AIStatus | null }) {
  const l = t.ia.aba
  const provedor = provedorDe(status)
  const nome = NOMES_DOS_PROVEDORES[provedor]
  // O que do histórico vai vale para os quatro: a regra é do construtor do
  // contexto, no servidor, e não do provedor que o recebe.
  let aVista: string[]
  let detalhes: string[]
  if (provedor === 'anthropic') {
    aVista = [l.privacidadeQuando(nome), l.privacidadeOQue, l.privacidadeLimpeza, l.privacidadeCusto]
    detalhes = [l.privacidadeHistorico, l.privacidadeChave]
  } else if (provedor === 'openai') {
    aVista = [
      l.privacidadeQuando(nome),
      l.privacidadeOQue,
      l.privacidadeLimpeza,
      l.privacidadeCustoOpenAI,
      l.privacidadeRetencaoOpenAI,
    ]
    detalhes = [l.privacidadeHistorico, l.privacidadeArmazenamentoOpenAI, l.privacidadeChave]
  } else if (provedor === 'gemini') {
    aVista = [
      l.privacidadeQuando(nome),
      l.privacidadeOQue,
      l.privacidadeLimpeza,
      l.privacidadeCustoGemini,
    ]
    detalhes = [l.privacidadeHistorico, l.privacidadeTreinoGemini, l.privacidadeChave]
  } else {
    const doLMStudio = provedor === 'lmstudio'
    const lmLink = doLMStudio ? [l.privacidadeLMLink] : []
    const oQueVai = [l.privacidadeOQue, l.privacidadeLimpeza]
    const doServidor = [l.privacidadeHistorico, l.privacidadeConsultaLocal(nome)]
    if (doLMStudio) doServidor.push(l.privacidadeLogLMStudio, l.privacidadeToken)
    if (status?.destination === 'this-machine') {
      aVista = [l.privacidadeQuandoLocal(nome), ...lmLink, l.privacidadeCustoLocal]
      detalhes = [...oQueVai, ...doServidor]
    } else {
      // Pode sair do computador: o que vai volta a ser o que decide.
      aVista = [l.privacidadeQuandoForaDaMaquina(nome), ...lmLink, ...oQueVai]
      detalhes = doServidor
    }
  }
  const lista = (frases: string[]) => (
    <ul className="text-muted-foreground flex list-disc flex-col gap-1 pl-4 text-xs">
      {frases.map((frase) => (
        <li key={frase}>{frase}</li>
      ))}
    </ul>
  )
  return (
    <>
      {lista(aVista)}
      <details className="rounded-md border px-2.5 py-1.5">
        <summary className="cursor-pointer text-xs font-medium">{l.privacidadeDetalhes}</summary>
        <div className="mt-2">{lista(detalhes)}</div>
      </details>
    </>
  )
}

/**
 * Origem da credencial em uma frase. Sem credencial, prioriza o motivo vindo do
 * servidor (que cobre casos como chave ilegível no keyring/banco).
 */
export function FonteDaCredencial({
  t,
  credencial,
  provedor = 'anthropic',
}: {
  t: Textos
  credencial: AICredential
  provedor?: ProvedorDaIA
}) {
  const f = t.ia.aba.fontes
  switch (credencial.source) {
    case 'saved':
      return (
        <p className="flex items-center gap-1.5">
          <KeyRound className="text-status-ok size-3.5 shrink-0" aria-hidden />
          {credencial.hint && credencial.hint !== '…' ? f.salvaComFinal(credencial.hint) : f.salva}
        </p>
      )
    case 'env-api-key':
      return (
        <p className="flex items-center gap-1.5">
          <KeyRound className="text-status-ok size-3.5 shrink-0" aria-hidden />
          <span>
            {f.variavelChave(
              <code className="font-mono text-xs">
                {credencial.variable || VARIAVEL_DA_CHAVE[provedor] || VARIAVEL_DA_CHAVE.anthropic}
              </code>,
            )}
          </span>
        </p>
      )
    case 'env-auth-token':
      return (
        <p className="flex items-center gap-1.5">
          <KeyRound className="text-status-ok size-3.5 shrink-0" aria-hidden />
          <span>
            {f.variavelToken(<code className="font-mono text-xs">{credencial.variable || VARIAVEL_DO_TOKEN}</code>)}
          </span>
        </p>
      )
    case 'profile':
      return (
        <p className="flex items-center gap-1.5">
          <KeyRound className="text-status-ok size-3.5 shrink-0" aria-hidden />
          {f.perfil(credencial.profile || PERFIL_PADRAO_DO_ANT)}
        </p>
      )
    case 'not-needed':
      return (
        <p className="flex items-center gap-1.5">
          <CheckCircle2 className="text-status-ok size-3.5 shrink-0" aria-hidden />
          {f.naoPrecisa}
        </p>
      )
    default:
      return (
        <div className="flex flex-col gap-1.5">
          <p className="flex items-start gap-1.5 font-medium">
            <AlertTriangle className="text-status-warn mt-0.5 size-3.5 shrink-0" aria-hidden />
            {credencial.detail ? comoFrase(credencial.detail) : f.nenhuma(NOMES_DOS_PROVEDORES[provedor])}
          </p>
          {provedor === 'anthropic' ? (
            <p className="text-xs">
              {t.ia.aba.comoConfigurar(<code className="bg-muted rounded px-1 font-mono">ant auth login</code>)}
            </p>
          ) : provedor === 'gemini' ? (
            !credencial.detail && <p className="text-xs">{t.ia.aba.comoConfigurarGemini}</p>
          ) : (
            !credencial.detail && <p className="text-xs">{t.ia.aba.comoConfigurarOpenAI}</p>
          )}
        </div>
      )
  }
}
