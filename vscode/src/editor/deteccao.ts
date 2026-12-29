// Varredura do workspace atrás de documentos Swagger/OpenAPI, a árvore
// "Documentos de API" e o aviso único por workspace.

import { open } from 'node:fs/promises';
import * as vscode from 'vscode';
import { Adiador } from '../puro/agenda';
import {
  LIMITE_DO_FAREJO,
  MAXIMO_DE_CANDIDATOS,
  PADRAO_DE_CANDIDATOS,
  PADRAO_DE_EXCLUSAO,
  agruparDocumentos,
  descricaoDoGrupo,
  deveFarejar,
  extrairIdentidade,
  formatoPeloNome,
  mesmaIdentidade,
  pareceDocumentoDeApi,
  partesDoIrmao,
  rotuloDoDocumento,
  type DocumentoDetectado,
  type ExtensaoDeFormato,
  type GrupoDeDocumento,
  type IdentidadeDaSpec,
} from '../puro/deteccao';
import { semLinks } from '../puro/notificacao';

/** Chave do workspaceState: o aviso de documentos já foi oferecido aqui. */
const CHAVE_DO_AVISO = 'resqui.avisoDeDocumentos';

/** Chave de contexto do botão no título do editor. */
const CONTEXTO_DO_EDITOR = 'resqui.editorIsApiDocument';

/** DetectorDeDocumentos acha os documentos e alimenta a árvore. */
export class DetectorDeDocumentos implements vscode.TreeDataProvider<vscode.Uri>, vscode.Disposable {
  private encontrados = new Map<string, DocumentoDetectado<vscode.Uri>>();
  private varrendo: Promise<void> | undefined;
  private readonly mudouEmissor = new vscode.EventEmitter<void>();
  private readonly descartaveis: vscode.Disposable[] = [];
  private readonly revarrer = new Adiador(1000, () => void this.varrer());
  private readonly reavaliarEditor = new Adiador(500, () => this.atualizarContexto());

  readonly onDidChangeTreeData = this.mudouEmissor.event;

  constructor(
    private readonly contexto: vscode.ExtensionContext,
    private readonly abrirDocumento: (uri: vscode.Uri) => Promise<void>,
    private readonly chavesVinculadas?: () => ReadonlySet<string>,
  ) {
    const vigia = vscode.workspace.createFileSystemWatcher(PADRAO_DE_CANDIDATOS);
    this.descartaveis.push(
      this.mudouEmissor,
      vigia,
      vigia.onDidCreate(() => this.revarrer.pedir()),
      vigia.onDidDelete(() => this.revarrer.pedir()),
      vigia.onDidChange(() => this.revarrer.pedir()),
      vscode.workspace.onDidOpenTextDocument((doc) => this.considerarAberto(doc)),
      vscode.workspace.onDidSaveTextDocument((doc) => this.considerarAberto(doc)),
      vscode.workspace.onDidChangeWorkspaceFolders(() => this.revarrer.pedir()),
      vscode.window.onDidChangeActiveTextEditor(() => this.atualizarContexto()),
      vscode.workspace.onDidChangeTextDocument((e) => {
        if (e.document === vscode.window.activeTextEditor?.document) this.reavaliarEditor.pedir();
      }),
      vscode.workspace.onDidChangeConfiguration((e) => {
        if (e.affectsConfiguration('resqui.docs.detect')) void this.varrer();
      }),
    );
  }

  /** atualizarVisao refaz a árvore (por exemplo, quando um vínculo muda). */
  atualizarVisao(): void {
    this.mudouEmissor.fire();
  }

  /** Documentos detectados, com irmãos equivalentes agrupados. */
  get grupos(): GrupoDeDocumento<vscode.Uri>[] {
    return agruparDocumentos([...this.encontrados.values()], this.chavesVinculadas?.()).sort((a, b) =>
      vscode.workspace.asRelativePath(a.principal.valor).localeCompare(vscode.workspace.asRelativePath(b.principal.valor)),
    );
  }

  /** Um representante por grupo detectado, em ordem de caminho. */
  get lista(): vscode.Uri[] {
    return this.grupos.map((g) => g.principal.valor);
  }

  /** varrer refaz a busca; chamadas simultâneas esperam a mesma varredura. */
  varrer(): Promise<void> {
    this.varrendo ??= this.varrerAgora().finally(() => {
      this.varrendo = undefined;
    });
    return this.varrendo;
  }

