import { useMemo } from 'react'
import { GRUPOS_DE_AUTH, TIPOS_DE_AUTH } from '@/components/auth/registry'
import type { ContextoDeAuth, TipoDeAuth } from '@/components/auth/types'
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
import { useTextos, type Textos } from '@/i18n'
import { parametrosSemCampo, trocarTipoDeAuth, type AuthHerdada } from '@/lib/auth-fields'
import type { Auth, AuthType } from '@/lib/types'

interface AuthEditorProps {
  auth: Auth
  onChange: (auth: Auth) => void
  /** A coleção não pode herdar de si mesma. */
  allowInherit?: boolean
  /**
   * Prefixo dos ids dos campos, para dois editores na mesma tela não
   * repetirem id — o da requisição e o das configurações da coleção ou da
   * pasta, que abrem por cima dele.
   */
  idPrefix?: string
  /**
   * Quem define a autenticação que "herdar" vai usar, para o editor dizer
   * "herdando da pasta Admin: Bearer token". Calcule com `resolverHeranca`
   * (lib/auth-fields.ts) a partir das pastas acima e da coleção. Ausente, o
   * texto é genérico; `null`, ninguém acima define e a requisição vai sem.
   */
  heranca?: AuthHerdada | null
  /** A coleção em que as `{{variáveis}}` do OAuth 2.0 são resolvidas ao pedir token. */
  collectionId?: string
  /** O ambiente ativo, pela mesma razão. */
  environmentId?: string
  /**
   * A configuração não se edita aqui (a auth de uma coleção sincronizada com
   * um arquivo): o tipo e os campos ficam desligados, e o token do OAuth 2.0
   * continua ao alcance — é da pessoa (`ContextoDeAuth.somenteLeitura`).
   */
  somenteLeitura?: boolean
}

/**
 * Editor de autenticação: o seletor de tipo e, embaixo, o formulário do tipo
 * escolhido.
 *
 * Não conhece tipo nenhum. Quais existem estão em components/auth/registry.ts;
 * os campos de cada um, em lib/auth-fields.ts. Aqui só se escolhe o tipo — e a
 * troca limpa o que o anterior deixou, para nenhum segredo ficar guardado sem
 * aparecer — e se entrega ao formulário a autenticação, o prefixo dos ids e o
 * contexto.
 */
export function AuthEditor({
  auth,
  onChange,
  allowInherit = true,
  idPrefix = 'auth',
  heranca,
  collectionId,
  environmentId,
  somenteLeitura = false,
}: AuthEditorProps) {
  const t = useTextos()
  const tipos = allowInherit ? TIPOS_DE_AUTH : TIPOS_DE_AUTH.filter((tipo) => tipo.type !== 'inherit')
  const atual = TIPOS_DE_AUTH.find((tipo) => tipo.type === auth.type)
  const Campos = atual?.Campos
  const contexto = useMemo<ContextoDeAuth>(
    () => ({ heranca, collectionId, environmentId, somenteLeitura }),
    [heranca, collectionId, environmentId, somenteLeitura],
  )
  const semCampo = parametrosSemCampo(auth)

  const set = (patch: Partial<Auth>) => onChange({ ...auth, ...patch })

  const grupos = GRUPOS_DE_AUTH.map(({ grupo, rotulo }) => ({
    grupo,
    rotulo: rotulo(t),
    tipos: tipos.filter((tipo) => tipo.grupo === grupo),
  })).filter((g) => g.tipos.length > 0)

  return (
    <div className="flex flex-col gap-4">
      <fieldset disabled={somenteLeitura} className="grid max-w-xs min-w-0 gap-2 disabled:opacity-60">
        <Label htmlFor={`${idPrefix}-type`}>{t.comum.campos.tipo}</Label>
        {/* Desligado também no Radix, e não só pelo fieldset: o gatilho abre
            a lista no pointerdown olhando só o `disabled` dele, e se um botão
            desligado pelo fieldset recebe esse evento varia de navegador. */}
        <Select
          value={auth.type}
          onValueChange={(v) => onChange(trocarTipoDeAuth(auth, v as AuthType))}
          disabled={somenteLeitura}
        >
          <SelectTrigger id={`${idPrefix}-type`} className="w-full">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            {grupos.length > 1
              ? grupos.map((g) => (
                  <SelectGroup key={g.grupo}>
                    <SelectLabel>{g.rotulo}</SelectLabel>
                    {g.tipos.map((tipo) => opcao(tipo, t))}
                  </SelectGroup>
                ))
              : tipos.map((tipo) => opcao(tipo, t))}
            {/* Um tipo que veio de fora e ainda não tem formulário aqui: sem a
                opção, o seletor ficaria em branco e nem daria para ver qual é. */}
            {!atual && auth.type && <SelectItem value={auth.type}>{auth.type}</SelectItem>}
          </SelectContent>
        </Select>
      </fieldset>

      {Campos && <Campos auth={auth} onChange={set} idPrefix={idPrefix} contexto={contexto} />}

      {/* Na coleção não há de quem herdar: a frase falaria de uma pasta que não existe. */}
      {auth.type === 'none' && allowInherit && (
        <p className="text-muted-foreground text-sm">{t.auth.editor.semAutenticacao}</p>
      )}

      {!atual && (
        <p className="text-muted-foreground text-sm">{t.auth.editor.tipoSemFormulario}</p>
      )}

      {atual && semCampo.length > 0 && (
        <p className="text-muted-foreground max-w-xl text-xs">
          {t.auth.editor.parametrosSemCampo(
            semCampo.length,
            <span className="font-mono">{semCampo.join(', ')}</span>,
          )}
        </p>
      )}
    </div>
  )
}

function opcao(tipo: TipoDeAuth, t: Textos) {
  return (
    <SelectItem key={tipo.type} value={tipo.type}>
      {tipo.rotulo(t)}
    </SelectItem>
  )
}
