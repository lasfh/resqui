// Leitura e vigia de um documento de API usadas pelas coleções sincronizadas.
// A coleção segue só o que está salvo em disco, porque é dado persistido
// compartilhado com outras janelas e com o MCP.

import * as vscode from 'vscode';
import { arquivoComum, textoDoArquivo, type ConteudoLido, type EstadoNoDisco } from '../puro/leitura';
import { ErroDaApi, TETO_DO_DOCUMENTO } from '../puro/api';

/** lerSalvo lê o arquivo do disco, ignorando o editor; acima de 32 MiB, ErroDaApi 413. */
export async function lerSalvo(uri: vscode.Uri): Promise<string> {
  return (await lerSalvoComTamanho(uri)).texto;
}

/**
 * lerSalvoComTamanho devolve o texto e os bytes lidos para comparação com o stat
 * seguinte. Aceita apenas arquivo comum: como stat segue links simbólicos, um
 * link para /dev/zero tem tamanho 0 e burlaria o teto de 32 MiB.
 */
export async function lerSalvoComTamanho(uri: vscode.Uri): Promise<ConteudoLido> {
  const info = await vscode.workspace.fs.stat(uri);
  if (!arquivoComum(info.type)) throw vscode.FileSystemError.Unavailable(uri);
  if (info.size > TETO_DO_DOCUMENTO) throw new ErroDaApi(413, 'ler documento: maior que 32 MiB');
  return textoDoArquivo(await vscode.workspace.fs.readFile(uri));
}

/** estadoNoDisco é o stat que a leitura estável compara (puro/leitura). */
export async function estadoNoDisco(uri: vscode.Uri): Promise<EstadoNoDisco> {
  const info = await vscode.workspace.fs.stat(uri);
  return { mtimeMs: info.mtime, tamanho: info.size };
}

/** existeArquivo diz se há um arquivo comum (não pasta) no endereço. */
export async function existeArquivo(uri: vscode.Uri): Promise<boolean> {
  try {
    const info = await vscode.workspace.fs.stat(uri);
    return arquivoComum(info.type);
  } catch {
    return false;
  }
}

/** O que fazer quando o arquivo vigiado muda. */
export interface AoMudarArquivo {
  /** Criado ou alterado. */
  mudou(): void;
  /** Apagado (opcional: quem não liga para isso não o passa). */
  apagado?(): void;
}

/**
 * vigiarArquivo monitora alterações em disco usando "*" na pasta filtrado pela
 * URI exata, evitando que nomes como "api[v2].yaml" ou "openapi{1}.json" sejam
 * interpretados como glob.
 */
export function vigiarArquivo(uri: vscode.Uri, ao: AoMudarArquivo): vscode.Disposable {
  const alvo = uri.toString();
  const vigia = vscode.workspace.createFileSystemWatcher(new vscode.RelativePattern(vscode.Uri.joinPath(uri, '..'), '*'));
  const doArquivo = (f: () => void) => (u: vscode.Uri) => {
    if (u.toString() === alvo) f();
  };
  const ouvintes = [vigia.onDidChange(doArquivo(() => ao.mudou())), vigia.onDidCreate(doArquivo(() => ao.mudou()))];
  if (ao.apagado) {
    const apagado = ao.apagado.bind(ao);
    ouvintes.push(vigia.onDidDelete(doArquivo(apagado)));
  }
  return vscode.Disposable.from(vigia, ...ouvintes);
}