  getTreeItem(uri: vscode.Uri): vscode.TreeItem {
    const item = new vscode.TreeItem(uri, vscode.TreeItemCollapsibleState.None);
    // O nome vem do resourceUri; ao lado, o diretório e eventuais irmãos agrupados.
    const relativo = vscode.workspace.asRelativePath(uri);
    const grupo = this.grupos.find((g) => g.principal.chave === uri.toString());
    const outrosFormatos = outrosFormatosDoGrupo(grupo);
    item.description = descricaoDoGrupo(relativo, outrosFormatos);
    item.tooltip = grupo && grupo.arquivos.length > 1
      ? grupo.arquivos.map((a) => vscode.workspace.asRelativePath(a.valor)).join('\n')
      : relativo;
    item.contextValue = 'resqui.documento';
    item.command = { command: 'resqui.openDocument', title: vscode.l10n.t('Open in Resqui'), arguments: [uri] };
    return item;
  }

  getChildren(elemento?: vscode.Uri): vscode.Uri[] {
    return elemento ? [] : this.lista;
  }

  dispose(): void {
    this.revarrer.dispose();
    this.reavaliarEditor.dispose();
    for (const d of this.descartaveis.splice(0)) d.dispose();
  }

  private ativo(): boolean {
    return vscode.workspace.getConfiguration('resqui').get<boolean>('docs.detect', true);
  }

  private async varrerAgora(): Promise<void> {
    const novos = new Map<string, DocumentoDetectado<vscode.Uri>>();
    if (this.ativo()) {
      const candidatos = await vscode.workspace.findFiles(PADRAO_DE_CANDIDATOS, PADRAO_DE_EXCLUSAO, MAXIMO_DE_CANDIDATOS);
      for (const uri of candidatos) {
        const identidade = await farejarArquivo(uri);
        if (identidade) novos.set(uri.toString(), { chave: uri.toString(), valor: uri, identidade });
      }
      // Só arquivos de verdade: o mesmo documento aberto num diff do git
      // (esquema git:) ou num editor sem título apareceria duplicado na árvore.
      for (const doc of vscode.workspace.textDocuments) {
        if (doc.uri.scheme !== 'file') continue;
        const identidade = farejarDocumento(doc);
        if (identidade) novos.set(doc.uri.toString(), { chave: doc.uri.toString(), valor: doc.uri, identidade });
      }
    }
    this.encontrados = novos;
    this.mudouEmissor.fire();
    this.atualizarContexto();
    // Sem await: a notificação só resolve quando a pessoa responde, e esperar
    // aqui bloquearia toda varredura seguinte.
    void this.oferecer().catch(() => undefined);
  }

  /**
   * escolher pergunta qual dos documentos detectados abrir; undefined quando
   * não há nenhum (com o aviso) ou a pessoa desistiu.
   */
  async escolher(): Promise<vscode.Uri | undefined> {
    const grupos = this.grupos;
    if (grupos.length === 0) {
      void vscode.window.showInformationMessage(vscode.l10n.t('No Swagger or OpenAPI document was found in this workspace.'));
      return undefined;
    }
    const escolha = await vscode.window.showQuickPick(
      grupos.map((grupo) => {
        const uri = grupo.principal.valor;
        const relativo = vscode.workspace.asRelativePath(uri);
        const { rotulo } = rotuloDoDocumento(relativo);
        const descricao = descricaoDoGrupo(relativo, outrosFormatosDoGrupo(grupo));
        return { label: rotulo, description: descricao, uri };
      }),
      { placeHolder: vscode.l10n.t('Choose an API document') },
    );
    return escolha?.uri;
  }

  // Arquivo aberto no editor também conta, mesmo sem nome de swagger/openapi.
  private considerarAberto(doc: vscode.TextDocument): void {
    if (!this.ativo() || doc.uri.scheme !== 'file') return;
    const chave = doc.uri.toString();
    const anterior = this.encontrados.get(chave)?.identidade;
    const identidade = farejarDocumento(doc);
    if (mesmaIdentidade(anterior, identidade)) return;
    if (identidade) this.encontrados.set(chave, { chave, valor: doc.uri, identidade });
    else this.encontrados.delete(chave);
    this.mudouEmissor.fire();
    this.atualizarContexto();
  }

