import { post, request } from './api.ts'

export interface MCPClientStatus {
  id: string
  name: string
  configPath: string
  detected: boolean
  configured: boolean
  readOnly: boolean
  outdated: boolean
  parseError?: string
}

export interface MCPRunningInstance {
  id: string
  kind: string
  workspaces?: string[]
  current?: boolean
}

export interface MCPSetupStatus {
  available: boolean
  managed: boolean
  command: string
  args: string[]
  readOnlyArgs: string[]
  clients: MCPClientStatus[]
  runningInstances?: MCPRunningInstance[]
}

/** Monta o snippet JSON padrão para colar manualmente em qualquer cliente MCP. */
export function montarSnippetMCP(command: string, args: string[]): string {
  return JSON.stringify(
    {
      mcpServers: {
        resqui: {
          command,
          args,
        },
      },
    },
    null,
    2,
  )
}

/** Cliente das rotas de configuração automática de MCP (/api/mcp/clients*). */
export const apiMCP = {
  list: (signal?: AbortSignal) => request<MCPSetupStatus>('/mcp/clients', { signal }),
  install: (id: string, readOnly: boolean) =>
    post<MCPSetupStatus>(`/mcp/clients/${encodeURIComponent(id)}`, { readOnly }),
  uninstall: (id: string) =>
    request<MCPSetupStatus>(`/mcp/clients/${encodeURIComponent(id)}`, { method: 'DELETE' }),
}
