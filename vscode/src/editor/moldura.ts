// Moldura: a aba do editor (WebviewPanel) que mostra a interface do resqui.
// Aqui fica o que depende do VS Code — asExternalUri, tema do editor, abrir
// link no navegador —; o HTML e a validação das mensagens são puros (puro/aba).

import * as vscode from 'vscode';
import {
  gerarNonce,
  htmlDaAba,
  lerMensagemDaAba,
  temaDoEditor,
  urlComIdioma,
  urlComTema,
  urlExternaPermitida,
  type MensagemParaAba,
  type MudancasDaColecao,
} from '../puro/aba';
import { idiomaDoResqui } from '../puro/idioma';

/** Opções de criação. */
export interface OpcoesDaMoldura {
  tipo: string;
  titulo: string;
  coluna: vscode.ViewColumn;
  icone: vscode.Uri;
  /** Texto exibido enquanto o servidor sobe. */
  espera: string;
  /** Põe o idioma do editor no endereço (?lang=). */
  idiomaNaUrl?: boolean;
}

/** Moldura é uma aba com a página do resqui num iframe. */
export class Moldura implements vscode.Disposable {
  readonly painel: vscode.WebviewPanel;
  private aviso = '';
  private url: string | undefined;
  private tokenDeSessao: string | undefined;
  private descartada = false;
  private readonly descartaveis: vscode.Disposable[] = [];
  private readonly prontaEmissor = new vscode.EventEmitter<string>();
  private readonly colecoesEmissor = new vscode.EventEmitter<void>();
  private readonly idiomaNaUrl: boolean;

  /** onPagina avisa a cada ready da página emoldurada. */
  readonly onPagina = this.prontaEmissor.event;

  /** onColecoesMudaram avisa que a página desvinculou ou excluiu uma coleção (collections-changed). */
  readonly onColecoesMudaram = this.colecoesEmissor.event;

  constructor(o: OpcoesDaMoldura) {
    this.idiomaNaUrl = o.idiomaNaUrl ?? false;
    this.painel = vscode.window.createWebviewPanel(o.tipo, o.titulo, o.coluna, {
      enableScripts: true,
      retainContextWhenHidden: true,
      // A aba não carrega nada do disco: a página vem toda do servidor.
      localResourceRoots: [],
    });
    this.painel.iconPath = o.icone;
    // Um envio em voo pode terminar depois de a pessoa fechar a aba; mexer
    // num webview descartado lança erro, então tudo passa a ser ignorado.
    this.painel.onDidDispose(() => {
      this.descartada = true;
    });
    this.painel.webview.html = this.montar(undefined, o.espera);
    this.descartaveis.push(
      this.prontaEmissor,
      this.colecoesEmissor,
      this.painel.webview.onDidReceiveMessage((dados) => this.receber(dados)),
      vscode.window.onDidChangeActiveColorTheme((tema) => {
        this.enviar({
          tipo: 'tema',
          valor: temaDoEditor(tema.kind),
          seguirCores: this.seguirCoresDoTema(),
        });
      }),
      vscode.workspace.onDidChangeConfiguration((e) => {
        if (e.affectsConfiguration('resqui.followEditorTheme')) {
          this.enviar({
            tipo: 'tema',
            valor: temaDoEditor(vscode.window.activeColorTheme.kind),
            seguirCores: this.seguirCoresDoTema(),
          });
        }
      }),
    );
  }

  /** urlAtual é o endereço interno (antes do asExternalUri) que está na aba. */
  get urlAtual(): string | undefined {
    return this.url;
  }

  /** fechada diz se a pessoa já fechou a aba (ou ela foi descartada). */
  get fechada(): boolean {
    return this.descartada;
  }

  /** avisoAtual é o texto da faixa de aviso. */
  get avisoAtual(): string {
    return this.aviso;
  }

  /** Troca a página emoldurada usando asExternalUri para suportar editores remotos. */
  async mostrar(url: string | undefined, aviso: string, estado?: string, tokenDeSessao?: string): Promise<void> {
    this.aviso = aviso;
    this.url = url;
    this.tokenDeSessao = tokenDeSessao;
    let externa: string | undefined;
    if (url) {
      // toString(true): sem a recodificação do Uri, que trocaria "=" e "?".
      const uri = await vscode.env.asExternalUri(vscode.Uri.parse(url, true));
      externa = urlComTema(uri.toString(true), temaDoEditor(vscode.window.activeColorTheme.kind));
      if (this.idiomaNaUrl) externa = urlComIdioma(externa, idiomaDoResqui(vscode.env.language));
    }
    if (this.url !== url || this.descartada) return; // outra troca chegou enquanto esta esperava
    this.painel.webview.html = this.montar(externa, estado);
  }

  /** avisar mostra (ou, com texto vazio, esconde) a faixa de aviso sem recarregar a página. */
  avisar(texto: string): void {
    this.aviso = texto;
    this.enviar({ tipo: 'aviso', texto });
  }

  /**
   * abrirColecao pede à interface que ative a coleção (e opcionalmente uma
   * requisição). Se a página ainda não avisou que está pronta, a ponte guarda
   * o pedido e o entrega no ready.
   */
  abrirColecao(id: string, requestId?: string): void {
    this.enviar(requestId ? { tipo: 'abrir-colecao', id, requestId } : { tipo: 'abrir-colecao', id });
  }

  /**
   * colecaoMudou avisa a interface de que a coleção foi sincronizada com
   * mudanças; as contagens vão só nas sincronizações de fundo.
   */
  colecaoMudou(id: string, mudancas?: MudancasDaColecao): void {
    this.enviar(mudancas ? { tipo: 'colecao-mudou', id, mudancas } : { tipo: 'colecao-mudou', id });
  }

  dispose(): void {
    for (const d of this.descartaveis.splice(0)) d.dispose();
    if (!this.descartada) this.painel.dispose();
  }

  private montar(url: string | undefined, estado?: string): string {
    return htmlDaAba({
      url,
      titulo: this.painel.title,
      idioma: idiomaDoResqui(vscode.env.language),
      nonce: gerarNonce(),
      tema: temaDoEditor(vscode.window.activeColorTheme.kind),
      seguirCoresDoTema: this.seguirCoresDoTema(),
      aviso: this.aviso,
      estado,
      textos: {
        carregando: vscode.l10n.t('Loading…'),
        semResposta: vscode.l10n.t('The page did not respond. Check the log with "Resqui: Show log".'),
        semPagina: vscode.l10n.t('There is no page to show.'),
      },
    });
  }

  private seguirCoresDoTema(): boolean {
    return vscode.workspace.getConfiguration('resqui').get<boolean>('followEditorTheme', true);
  }

  private enviar(mensagem: MensagemParaAba): void {
    if (this.descartada) return;
    void this.painel.webview.postMessage(mensagem);
  }

  private receber(dados: unknown): void {
    const mensagem = lerMensagemDaAba(dados);
    if (!mensagem) return;
    if (mensagem.type === 'pronto') {
      if (this.tokenDeSessao) {
        this.enviar({ tipo: 'sessao', token: this.tokenDeSessao });
      }
      this.prontaEmissor.fire(mensagem.pagina);
      return;
    }
    if (mensagem.type === 'colecoes-mudaram') {
      this.colecoesEmissor.fire();
      return;
    }
    // Conferido de novo deste lado: o que vem da aba é entrada não confiável.
    if (urlExternaPermitida(mensagem.url)) {
      void vscode.env.openExternal(vscode.Uri.parse(mensagem.url, true));
    }
  }
}
