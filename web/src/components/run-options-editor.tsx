import { RotateCcw } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { Switch } from '@/components/ui/switch'
import { useTextos, type Textos } from '@/i18n'
import {
  DEFAULT_RUN_OPTIONS,
  HTTP_VERSIONS,
  type HttpVersion,
  type RequestOptions,
  type RunOptions,
} from '@/lib/types'

/**
 * O nome de cada versão no seletor. Só "Automática" é palavra; as outras são o
 * nome do protocolo, igual em toda língua. A tabela guarda funções, e não o
 * texto, para acompanhar a troca de idioma.
 */
const ROTULO_DA_VERSAO: Record<HttpVersion, (t: Textos) => string> = {
  auto: (t) => t.requisicao.opcoes.versaoAutomatica,
  'http1.1': () => 'HTTP/1.1',
  http2: () => 'HTTP/2',
  http3: () => 'HTTP/3',
}

interface RunOptionsEditorProps {
  /**
   * Valores desta camada. Na coleção vem completo; numa requisição vem parcial,
   * e o que falta é herdado de `effective`.
   */
  value: RequestOptions
  /** Valores em vigor onde `value` não define nada. */
  effective: RunOptions
  /** Recebe só os campos alterados; `undefined` num campo significa herdar. */
  onChange: (patch: RequestOptions) => void
  /** Liga o herdar por campo. Desligado, a camada é a de origem dos valores. */
  allowInherit?: boolean
  /** Prefixo dos ids, para não colidir quando as duas camadas estão na tela. */
  idPrefix?: string
}

/**
 * Editor das opções de execução, usado nas duas camadas: as da coleção e a
 * sobrescrita de uma requisição. Todo controle mostra sempre o valor em vigor —
 * mexer nele sobrescreve, e o botão "Herdar" desfaz.
 */
