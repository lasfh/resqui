import { CamposDaTabela } from '@/components/auth/campos'
import { InheritFields } from '@/components/auth/inherit'
import { OAuth2Fields } from '@/components/auth/oauth2'
import type { GrupoDeAuth, TipoDeAuth } from '@/components/auth/types'
import type { Textos } from '@/i18n'
import { rotulosDosTipos } from '@/lib/auth-fields'
import type { AuthType } from '@/lib/types'

/** O nome do tipo no idioma de `t`, lido na hora de desenhar. */
const rotuloDe =
  (type: AuthType) =>
  (t: Textos): string =>
    rotulosDosTipos(t)[type]

/** Um tipo cujos campos vêm inteiros da tabela de lib/auth-fields.ts. */
const daTabela = (type: AuthType, grupo: GrupoDeAuth): TipoDeAuth => ({
  type,
  rotulo: rotuloDe(type),
  grupo,
  Campos: CamposDaTabela,
})

/**
 * Os tipos de autenticação que o editor oferece, na ordem do seletor.
 *
 * Os campos de quase todos vêm da tabela de lib/auth-fields.ts, desenhada pelo
 * formulário genérico: um tipo novo é uma entrada lá e uma linha aqui. Só o
 * OAuth 2.0 tem formulário próprio, por causa do bloco do token. Um tipo que o
 * modelo conhece e esta lista não tem continua editável na troca de tipo — o
 * editor o mostra pelo nome, sem formulário.
 */
export const TIPOS_DE_AUTH: readonly TipoDeAuth[] = [
  { type: 'inherit', rotulo: rotuloDe('inherit'), grupo: 'basico', Campos: InheritFields },
  { type: 'none', rotulo: rotuloDe('none'), grupo: 'basico' },
  daTabela('bearer', 'basico'),
  daTabela('basic', 'basico'),
  daTabela('apikey', 'basico'),
  daTabela('digest', 'basico'),
  daTabela('ntlm', 'basico'),
  daTabela('jwt', 'assinatura'),
  daTabela('awsv4', 'assinatura'),
  daTabela('hawk', 'assinatura'),
  daTabela('edgegrid', 'assinatura'),
  daTabela('asap', 'assinatura'),
  daTabela('oauth1', 'oauth'),
  { type: 'oauth2', rotulo: rotuloDe('oauth2'), grupo: 'oauth', Campos: OAuth2Fields },
]

/**
 * O título de cada grupo no seletor, na ordem em que os grupos aparecem. Só é
 * desenhado quando a lista tem tipos de mais de um grupo. O título é uma
 * função do dicionário, e não o texto, para acompanhar a troca de idioma.
 */
export const GRUPOS_DE_AUTH: readonly { grupo: GrupoDeAuth; rotulo: (t: Textos) => string }[] = [
  { grupo: 'basico', rotulo: (t) => t.auth.grupos.basico },
  { grupo: 'assinatura', rotulo: (t) => t.auth.grupos.assinatura },
  { grupo: 'oauth', rotulo: (t) => t.auth.grupos.oauth },
]
