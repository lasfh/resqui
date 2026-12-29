import { CamposDaTabela } from '@/components/auth/campos'
import type { CamposDeAuthProps } from '@/components/auth/types'

/**
 * API key: um par nome e valor, enviado num header ou na query string. Os
 * campos vêm da tabela de lib/auth-fields.ts; o arquivo continua existindo
 * para quem já importava daqui.
 */
export function ApiKeyFields(props: CamposDeAuthProps) {
  return <CamposDaTabela {...props} />
}
