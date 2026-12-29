import { useId, useState } from 'react'
import { AlertTriangle, ChevronRight, Eye, EyeOff } from 'lucide-react'
import type { CamposDeAuthProps } from '@/components/auth/types'
import { CodeEditor } from '@/components/code-editor'
import { Button } from '@/components/ui/button'
import { Label } from '@/components/ui/label'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { Switch } from '@/components/ui/switch'
import { VarInput } from '@/components/var-input'
import { useTextos } from '@/i18n'
import {
  SEM_PREFIXO,
  campoObrigatorio,
  camposFaltando,
  camposVisiveis,
  comecouAPreencher,
  ehSemPrefixo,
  gravarCampo,
  valorDoCampo,
  type CampoDeAuth,
  type SecaoDeAuth,
} from '@/lib/auth-fields'
import { authParam } from '@/lib/auth-params'
import type { Auth } from '@/lib/types'
import { cn } from '@/lib/utils'

interface CamposDaTabelaProps extends CamposDeAuthProps {
  /** Só os campos desta seção da tabela; ausente, todos os do tipo. */
  secao?: SecaoDeAuth
  /** Mostra embaixo o que falta preencher. Desligue quando o aviso vier de fora. */
  aviso?: boolean
}

/**
 * O formulário de qualquer tipo de autenticação, desenhado a partir da tabela
 * de lib/auth-fields.ts. Os campos que se aplicam aparecem em duas colunas; os
 * avançados ficam recolhidos, porque na maioria dos casos o servidor os
 * preenche sozinho (nonce, timestamp) ou ninguém os muda.
 */
export function CamposDaTabela({
  auth,
  onChange,
  idPrefix,
  contexto,
  secao,
  aviso = true,
}: CamposDaTabelaProps) {
  // Os campos vêm no idioma em vigor (lib/auth-fields.ts lê o dicionário na
  // hora); o hook é o que redesenha o formulário quando o idioma troca.
  const t = useTextos()
  const [avancadoAberto, setAvancadoAberto] = useState(false)
  const idAvancado = `${idPrefix}-avancado`

  const visiveis = camposVisiveis(auth).filter((c) => secao === undefined || c.secao === secao)
  const principais = visiveis.filter((c) => !c.avancado)
  const avancados = visiveis.filter((c) => c.avancado)
  // Um avançado preenchido fica à vista: quem importou uma coleção com realm
  // escrito precisa ver que ele está lá, sem adivinhar que deve abrir a seção.
  // O padrão escrito (a troca de tipo grava o das seleções) não conta: é o
  // mesmo que estar em branco.
  const avancadoPreenchido = avancados.some((c) => {
    const v = authParam(auth, c.key)
    return v !== '' && v !== c.padrao
  })
  const aberto = avancadoAberto || avancadoPreenchido

  const gravar = (campo: CampoDeAuth, valor: string | boolean) => onChange(gravarCampo(auth, campo, valor))

  // Um fieldset desligado desliga de uma vez todo campo e botão daqui, inclusive
  // os da seção avançada — que, preenchida, já abre sozinha.
  return (
    <fieldset
      disabled={contexto.somenteLeitura}
      className="flex max-w-xl min-w-0 flex-col gap-3 disabled:opacity-60"
    >
      {principais.length > 0 && (
        <Grade
          campos={principais}
          auth={auth}
          idPrefix={idPrefix}
          gravar={gravar}
          desligado={contexto.somenteLeitura}
        />
      )}

      {avancados.length > 0 && (
        <div className="flex flex-col gap-3">
          <button
            type="button"
            className="text-muted-foreground hover:text-foreground focus-visible:ring-ring/40 flex w-fit items-center gap-1 rounded-sm text-xs font-medium outline-none focus-visible:ring-[3px] disabled:cursor-default"
            aria-expanded={aberto}
            aria-controls={idAvancado}
            // Com algo preenchido a seção não recolhe: esconderia um valor em uso.
            disabled={avancadoPreenchido}
            title={avancadoPreenchido ? t.auth.formulario.avancadoPreenchido : undefined}
            onClick={() => setAvancadoAberto((v) => !v)}
          >
            <ChevronRight className={cn('size-3.5 transition-transform', aberto && 'rotate-90')} />
            {t.auth.formulario.avancado}
          </button>
          {aberto && (
            <div id={idAvancado}>
              <Grade
                campos={avancados}
                auth={auth}
                idPrefix={idPrefix}
                gravar={gravar}
                desligado={contexto.somenteLeitura}
              />
            </div>
          )}
        </div>
      )}

      {aviso && <AvisoDeFaltantes auth={auth} secao={secao} />}
    </fieldset>
  )
}

/**
 * "Falta preencher: …". Só avisa: quem recusa é o servidor, na hora de enviar,
 * e com a mensagem dele.
 *
 * Espera a pessoa começar: num formulário recém-escolhido, em que tudo está em
 * branco, o `*` dos rótulos já diz o que é obrigatório. No OAuth 2.0 aparece
 * sempre, porque explica o botão "Obter token" desligado.
 */
