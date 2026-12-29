import { CamposDaTabela } from '@/components/auth/campos'
import type { CamposDeAuthProps } from '@/components/auth/types'

/**
 * Bearer: um token, enviado no header Authorization. Os campos vêm da tabela
 * de lib/auth-fields.ts; o arquivo continua existindo para quem já importava
 * daqui.
 */
export function BearerFields(props: CamposDeAuthProps) {
  return <CamposDaTabela {...props} />
}
