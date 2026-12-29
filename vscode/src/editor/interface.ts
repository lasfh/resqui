// A aba com a interface completa do resqui (coleções, requisições, fluxos).

import * as vscode from 'vscode';
import { urlComColecao, type MudancasDaColecao } from '../puro/aba';
import { criarSessaoDeInterface } from '../puro/api';
import { idiomaDoResqui } from '../puro/idioma';
import type { Instancia } from '../puro/processo';
import { Moldura } from './moldura';
import type { ServidorDoEditor } from './servidor';

/** Estado da aba da interface, exposto ao teste de integração. */
export interface EstadoDaInterface {
  url: string | undefined;
  aviso: string;
}

/** PainelDaInterface mantém no máximo uma aba da interface por janela. */
export class PainelDaInterface implements vscode.Disposable {
  private moldura: Moldura | undefined;
  private abrindo: Promise<void> | undefined;
  private instancia: Instancia | undefined;
  /** Coleção (e requisição opcional) que a aba abre quando nasce; usada uma vez. */
  private colecaoInicial: string | undefined;
  private requisicaoInicial: string | undefined;
  /** Faixa de aviso persistida para sobreviver à recarga da aba no reinício do servidor. */
  private aviso = '';
  /** Troca de página em andamento; novos pedidos de abrir coleção aguardam por ela. */
  private mostrando: Promise<void> | undefined;
  private readonly descartaveis: vscode.Disposable[] = [];
  private readonly paginaEmissor = new vscode.EventEmitter<void>();
  private readonly colecoesEmissor = new vscode.EventEmitter<void>();

  /** onPagina avisa a cada ready da interface (usado pelo teste de integração). */
  readonly onPagina = this.paginaEmissor.event;

  /** Avisa que a interface desvinculou ou excluiu uma coleção (collections-changed). */
  readonly onColecoesMudaram = this.colecoesEmissor.event;

  constructor(
    private readonly servidor: ServidorDoEditor,
    private readonly icone: vscode.Uri,
  ) {
    this.descartaveis.push(
      this.paginaEmissor,
      this.colecoesEmissor,
      // Servidor reiniciado: a origem pode ter mudado (porta nova) e a página
      // antiga fala com um processo morto.
      servidor.onPronto((i) => {
        if (this.moldura && this.instancia !== i) void this.mostrar(i);
      }),
    );
  }

  /** aberta diz se há uma aba da interface nesta janela. */
  get aberta(): boolean {
    return this.moldura !== undefined;
  }

  /** estado da aba (teste de integração). */
  get estado(): EstadoDaInterface {
    return { url: this.moldura?.urlAtual, aviso: this.aviso };
  }

  /** abrir revela a aba existente ou cria uma; chamadas simultâneas criam uma só. */
  abrir(): Promise<void> {
    if (this.moldura) {
      this.moldura.painel.reveal();
      return Promise.resolve();
    }
    this.abrindo ??= this.criar().finally(() => {
      this.abrindo = undefined;
    });
    return this.abrindo;
  }

  /**
   * abrirColecao abre a interface NAQUELA coleção (e opcionalmente foca uma
   * requisição): a aba que nasce agora leva ?collection= (e &request=) no
   * endereço; a que já existe é revelada e recebe a mensagem open-collection.
   */
  async abrirColecao(id: string, requestId?: string): Promise<void> {
    if (this.moldura && !this.abrindo) {
      await this.mostrando?.catch(() => undefined);
      if (!this.moldura) return;
      this.moldura.painel.reveal();
      this.moldura.abrirColecao(id, requestId);
      return;
    }
    // A aba está nascendo (ou vai nascer agora): o pedido vai no endereço,
    // que o criar() lê só depois de o servidor subir.
    this.colecaoInicial = id;
    this.requisicaoInicial = requestId;
    await (this.abrindo ?? this.abrir());
    if (this.colecaoInicial !== id) return; // foi no endereço
    const reqPendente = this.requisicaoInicial;
    this.colecaoInicial = undefined;
    this.requisicaoInicial = undefined;
    if (!this.moldura) return;
    this.moldura.painel.reveal();
    this.moldura.abrirColecao(id, reqPendente);
  }

  /**
   * colecaoMudou avisa a página aberta de que a coleção mudou (com as
   * contagens, se foi uma sincronização de fundo); sem aba, nada a fazer.
   */
  colecaoMudou(id: string, mudancas?: MudancasDaColecao): void {
    this.moldura?.colecaoMudou(id, mudancas);
  }

  /** avisar troca a faixa de aviso (vazio esconde). */
  avisar(texto: string): void {
    if (texto === this.aviso) return;
    this.aviso = texto;
    this.moldura?.avisar(texto);
  }

  /** fechar fecha a aba, se houver (teste de integração). */
  fechar(): void {
    this.moldura?.painel.dispose();
  }

  dispose(): void {
    this.moldura?.dispose();
    for (const d of this.descartaveis.splice(0)) d.dispose();
  }

  // Abre a aba antes de subir o servidor para dar resposta imediata ao comando.
  private async criar(): Promise<void> {
    const moldura = new Moldura({
      tipo: 'resqui.interface',
      titulo: 'Resqui',
      coluna: vscode.ViewColumn.Active,
      icone: this.icone,
      espera: vscode.l10n.t('Starting Resqui…'),
      // A interface escolhe o idioma pelo navegador, que no webview é o do
      // sistema: o ?lang= a faz seguir o editor, como a documentação ao lado.
      idiomaNaUrl: true,
    });
    this.moldura = moldura;
    moldura.onPagina(() => this.paginaEmissor.fire());
    moldura.onColecoesMudaram(() => this.colecoesEmissor.fire());
    moldura.painel.onDidDispose(() => {
      if (this.moldura === moldura) this.moldura = undefined;
      this.instancia = undefined;
      moldura.dispose();
    });
    const instancia = await this.servidor.garantirOuAvisar();
    // Sem servidor não há o que mostrar: a aba some e fica o aviso do erro.
    // Fechada pela pessoa durante a espera, não volta.
    if (!instancia) {
      moldura.dispose();
      return;
    }
    if (moldura.fechada) return;
    const colecao = this.colecaoInicial;
    const requisicao = this.requisicaoInicial;
    this.colecaoInicial = undefined;
    this.requisicaoInicial = undefined;
    await this.mostrar(instancia, colecao, requisicao);
  }

  // Numa recarga por reinício do servidor a coleção não vai no endereço: a
  // interface restaura a sessão dela, que já é a que a pessoa estava vendo.
  private async mostrar(instancia: Instancia, colecao?: string, requisicao?: string): Promise<void> {
    this.instancia = instancia;
    const url = instancia.url + '/';
    const troca = (async () => {
      const tokenDeSessao = await criarSessaoDeInterface({
        base: instancia.url,
        token: instancia.token,
        idioma: idiomaDoResqui(vscode.env.language),
      });
      if (this.instancia !== instancia || this.moldura?.fechada) return;
      await this.moldura?.mostrar(colecao ? urlComColecao(url, colecao, requisicao) : url, this.aviso, undefined, tokenDeSessao);
    })();
    this.mostrando = troca;
    try {
      await troca;
    } finally {
      if (this.mostrando === troca) this.mostrando = undefined;
    }
  }
}