export function AvisoDeFaltantes({ auth, secao }: { auth: Auth; secao?: SecaoDeAuth }) {
  const t = useTextos()
  const faltando = camposFaltando(auth).filter((c) => secao === undefined || c.secao === secao)
  if (faltando.length === 0) return null
  if (auth.type !== 'oauth2' && !comecouAPreencher(auth)) return null
  return (
    <p className="text-muted-foreground flex items-start gap-1.5 text-xs">
      <AlertTriangle className="text-status-warn mt-px size-3.5 shrink-0" />
      <span>{t.auth.formulario.faltaPreencher(faltando.map((c) => c.rotulo).join(', '))}</span>
    </p>
  )
}

function Grade({
  campos,
  auth,
  idPrefix,
  gravar,
  desligado,
}: {
  campos: CampoDeAuth[]
  auth: Auth
  idPrefix: string
  gravar: (campo: CampoDeAuth, valor: string | boolean) => void
  /** A configuração não se edita aqui (`ContextoDeAuth.somenteLeitura`). */
  desligado?: boolean
}) {
  return (
    <div className="grid gap-3 sm:grid-cols-2">
      {campos.map((campo) => (
        <div
          key={campo.key}
          className={cn(
            'grid content-start gap-2',
            (campo.tipo === 'textoLongo' || campo.tipo === 'caixa') && 'sm:col-span-2',
          )}
        >
          <Campo
            campo={campo}
            auth={auth}
            id={`${idPrefix}-${campo.key}`}
            obrigatorio={campoObrigatorio(auth, campo)}
            onChange={(v) => gravar(campo, v)}
            desligado={desligado}
          />
        </div>
      ))}
    </div>
  )
}

interface CampoProps {
  campo: CampoDeAuth
  auth: Auth
  id: string
  obrigatorio: boolean
  onChange: (valor: string | boolean) => void
  /**
   * O campo está num fieldset desligado. Os controles nativos já obedecem a
   * ele; o seletor do Radix precisa ouvir isso dele mesmo (ver o `Select`).
   */
  desligado?: boolean
}

/** Um campo da tabela, no controle que o tipo dele pede. */
function Campo({ campo, auth, id, obrigatorio, onChange, desligado = false }: CampoProps) {
  const idAjuda = campo.ajuda ? `${id}-ajuda` : undefined
  const ajuda = campo.ajuda ? (
    <p id={idAjuda} className="text-muted-foreground text-xs">
      {campo.ajuda}
    </p>
  ) : null

  if (campo.tipo === 'caixa') {
    return (
      <>
        <div className="flex items-center gap-2">
          <Switch
            id={id}
            checked={authParam(auth, campo.key) === 'true' || (campo.padrao === 'true' && authParam(auth, campo.key) === '')}
            onCheckedChange={(v) => onChange(v)}
            aria-describedby={idAjuda}
          />
          <Label htmlFor={id} className="font-normal">
            {campo.rotulo}
          </Label>
        </div>
        {ajuda}
      </>
    )
  }

  const rotulo = (
    <Label htmlFor={id}>
      {campo.rotulo}
      {/* Uma seleção sempre tem valor: a marca ali só faria barulho. */}
      {obrigatorio && campo.tipo !== 'selecao' && (
        <span className="text-muted-foreground font-normal" aria-hidden>
          {' '}
          *
        </span>
      )}
    </Label>
  )

  if (campo.tipo === 'selecao') {
    const valor = valorDoCampo(auth, campo)
    const opcoes = campo.opcoes ?? []
    return (
      <>
        {rotulo}
        {/* O gatilho do Radix abre a lista no pointerdown olhando só o
            `disabled` dele, e se um botão desligado pelo fieldset recebe esse
            evento varia de navegador: o fieldset sozinho não basta. */}
        <Select value={valor} onValueChange={onChange} disabled={desligado}>
          <SelectTrigger id={id} className="w-full" aria-describedby={idAjuda}>
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            {opcoes.map((o) => (
              <SelectItem key={o.valor} value={o.valor}>
                {o.rotulo}
              </SelectItem>
            ))}
            {/* Um valor importado que não está na lista: sem a opção, o
                seletor ficaria em branco e nem daria para ver qual é. */}
            {valor && !opcoes.some((o) => o.valor === valor) && (
              <SelectItem value={valor}>{valor}</SelectItem>
            )}
          </SelectContent>
        </Select>
        {ajuda}
      </>
    )
  }

  if (campo.tipo === 'textoLongo') {
    return (
      <>
        {rotulo}
        <TextoLongo campo={campo} id={id} valor={authParam(auth, campo.key)} onChange={onChange} />
        {ajuda}
      </>
    )
  }

  if (campo.tipo === 'prefixo') {
    return <Prefixo campo={campo} id={id} valor={authParam(auth, campo.key)} onChange={onChange} />
  }

  const valor = authParam(auth, campo.key)
  const placeholder = campo.placeholder ?? campo.padrao
  return (
    <>
      {rotulo}
      {campo.tipo === 'segredo' ? (
        <Segredo
          id={id}
          valor={valor}
          placeholder={placeholder}
          onChange={onChange}
          obrigatorio={obrigatorio}
          idAjuda={idAjuda}
        />
      ) : (
        <VarInput
          id={id}
          value={valor}
          onChange={onChange}
          placeholder={placeholder}
          aria-required={obrigatorio || undefined}
          aria-describedby={idAjuda}
          className="font-mono text-xs"
        />
      )}
      {ajuda}
    </>
  )
}

