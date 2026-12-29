// Apoio dos testes de unidade: caminhos do pacote e o executável do "resqui
// de mentira".

import { chmod, mkdir, mkdtemp, writeFile } from 'node:fs/promises';
import * as os from 'node:os';
import * as path from 'node:path';
import { pathToFileURL } from 'node:url';

/** Raiz do pacote da extensão (vscode/), a partir de out/test/unit. */
export const RAIZ = path.resolve(__dirname, '..', '..', '..');

/** Script do dublê do servidor. */
export const DUBLE = path.join(RAIZ, 'fixtures', 'resqui-falso.mjs');

/**
 * criarResquiFalso escreve um executável que roda o dublê com este mesmo
 * Node. O diretório tem espaço no nome de propósito: o processo é iniciado
 * sem shell, e um caminho com espaço é o caso que quebraria uma linha de
 * comando montada como texto.
 */
export async function criarResquiFalso(): Promise<{ dir: string; binario: string }> {
  const base = await mkdtemp(path.join(os.tmpdir(), 'rq-ext-'));
  const dir = path.join(base, 'com espaço');
  await mkdir(dir, { recursive: true });
  const binario = path.join(dir, 'resqui');
  await writeFile(binario, `#!${process.execPath}\nimport(${JSON.stringify(pathToFileURL(DUBLE).href)});\n`);
  await chmod(binario, 0o755);
  return { dir: base, binario };
}

/** esperarAte consulta a condição até ela valer ou o prazo acabar. */
export async function esperarAte(condicao: () => boolean | Promise<boolean>, prazoMs = 5000): Promise<void> {
  const fim = Date.now() + prazoMs;
  while (Date.now() < fim) {
    if (await condicao()) return;
    await new Promise((r) => setTimeout(r, 25));
  }
  throw new Error(`esperar condição: prazo de ${prazoMs} ms esgotado`);
}

/** vivo diz se o processo ainda existe. */
export function vivo(pid: number): boolean {
  try {
    process.kill(pid, 0);
    return true;
  } catch {
    return false;
  }
}