export function RunOptionsEditor({
  value,
  effective,
  onChange,
  allowInherit = false,
  idPrefix = 'run',
}: RunOptionsEditorProps) {
  const t = useTextos()
  const o = t.requisicao.opcoes
  return (
    <div className="flex flex-col gap-3">
      <Row
        label={o.versaoHttp}
        hint={o.versaoHttpDica}
        htmlFor={`${idPrefix}-http-version`}
        allowInherit={allowInherit}
        overridden={value.httpVersion !== undefined}
        onInherit={() => onChange({ httpVersion: undefined })}
      >
        <Select
          value={value.httpVersion ?? effective.httpVersion}
          onValueChange={(v) => onChange({ httpVersion: v as HttpVersion })}
        >
          <SelectTrigger id={`${idPrefix}-http-version`} size="sm" className="w-40">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            {HTTP_VERSIONS.map((v) => (
              <SelectItem key={v} value={v}>
                {ROTULO_DA_VERSAO[v](t)}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      </Row>

      <Row
        label={o.tempoLimite}
        hint={o.tempoLimiteDica}
        htmlFor={`${idPrefix}-timeout`}
        allowInherit={allowInherit}
        overridden={value.timeoutSeconds !== undefined}
        onInherit={() => onChange({ timeoutSeconds: undefined })}
      >
        <Input
          id={`${idPrefix}-timeout`}
          type="number"
          min={1}
          max={600}
          value={value.timeoutSeconds ?? (allowInherit ? '' : effective.timeoutSeconds)}
          placeholder={allowInherit ? String(effective.timeoutSeconds) : undefined}
          onChange={(e) => {
            const raw = e.target.value
            if (raw === '' && allowInherit) return onChange({ timeoutSeconds: undefined })
            const parsed = Number(raw) || DEFAULT_RUN_OPTIONS.timeoutSeconds
            // Inteiro: o servidor recusa uma fração, e a recusa derrubaria o
            // Salvar e a gravação da bancada inteira (tests/request/tempo-limite).
            onChange({ timeoutSeconds: Math.min(600, Math.max(1, Math.round(parsed))) })
          }}
          className="h-8 w-24"
        />
      </Row>

      <Row
        label={o.seguirRedirecionamentos}
        hint={o.seguirRedirecionamentosDica}
        allowInherit={allowInherit}
        overridden={value.followRedirects !== undefined}
        onInherit={() => onChange({ followRedirects: undefined })}
      >
        <Switch
          checked={value.followRedirects ?? effective.followRedirects}
          onCheckedChange={(followRedirects) => onChange({ followRedirects })}
          aria-label={o.seguirRedirecionamentos}
        />
      </Row>

      <Row
        label={o.guardarCookies}
        hint={o.guardarCookiesDica}
        allowInherit={allowInherit}
        overridden={value.cookieJar !== undefined}
        onInherit={() => onChange({ cookieJar: undefined })}
      >
        <Switch
          checked={value.cookieJar ?? effective.cookieJar}
          onCheckedChange={(cookieJar) => onChange({ cookieJar })}
          aria-label={o.guardarCookies}
        />
      </Row>

      <Row
        label={o.ignorarTls}
        hint={o.ignorarTlsDica}
        allowInherit={allowInherit}
        overridden={value.skipTlsVerify !== undefined}
        onInherit={() => onChange({ skipTlsVerify: undefined })}
      >
        <Switch
          checked={value.skipTlsVerify ?? effective.skipTlsVerify}
          onCheckedChange={(skipTlsVerify) => onChange({ skipTlsVerify })}
          aria-label={o.ignorarTls}
        />
      </Row>

      <Row
        label={o.validarContrato}
        hint={o.validarContratoDica}
        allowInherit={allowInherit}
        overridden={value.skipContractValidation !== undefined}
        onInherit={() => onChange({ skipContractValidation: undefined })}
      >
        <Switch
          checked={!(value.skipContractValidation ?? Boolean(effective.skipContractValidation))}
          onCheckedChange={(validar) => onChange({ skipContractValidation: !validar })}
          aria-label={o.validarContrato}
        />
      </Row>

      <Row
        label={o.ignorarProxy}
        hint={o.ignorarProxyDica}
        allowInherit={allowInherit}
        overridden={value.disableProxy !== undefined}
        onInherit={() => onChange({ disableProxy: undefined })}
      >
        <Switch
          checked={value.disableProxy ?? Boolean(effective.disableProxy)}
          onCheckedChange={(disableProxy) => onChange({ disableProxy })}
          aria-label={o.ignorarProxy}
        />
      </Row>

      <Row
        label={o.proxyUrl}
        hint={o.proxyUrlDica}
        htmlFor={`${idPrefix}-proxy-url`}
        allowInherit={allowInherit}
        overridden={value.proxyUrl !== undefined}
        onInherit={() => onChange({ proxyUrl: undefined })}
      >
        <Input
          id={`${idPrefix}-proxy-url`}
          value={value.proxyUrl ?? (allowInherit ? '' : (effective.proxyUrl ?? ''))}
          placeholder={allowInherit ? (effective.proxyUrl || o.proxyUrlPlaceholder) : o.proxyUrlPlaceholder}
          onChange={(e) => {
            const raw = e.target.value
            if (raw === '' && allowInherit) return onChange({ proxyUrl: undefined })
            onChange({ proxyUrl: raw })
          }}
          className="h-8 w-52 font-mono text-xs"
        />
      </Row>
    </div>
  )
}

function Row({
  label,
  hint,
  htmlFor,
  allowInherit,
  overridden,
  onInherit,
  children,
}: {
  label: string
  hint: string
  htmlFor?: string
  allowInherit: boolean
  overridden: boolean
  onInherit: () => void
  children: React.ReactNode
}) {
  const t = useTextos()
  return (
    <div className="flex items-start justify-between gap-4 rounded-lg border p-3">
      <div className="grid gap-1">
        {htmlFor ? (
          <Label htmlFor={htmlFor} className="text-sm font-medium">
            {label}
          </Label>
        ) : (
          <span className="text-sm font-medium">{label}</span>
        )}
        <span className="text-muted-foreground text-xs">{hint}</span>
      </div>
      <div className="flex shrink-0 items-center gap-2">
        {allowInherit &&
          (overridden ? (
            <Button
              variant="ghost"
              size="xs"
              className="text-muted-foreground"
              onClick={onInherit}
              title={t.requisicao.opcoes.herdarDica}
            >
              <RotateCcw /> {t.requisicao.opcoes.herdar}
            </Button>
          ) : (
            <span className="text-muted-foreground text-xs">{t.comum.estados.herdado}</span>
          ))}
        {children}
      </div>
    </div>
  )
}
