// Escolha do executável do Resqui: configuração explícita, cópia empacotada
// na extensão, PATH e aplicativo no macOS. Sempre devolve caminho absoluto,
// porque o processo é iniciado sem shell.

import * as fs from 'node:fs/promises';
import * as os from 'node:os';
import * as path from 'node:path';

/** De onde veio o binário escolhido (vai para o log, ajuda no suporte). */
export type OrigemDoBinario = 'configuracao' | 'extensao' | 'path' | 'aplicativo';

/** Binário escolhido. */
export interface BinarioEscolhido {
  caminho: string;
  origem: OrigemDoBinario;
}

/** Dados de que a escolha depende; injetáveis para o teste não depender da máquina. */
export interface AmbienteDaBusca {
  /** Valor de resqui.binaryPath (já lido só do escopo da máquina). */
  configurado: string;
  /** Diretório raiz da extensão instalada. */
  dirDaExtensao: string;
  /** Valor da variável PATH. */
  path: string;
  plataforma: NodeJS.Platform;
  /** Diretório pessoal, para expandir "~/" na configuração. */
  home?: string;
  /** Confere se o caminho é um arquivo executável; o padrão olha o disco. */
  executavel?: (caminho: string) => Promise<boolean>;
}

/** Erro de escolha: a configuração aponta para algo que não serve. */
export class ErroDoBinario extends Error {
  constructor(
    readonly motivo: 'relativo' | 'inexistente' | 'nenhum',
    readonly caminho: string,
  ) {
    super(
      motivo === 'relativo'
        ? `escolher binário do resqui: caminho configurado não é absoluto: ${caminho}`
        : motivo === 'inexistente'
          ? `escolher binário do resqui: arquivo configurado não existe ou não é executável: ${caminho}`
          : 'escolher binário do resqui: nenhum executável encontrado',
    );
    this.name = 'ErroDoBinario';
  }
}

/** Caminho do executável dentro do aplicativo do macOS. */
export const CAMINHO_DO_APLICATIVO_MAC = '/Applications/Resqui.app/Contents/MacOS/resqui';

/** nomeDoExecutavel acrescenta .exe no Windows, onde o processo é iniciado sem shell. */
export function nomeDoExecutavel(plataforma: NodeJS.Platform): string {
  return plataforma === 'win32' ? 'resqui.exe' : 'resqui';
}

/**
 * escolherBinario aplica a ordem de busca. Com a configuração preenchida ela
 * é a única fonte: cair silenciosamente para outro binário esconderia o erro
 * de quem configurou e rodaria uma versão diferente da que a pessoa pediu.
 */
export async function escolherBinario(amb: AmbienteDaBusca): Promise<BinarioEscolhido> {
  const executavel = amb.executavel ?? ehExecutavel;
  const modulo = amb.plataforma === 'win32' ? path.win32 : path.posix;

  const configurado = expandirHome(amb.configurado.trim(), amb.home ?? os.homedir(), modulo);
  if (configurado !== '') {
    if (!modulo.isAbsolute(configurado)) throw new ErroDoBinario('relativo', configurado);
    for (const tentativa of variantesWindows(configurado, amb.plataforma)) {
      if (await executavel(tentativa)) return { caminho: tentativa, origem: 'configuracao' };
    }
    throw new ErroDoBinario('inexistente', configurado);
  }

  const nome = nomeDoExecutavel(amb.plataforma);
  const empacotado = modulo.join(amb.dirDaExtensao, 'bin', nome);
  if (await executavel(empacotado)) return { caminho: empacotado, origem: 'extensao' };

  // Entrada relativa no PATH ("." ou vazia) é ignorada: ela faria o binário
  // depender do diretório corrente, que pode ser o de um repositório qualquer.
  const separador = amb.plataforma === 'win32' ? ';' : ':';
  for (const dir of amb.path.split(separador)) {
    const limpo = amb.plataforma === 'win32' ? dir.replace(/^"(.*)"$/, '$1') : dir;
    if (limpo === '' || !modulo.isAbsolute(limpo)) continue;
    const candidato = modulo.join(limpo, nome);
    if (await executavel(candidato)) return { caminho: candidato, origem: 'path' };
  }

  if (amb.plataforma === 'darwin' && (await executavel(CAMINHO_DO_APLICATIVO_MAC))) {
    return { caminho: CAMINHO_DO_APLICATIVO_MAC, origem: 'aplicativo' };
  }
  throw new ErroDoBinario('nenhum', '');
}

// No Windows o spawn sem shell só executa .exe; quem configura "C:\\x\\resqui"
// esperando que o sistema complete a extensão recebe a ajuda aqui.
function variantesWindows(caminho: string, plataforma: NodeJS.Platform): string[] {
  if (plataforma !== 'win32' || /\.exe$/i.test(caminho)) return [caminho];
  return [caminho + '.exe', caminho];
}

function expandirHome(caminho: string, home: string, modulo: typeof path.posix): string {
  if (caminho === '~') return home;
  if (caminho.startsWith('~/') || caminho.startsWith('~\\')) return modulo.join(home, caminho.slice(2));
  return caminho;
}

/** ehExecutavel confere no disco: arquivo comum e, fora do Windows, com permissão de execução. */
export async function ehExecutavel(caminho: string): Promise<boolean> {
  try {
    const info = await fs.stat(caminho);
    if (!info.isFile()) return false;
    if (process.platform !== 'win32') await fs.access(caminho, fs.constants.X_OK);
    return true;
  } catch {
    return false;
  }
}