  private atualizarContexto(): void {
    const doc = vscode.window.activeTextEditor?.document;
    const sim = this.ativo() && doc !== undefined && farejarDocumento(doc) !== undefined;
    void vscode.commands.executeCommand('setContext', CONTEXTO_DO_EDITOR, sim);
  }

  // Uma vez por workspace para não repetir a descoberta a cada abertura.
  private async oferecer(): Promise<void> {
    const lista = this.lista;
    const config = vscode.workspace.getConfiguration('resqui');
    if (lista.length === 0 || !config.get<boolean>('docs.notify', true)) return;
    if (this.contexto.workspaceState.get<boolean>(CHAVE_DO_AVISO)) return;
    await this.contexto.workspaceState.update(CHAVE_DO_AVISO, true);
    const abrir = vscode.l10n.t('Open in Resqui');
    const nunca = vscode.l10n.t("Don't show again");
    // Caminho vindo do repositório: semLinks evita links command: na notificação.
    const texto =
      lista.length === 1
        ? vscode.l10n.t('Resqui found an API document in this workspace: {0}', semLinks(vscode.workspace.asRelativePath(lista[0])))
        : vscode.l10n.t('Resqui found {0} API documents in this workspace.', lista.length);
    const escolha = await vscode.window.showInformationMessage(texto, abrir, nunca);
    if (escolha === abrir) {
      // Com vários, a lista dos detectados — e não o editor ativo, que poderia
      // ser um JSON que não é documento de API (um package.json, por exemplo).
      const uri = lista.length === 1 ? lista[0] : await this.escolher();
      if (uri) await this.abrirDocumento(uri);
    } else if (escolha === nunca) {
      await config.update('docs.notify', false, vscode.ConfigurationTarget.Global);
    }
  }
}

function outrosFormatosDoGrupo(grupo: GrupoDeDocumento<vscode.Uri> | undefined): ExtensaoDeFormato[] {
  if (!grupo || grupo.arquivos.length <= 1) return [];
  const outros: ExtensaoDeFormato[] = [];
  for (const arq of grupo.arquivos.slice(1)) {
    const ext = partesDoIrmao(arq.chave)?.extensao;
    if (ext) outros.push(ext);
  }
  return outros;
}

function farejarDocumento(doc: vscode.TextDocument): IdentidadeDaSpec | undefined {
  if (!deveFarejar(doc.languageId, doc.fileName)) return undefined;
  const formato = formatoPeloNome(doc.fileName);
  const fim = doc.positionAt(LIMITE_DO_FAREJO + 1);
  const bruto = doc.getText(new vscode.Range(new vscode.Position(0, 0), fim));
  const completo = bruto.length <= LIMITE_DO_FAREJO;
  const texto = completo ? bruto : bruto.slice(0, LIMITE_DO_FAREJO);
  return pareceDocumentoDeApi(texto, formato) ? extrairIdentidade(texto, formato, completo) : undefined;
}

// Lê só o início do arquivo para evitar carregar arquivos grandes na memória;
// o byte extra informa se a leitura cobriu o arquivo inteiro.
async function farejarArquivo(uri: vscode.Uri): Promise<IdentidadeDaSpec | undefined> {
  try {
    let texto: string;
    let completo: boolean;
    if (uri.scheme === 'file') {
      const arquivo = await open(uri.fsPath, 'r');
      try {
        const buf = Buffer.alloc(LIMITE_DO_FAREJO + 1);
        const { bytesRead } = await arquivo.read(buf, 0, buf.length, 0);
        completo = bytesRead <= LIMITE_DO_FAREJO;
        texto = new TextDecoder('utf-8').decode(buf.subarray(0, Math.min(bytesRead, LIMITE_DO_FAREJO)));
      } finally {
        await arquivo.close();
      }
    } else {
      const bruto = await vscode.workspace.fs.readFile(uri);
      completo = bruto.byteLength <= LIMITE_DO_FAREJO;
      texto = new TextDecoder('utf-8').decode(bruto.subarray(0, LIMITE_DO_FAREJO));
    }
    const formato = formatoPeloNome(uri.path);
    return pareceDocumentoDeApi(texto, formato) ? extrairIdentidade(texto, formato, completo) : undefined;
  } catch {
    return undefined;
  }
}