/**
 * Um campo de credencial: mascarado, com o botão de revelar ao lado. Revelar
 * vale só para este campo e até ele sair da tela — ao voltar, está mascarado
 * de novo.
 */
export function Segredo({
  id,
  valor,
  onChange,
  placeholder,
  obrigatorio,
  idAjuda,
}: {
  id: string
  valor: string
  onChange: (valor: string) => void
  placeholder?: string
  obrigatorio?: boolean
  idAjuda?: string
}) {
  const t = useTextos()
  const [revelado, setRevelado] = useState(false)
  return (
    <div className="flex items-center gap-1">
      <VarInput
        id={id}
        type={revelado ? 'text' : 'password'}
        value={valor}
        onChange={onChange}
        placeholder={placeholder}
        // Sem isto o navegador oferece guardar a "senha" de cada token.
        autoComplete="off"
        aria-required={obrigatorio || undefined}
        aria-describedby={idAjuda}
        className="flex-1 font-mono text-xs"
      />
      <Button
        type="button"
        variant="ghost"
        size="icon-sm"
        aria-label={revelado ? t.comum.acoes.ocultarValor : t.comum.acoes.mostrarValor}
        title={revelado ? t.comum.acoes.ocultarValor : t.comum.acoes.mostrarValor}
        aria-pressed={revelado}
        aria-controls={id}
        onClick={() => setRevelado((v) => !v)}
      >
        {revelado ? <EyeOff /> : <Eye />}
      </Button>
    </div>
  )
}

/**
 * Várias linhas: payload e claims em JSON, chave PEM. A chave nasce escondida
 * — um input de senha não serve, porque descarta as quebras de linha que o PEM
 * exige —, e no lugar dela aparece só que há uma chave e quantas linhas tem.
 */
function TextoLongo({
  campo,
  id,
  valor,
  onChange,
}: {
  campo: CampoDeAuth
  id: string
  valor: string
  onChange: (valor: string) => void
}) {
  const t = useTextos()
  const [revelado, setRevelado] = useState(false)
  const escondido = campo.secreto && valor !== '' && !revelado

  if (escondido) {
    const linhas = valor.split('\n').length
    return (
      <div className="bg-muted/40 flex items-center justify-between gap-2 rounded-md border px-3 py-2">
        <span id={id} className="text-muted-foreground text-xs">
          {t.auth.formulario.chaveEscondida(t.comum.contagens.linhas(linhas))}
        </span>
        <Button type="button" variant="outline" size="xs" onClick={() => setRevelado(true)}>
          <Eye /> {t.comum.acoes.mostrar}
        </Button>
      </div>
    )
  }

  return (
    <div className="flex flex-col gap-1">
      <CodeEditor
        id={id}
        value={valor}
        onChange={onChange}
        language={campo.linguagem ?? 'plain'}
        placeholder={campo.placeholder}
        suggestVars
        className="h-28"
      />
      {campo.secreto && valor !== '' && (
        <Button
          type="button"
          variant="ghost"
          size="xs"
          className="w-fit"
          onClick={() => setRevelado(false)}
        >
          <EyeOff /> {t.auth.formulario.esconder}
        </Button>
      )}
    </div>
  )
}

/**
 * O prefixo do header Authorization em OAuth 2.0 e JWT. São três estados, e
 * não dois: vazio é o padrão do servidor (Bearer), escrito é o escrito, e "sem
 * prefixo" manda o token puro. O terceiro é gravado como um espaço
 * (`SEM_PREFIXO`), que o campo mostra vazio e nunca apara.
 */
function Prefixo({
  campo,
  id,
  valor,
  onChange,
}: {
  campo: CampoDeAuth
  id: string
  valor: string
  onChange: (valor: string) => void
}) {
  const t = useTextos()
  const puro = ehSemPrefixo(valor)
  const idSwitch = useId()
  return (
    <>
      <Label htmlFor={id}>{campo.rotulo}</Label>
      <VarInput
        id={id}
        value={puro ? '' : valor}
        onChange={onChange}
        disabled={puro}
        placeholder={puro ? t.auth.formulario.prefixoNenhum : campo.padrao}
        className="font-mono text-xs"
        aria-describedby={`${id}-modo`}
      />
      <div className="flex items-center gap-2">
        <Switch
          id={idSwitch}
          checked={puro}
          onCheckedChange={(v) => onChange(v ? SEM_PREFIXO : '')}
        />
        <Label htmlFor={idSwitch} className="text-xs font-normal">
          {t.auth.formulario.semPrefixo}
        </Label>
      </div>
      <p id={`${id}-modo`} className="text-muted-foreground font-mono text-xs">
        {puro
          ? t.auth.formulario.tokenPuro
          : t.auth.formulario.prefixoPadrao(valor.trim() || campo.padrao || 'Bearer')}
      </p>
    </>
  )
}
