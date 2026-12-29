// Decisão pura sobre subir o servidor resqui automaticamente ao ativar a
// extensão do VS Code, para que clientes MCP enxerguem o workspace sem precisar
// abrir a aba antes.

/** Modo configurado em `resqui.autoStart`. */
export type ModoAutoStart = 'always' | 'whenUsed' | 'never';

/** Dados usados para decidir se o servidor deve subir na ativação. */
export interface ContextoAutoStart {
  modo: ModoAutoStart;
  temWorkspace: boolean;
  bancoExiste: boolean;
  portaSalva: number;
}

/**
 * normalizarModoAutoStart valida o valor lido da configuração; valores
 * desconhecidos caem em `always` (padrão).
 */
export function normalizarModoAutoStart(valor: unknown): ModoAutoStart {
  if (valor === 'always' || valor === 'whenUsed' || valor === 'never') {
    return valor;
  }
  return 'always';
}

function portaValida(porta: number): boolean {
  return Number.isInteger(porta) && porta > 0 && porta < 65536;
}

/**
 * deveAutoIniciar diz se a extensão deve subir o servidor em segundo plano
 * durante a ativação. Sem pasta de workspace aberta, nunca sobe sozinho.
 */
export function deveAutoIniciar(ctx: ContextoAutoStart): boolean {
  if (!ctx.temWorkspace || ctx.modo === 'never') return false;
  if (ctx.modo === 'always') return true;
  return ctx.bancoExiste || portaValida(ctx.portaSalva);
}
