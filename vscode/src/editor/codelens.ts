// CodeLens "▶ Testar no Resqui" exibido acima de cada operação sob `paths:`
// em documentos OpenAPI 3.x / Swagger 2.0 abertos no editor.

import * as vscode from 'vscode';
import { deveFarejar, extrairIdentidade, formatoPeloNome } from '../puro/deteccao';
import { extrairOperacoesComLinha } from '../puro/operacoes';

/** ProvedorDeCodeLens publica lentes clicáveis para testar operações no Resqui. */
export class ProvedorDeCodeLens implements vscode.CodeLensProvider, vscode.Disposable {
  private readonly mudouEmissor = new vscode.EventEmitter<void>();
  private readonly descartaveis: vscode.Disposable[] = [];

  readonly onDidChangeCodeLenses = this.mudouEmissor.event;

  constructor() {
    this.descartaveis.push(
      this.mudouEmissor,
      vscode.workspace.onDidChangeConfiguration((e) => {
        if (e.affectsConfiguration('resqui.codeLens.enabled')) {
          this.mudouEmissor.fire();
        }
      }),
    );
  }

  provideCodeLenses(doc: vscode.TextDocument): vscode.CodeLens[] {
    if (!vscode.workspace.getConfiguration('resqui').get<boolean>('codeLens.enabled', true)) {
      return [];
    }
    if (!deveFarejar(doc.languageId, doc.fileName)) {
      return [];
    }
    const formato = formatoPeloNome(doc.fileName);
    if (!formato) {
      return [];
    }
    const texto = doc.getText();
    const id = extrairIdentidade(texto, formato, true);
    if (!id.protocolo) {
      return [];
    }
    const titulo = `$(play) ${vscode.l10n.t('Test in Resqui')}`;
    return extrairOperacoesComLinha(texto, formato).map((op) => {
      const range = new vscode.Range(op.linha, 0, op.linha, 0);
      return new vscode.CodeLens(range, {
        title: titulo,
        command: 'resqui.testOperation',
        arguments: [doc.uri, op.sourceKey],
      });
    });
  }

  dispose(): void {
    for (const d of this.descartaveis.splice(0)) d.dispose();
  }
}
