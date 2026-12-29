import type { ComponentType } from 'react'
import type { Textos } from '@/i18n'
import type { AuthHerdada } from '@/lib/auth-fields'
import type { Auth, AuthType } from '@/lib/types'

/**
 * O que o editor sabe do lugar onde está, e que os formulários de alguns tipos
 * precisam: de onde vem a autenticação herdada e em que contexto o OAuth 2.0
 * resolve as variáveis para pedir o token.
 */
export interface ContextoDeAuth {
  /**
   * Quem define a autenticação que "herdar" vai usar. `undefined`: quem montou
   * o editor não sabe (o texto fica genérico); `null`: ninguém acima define, e
   * a requisição vai sem.
   */
  heranca?: AuthHerdada | null
  /** A coleção da requisição ou pasta em edição. */
  collectionId?: string
  /** O ambiente ativo, cujas variáveis entram na configuração do token. */
  environmentId?: string
  /**
   * A configuração veio de fora e não se edita aqui — a auth de uma coleção
   * sincronizada com um arquivo. Os campos ficam desligados; o que é da pessoa
   * continua ligado: o token do OAuth 2.0 (obter, remover), sem o qual uma
   * auth interativa herdada nunca daria para enviar.
   */
  somenteLeitura?: boolean
}

/** O que o formulário de um tipo de autenticação recebe do editor. */
export interface CamposDeAuthProps {
  auth: Auth
  /**
   * Recebe só os campos que mudaram; o editor os mescla na autenticação
   * inteira. Para os parâmetros que moram em `auth.params`, use `gravarCampo`
   * (lib/auth-fields.ts) ou `setAuthParam` (lib/auth-params.ts), que devolvem a
   * autenticação já com o mapa atualizado. A troca de tipo não passa por aqui:
   * é o editor que a faz, por `trocarTipoDeAuth`, limpando o que o tipo
   * anterior deixou.
   */
  onChange: (patch: Partial<Auth>) => void
  /**
   * Prefixo dos ids dos campos. O editor aparece em mais de um lugar ao mesmo
   * tempo — na requisição e, por cima dela, nas configurações da coleção ou no
   * diálogo da pasta —, e ids fixos se repetiriam no documento, desligando os
   * rótulos de um dos dois.
   */
  idPrefix: string
  contexto: ContextoDeAuth
}

/** Como os tipos se agrupam no seletor, quando houver mais de um grupo. */
export type GrupoDeAuth = 'basico' | 'assinatura' | 'oauth'

/** Um tipo de autenticação que o editor oferece. */
export interface TipoDeAuth {
  type: AuthType
  /**
   * O nome no seletor, lido do dicionário na hora de desenhar (`tipo.rotulo(t)`,
   * com o `t` de `useTextos`): a lista é constante de módulo, e um texto pronto
   * ficaria no idioma do carregamento.
   */
  rotulo: (t: Textos) => string
  grupo: GrupoDeAuth
  /** O formulário do tipo; ausente quando não há o que preencher. */
  Campos?: ComponentType<CamposDeAuthProps>
}
