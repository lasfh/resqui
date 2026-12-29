import { CamposDaTabela } from '@/components/auth/campos'
import type { CamposDeAuthProps } from '@/components/auth/types'

/**
 * Basic: usuário e senha, enviados em base64 no header Authorization. Os
 * campos vêm da tabela de lib/auth-fields.ts, como os de todos os tipos sem
 * lógica própria; o arquivo continua existindo para quem já importava daqui.
 */
export function BasicFields(props: CamposDeAuthProps) {
  return <CamposDaTabela {...props} />
}
