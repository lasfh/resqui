import type { ComponentType } from 'react'
import { AISettings } from '@/components/settings/ai-settings'
import {
  GlobaisDoWorkspace,
  ScriptsDaColecaoAtiva,
} from '@/components/settings/abas-do-workspace'
import { CollectionSettings } from '@/components/settings/collection-settings'
import { EnvironmentSettings } from '@/components/settings/environment-settings'
import { ExecutionSettings } from '@/components/settings/execution-settings'
import { GeneralSettings } from '@/components/settings/general-settings'
import { MCPSettings } from '@/components/settings/mcp-settings'
import { MockSettings } from '@/components/settings/mock-settings'
import type { Textos } from '@/i18n'

/** Uma aba do diálogo de configurações. */
export interface AbaDeConfiguracao {
  /** Valor da aba, único na lista. */
  id: string
  /**
   * O texto do gatilho, no idioma de `t`. É função, e não texto, porque esta
   * lista é avaliada uma vez, ao carregar o módulo, e o rótulo tem de
   * acompanhar a troca de idioma: o diálogo a chama com o `useTextos()` dele.
   */
  rotulo: (t: Textos) => string
  /**
   * O conteúdo, sem propriedades: cada aba busca no workspace o que edita, e é
   * dona do próprio rascunho e da própria gravação. Assim o diálogo não precisa
   * saber o que cada aba faz para hospedá-la.
   */
  Conteudo: ComponentType
  /**
   * A aba guarda um rascunho da coleção ativa, e é remontada quando a coleção
   * troca — senão o rascunho de uma seria gravado na outra. Abas que não são
   * de coleção nenhuma, como a das variáveis globais, deixam isto de fora.
   */
  porColecao?: boolean
}

/**
 * As abas do diálogo de configurações, na ordem em que aparecem. A primeira é
 * a que abre.
 *
 * Uma aba nova é um arquivo em components/settings/ e uma linha aqui: o
 * diálogo (settings-dialog.tsx) desenha o que estiver nesta lista, e não muda.
 */
export const ABAS_DE_CONFIGURACAO: readonly AbaDeConfiguracao[] = [
  { id: 'general', rotulo: (t) => t.comum.preferencias.abaGeral, Conteudo: GeneralSettings },
  {
    id: 'collection',
    rotulo: (t) => t.comum.termos.colecao,
    Conteudo: CollectionSettings,
    porColecao: true,
  },
  { id: 'environments', rotulo: (t) => t.comum.termos.ambientes, Conteudo: EnvironmentSettings },
  {
    id: 'execution',
    rotulo: (t) => t.configuracoes.abas.execucao,
    Conteudo: ExecutionSettings,
    porColecao: true,
  },
  {
    id: 'scripts',
    rotulo: (t) => t.configuracoes.abas.scripts,
    Conteudo: ScriptsDaColecaoAtiva,
    porColecao: true,
  },
  { id: 'globals', rotulo: (t) => t.configuracoes.abas.globais, Conteudo: GlobaisDoWorkspace },
  { id: 'mock', rotulo: (t) => t.configuracoes.abas.mock, Conteudo: MockSettings },
  // Da aplicação, e não da coleção: a mesma credencial e o mesmo modelo para todas.
  { id: 'ai', rotulo: (t) => t.configuracoes.abas.ia, Conteudo: AISettings },
  { id: 'mcp', rotulo: (t) => t.configuracoes.abas.mcp, Conteudo: MCPSettings },
]
