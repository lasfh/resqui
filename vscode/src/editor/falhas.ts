// Falhas das chamadas à API e da leitura de arquivos, em termos de quem usa.
//
// Só a mensagem do servidor (que já vem no idioma pedido) passa como está; o
// texto dos erros de dentro da extensão e o do sistema ("EACCES: permission
// denied, open ...", em inglês e com o caminho inteiro) vão para o log, e a
// tela diz o motivo pelo código, no idioma do editor.

import * as vscode from 'vscode';
import { ErroDaApi, motivoDaFalha } from '../puro/api';

/** textoDaFalha diz, no idioma do editor, por que uma chamada à API falhou. */
export function textoDaFalha(err: unknown): string {
  const motivo = motivoDaFalha(err);
  switch (motivo.tipo) {
    case 'servidor':
      return motivo.mensagem;
    case 'status':
      return vscode.l10n.t('The Resqui server answered with HTTP {0}.', String(motivo.status));
    case 'grande':
      return vscode.l10n.t('The document is larger than 32 MiB.');
    case 'prazo':
      return vscode.l10n.t('The Resqui server did not answer within 60 seconds.');
    case 'rede':
      return vscode.l10n.t('Could not reach the Resqui server.');
    case 'inesperado':
      return vscode.l10n.t('Resqui answered in an unexpected way. Check the log.');
  }
}

/**
 * textoDaLeitura diz por que um arquivo não pôde ser lido; apagado devolve
 * o texto do arquivo que não existe, que cada lugar diz do seu jeito.
 */
export function textoDaLeitura(err: unknown, apagado: string): string {
  if (err instanceof ErroDaApi && err.status === 413) return vscode.l10n.t('The document is larger than 32 MiB.');
  const codigo = err instanceof vscode.FileSystemError ? err.code : '';
  if (codigo === 'FileNotFound') return apagado;
  if (codigo === 'NoPermissions') return vscode.l10n.t('Could not read the file: permission denied.');
  return vscode.l10n.t('Could not read the file. Check the log.');
}

/** arquivoSumiu: a leitura falhou porque o arquivo não existe. */
export function arquivoSumiu(err: unknown): boolean {
  return err instanceof vscode.FileSystemError && err.code === 'FileNotFound';
}

/** mensagem é o texto de um erro qualquer, para o log. */
export function mensagem(err: unknown): string {
  return err instanceof Error ? err.message : String(err);
}
