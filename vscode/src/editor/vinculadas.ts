// Coleções sincronizadas com um arquivo: o documento Swagger/OpenAPI vira uma
// coleção somente leitura no Resqui que acompanha o arquivo salvo em disco.
//
// O vínculo é persistido no servidor (source.key) e reconciliado a cada subida,
// para que coleções apagadas ou desvinculadas pela interface não sejam recriadas.

import * as vscode from 'vscode';
import { Adiador, Fila, Serializador } from '../puro/agenda';
import { ClienteDeColecoes, type ColecaoResumida, type ResultadoDaSincronizacao } from '../puro/colecoes';
import { extrairIdentidade, formatoPeloNome, identidadesCompativeis } from '../puro/deteccao';
import { idiomaDoResqui } from '../puro/idioma';
import { LeitorEstavel } from '../puro/leitura';
import { semLinks } from '../puro/notificacao';
import type { Instancia } from '../puro/processo';
import { ErroDaApi, UltimoEnvio } from '../puro/api';
import {
  avisoDepoisDoSucesso,
  binarioSemSincronizacao,
  chaveCabe,
  chaveDentroDasPastas,
  colecaoDoVinculo,
  colecoesIrmasVinculadas,
  destinoDaFalhaDeFundo,
  interfaceDeveRecarregar,
  juntarAvisos,
  mudancasParaAInterface,
  pedidoDeSincronizacao,
  precisaEnviar,
  reconciliar,
  renomearVinculo,
  type AvisoDoVinculo,
  type EstadoDoVinculo,
} from '../puro/vinculadas';
import { estadoNoDisco, existeArquivo, lerSalvo, lerSalvoComTamanho, vigiarArquivo } from './arquivo';
import { arquivoSumiu, mensagem, textoDaFalha, textoDaLeitura } from './falhas';
import type { PainelDaInterface } from './interface';
import type { ServidorDoEditor } from './servidor';

/** Espera após a última mudança do arquivo antes de sincronizar. */
const ESPERA_DO_ARQUIVO_MS = 500;

/** Estado de um vínculo, exposto ao teste de integração. */
export interface EstadoDaVinculada {
  chave: string;
  anterior?: string;
  colecao?: string;
}

class Vinculo implements vscode.Disposable, EstadoDoVinculo {
  anterior: string | undefined;
  /** Id da coleção na última resposta (ou na lista); undefined até o primeiro sucesso. */
  colecao: string | undefined;
  aviso: AvisoDoVinculo | undefined;
  /** O último conteúdo que o servidor respondeu: repetir o mesmo é desperdício. */
  readonly ultimo = new UltimoEnvio<Instancia>();
  /** Uma sincronização por vez, de fundo ou pedida pela pessoa. */
  readonly fila = new Fila();
  readonly serializador: Serializador;
  readonly adiador: Adiador;
  /** A leitura da sincronização de fundo, que só devolve o arquivo parado (puro/leitura). */
  readonly leitor: LeitorEstavel;
  private arquivo: vscode.Uri;
  private vigia: vscode.Disposable | undefined;
  private descartado = false;

  constructor(uri: vscode.Uri, colecao: string | undefined, sincronizarEmFundo: (v: Vinculo) => Promise<void>) {
    this.arquivo = uri;
    this.colecao = colecao;
    this.serializador = new Serializador(() => this.fila.rodar(() => (this.descartado ? Promise.resolve() : sincronizarEmFundo(this))));
    this.adiador = new Adiador(ESPERA_DO_ARQUIVO_MS, () => void this.serializador.pedir());
      // O endereço é lido a cada rodada para refletir renomeações.
    this.leitor = new LeitorEstavel(
      { ler: () => lerSalvoComTamanho(this.arquivo), estado: () => estadoNoDisco(this.arquivo) },
      this.adiador,
      ESPERA_DO_ARQUIVO_MS,
    );
    this.vigiar();
  }

  get uri(): vscode.Uri {
    return this.arquivo;
  }

  get chave(): string {
    return this.arquivo.toString();
  }

  get ativo(): boolean {
    return !this.descartado;
  }

  /** mudarPara segue o arquivo renomeado; a chave antiga vai como previousKey. */
  mudarPara(uri: vscode.Uri, anterior: string | undefined): void {
    this.arquivo = uri;
    this.anterior = anterior;
    this.vigiar();
  }

  // Criado ou alterado: sincroniza. Apagado: nada — a coleção fica como
  // está, e a pessoa decide pela tela (apagar ou desvincular); se o arquivo
  // voltar, o vigia vê a criação.
  private vigiar(): void {
    this.vigia?.dispose();
    this.vigia = vigiarArquivo(this.arquivo, { mudou: () => this.adiador.pedir() });
  }

  dispose(): void {
    this.descartado = true;
    this.adiador.dispose();
    this.vigia?.dispose();
  }
}

/** GerenteDeVinculadas cria, acompanha e solta as coleções sincronizadas. */
export class GerenteDeVinculadas implements vscode.Disposable {
  private readonly vinculos = new Map<string, Vinculo>();
  private readonly descartaveis: vscode.Disposable[] = [];
  private readonly mudouEmissor = new vscode.EventEmitter<void>();
  /** A conferência pedida pela página (collections-changed); pedidos em rajada viram uma. */
  private readonly conferencia = new Serializador(() => this.conferirLista());

  /** onVinculosMudaram avisa quando arquivos vinculados entram, saem ou são renomeados. */
  readonly onVinculosMudaram = this.mudouEmissor.event;

  constructor(
    private readonly servidor: ServidorDoEditor,
    private readonly painel: PainelDaInterface,
  ) {
    this.descartaveis.push(
      this.mudouEmissor,
      // A pessoa desvinculou ou excluiu uma coleção pela interface: a lista
      // diz na hora o que deixou de ser vinculado, e a faixa para de falar
      // dela — sem isso, só na próxima mudança do arquivo.
      painel.onColecoesMudaram(() => void this.conferencia.pedir()),
      // Toda subida do servidor: a lista diz o que acompanhar, e tudo o que
      // é acompanhado sincroniza (o arquivo pode ter mudado com o servidor
      // parado, ou de um dia para o outro).
      servidor.onPronto((i) => void this.reconciliar(i)),
      // Salvar no editor também chega pelo vigia; este cobre o arquivo cujo
      // vigia o sistema não entregou (pasta montada, limite de inotify). O
      // envio repetido é descartado por conteúdo igual.
      vscode.workspace.onDidSaveTextDocument((doc) => this.vinculos.get(doc.uri.toString())?.adiador.pedir()),
      vscode.workspace.onDidRenameFiles((e) => {
        for (const { oldUri, newUri } of e.files) this.renomear(oldUri, newUri);
      }),
    );
  }

  /** chavesVinculadas são os URIs dos arquivos atualmente acompanhados. */
  get chavesVinculadas(): ReadonlySet<string> {
    return new Set(this.vinculos.keys());
  }

  /**
   * abrirDocumento é o comando: sobe o servidor, sincroniza o arquivo
   * salvo (criando a coleção, se preciso — a pessoa pediu) e abre a
   * interface nela. Documento inválido vira notificação com a mensagem do
   * servidor; a coleção, se já existia, continua na última versão válida.
   */
  async abrirDocumento(uri: vscode.Uri): Promise<void> {
    const res = await this.sincronizarEAbrir(uri);
    if (!res) return;
    await this.painel.abrirColecao(res.colecaoId);
  }

  /**
   * abrirOperacao é o clique no CodeLens "▶ Testar no Resqui": sincroniza o
   * documento (reaproveitando o irmão .json/.yaml se existir), busca a
   * requisição pela sourceKey e abre a interface já focada nela.
   */
  async abrirOperacao(uri: vscode.Uri, sourceKey: string): Promise<void> {
    const res = await this.sincronizarEAbrir(uri);
    if (!res) return;
    let requestId: string | undefined;
    try {
      requestId = await this.cliente(res.instancia).buscarRequisicaoPorChave(res.colecaoId, sourceKey);
    } catch (err) {
      this.servidor.log.warn(`buscar requisição ${sourceKey} na coleção ${res.colecaoId}: ${mensagem(err)}`);
    }
    await this.painel.abrirColecao(res.colecaoId, requestId);
  }

  private async sincronizarEAbrir(
    uri: vscode.Uri,
  ): Promise<{ instancia: Instancia; colecaoId: string } | undefined> {
    const rotulo = vscode.workspace.asRelativePath(uri);
    const falhar = (motivo: string) =>
      void vscode.window.showErrorMessage(vscode.l10n.t('Could not open {0} in Resqui: {1}', semLinks(rotulo), semLinks(motivo)));
  // Só arquivo dentro do workspace: fora dele não seria reacompanhado na próxima subida.
    if (!chaveDentroDasPastas(uri.toString(), this.pastas())) {
      falhar(vscode.l10n.t('Resqui only syncs files saved inside the workspace folders.'));
      return undefined;
    }
    if (!chaveCabe(uri.toString())) {
      falhar(vscode.l10n.t('The path of this file is too long to sync.'));
      return undefined;
    }
    const instancia = await this.servidor.garantirOuAvisar();
    if (!instancia) return undefined;

    let alvo = uri;
    const irma = await this.resolverIrmaVinculada(uri, instancia);
    if (irma) {
      alvo = irma.uri;
      const rotuloIrma = vscode.workspace.asRelativePath(alvo);
      this.servidor.log.info(`${uri.fsPath} equivale ao irmão já sincronizado ${alvo.fsPath}`);
      void vscode.window.showInformationMessage(
        vscode.l10n.t('{0} matches the already synced {1}: opening the existing collection.', semLinks(rotulo), semLinks(rotuloIrma)),
      );
    }

    // A coleção segue o arquivo salvo; avisa sem salvar pelo usuário se houver edição pendente.
    const aberto = vscode.workspace.textDocuments.find((d) => d.uri.toString() === alvo.toString() && !d.isClosed);
    if (aberto?.isDirty) {
      void vscode.window.showInformationMessage(
        vscode.l10n.t('{0} has unsaved changes: the collection follows the saved file.', semLinks(vscode.workspace.asRelativePath(alvo))),
      );
    }

    let v = this.vinculos.get(alvo.toString());
    const novo = v === undefined;
    if (!v) {
      v = this.criarVinculo(alvo, irma?.colecaoId);
    }
    const vinculo = v;
    let resultado: ResultadoDaSincronizacao;
    let conteudoEnviado = '';
    try {
      resultado = await vinculo.fila.rodar(async () => {
        conteudoEnviado = await lerSalvo(vinculo.uri);
        return this.enviar(vinculo, instancia, conteudoEnviado, true);
      });
    } catch (err) {
      // Vínculo que nasceu agora e não chegou a criar coleção: não há o
      // que acompanhar.
      if (novo && vinculo.colecao === undefined) this.soltar(vinculo);
      // Um resqui antigo sem sincronização sobe e só falha aqui: o aviso de
      // binário antigo diz o que fazer, e o 405 cru não diria. A mensagem do
      // servidor (422, no idioma pedido) vai como está; a falha de leitura ou
      // de rede, pelo motivo traduzido, e o detalhe no log.
      if (binarioSemSincronizacao(err)) {
        this.servidor.log.warn(`abrir documento: o servidor não conhece POST /api/collections/sync (${mensagem(err)})`);
        falhar(vscode.l10n.t('This Resqui binary is too old for the extension. Update Resqui.'));
      } else if (err instanceof ErroDaApi && err.origem === 'servidor') {
        falhar(err.message);
      } else {
        this.servidor.log.warn(`abrir documento ${vinculo.uri.fsPath}: ${mensagem(err)}`);
        const naLeitura = err instanceof vscode.FileSystemError || (err instanceof ErroDaApi && err.origem === 'local');
        falhar(naLeitura ? textoDaLeitura(err, vscode.l10n.t('The file does not exist.')) : textoDaFalha(err));
      }
      return undefined;
    }
    // Uma sincronização de fundo que estava na frente na fila pode ter
    // soltado este vínculo (a coleção tinha sido apagada pela tela). O
    // comando a criou de novo, porque a pessoa pediu: ela volta a ser
    // acompanhada.
    if (!vinculo.ativo && !this.vinculos.has(vinculo.chave)) {
      const retomado = this.criarVinculo(vinculo.uri, resultado.collection.id);
      retomado.ultimo.registrar(instancia, conteudoEnviado, '');
    }
    return { instancia, colecaoId: resultado.collection.id };
  }

  /** estado dos vínculos acompanhados (teste de integração). */
  get estado(): EstadoDaVinculada[] {
    return [...this.vinculos.values()].map((v) => ({ chave: v.chave, anterior: v.anterior, colecao: v.colecao }));
  }

  /** ocioso espera as sincronizações agendadas e em andamento, e a conferência da lista (teste de integração). */
  async ocioso(): Promise<void> {
    await this.conferencia.ocioso();
    while ([...this.vinculos.values()].some((v) => v.adiador.pendente || v.fila.ocupada)) {
      await new Promise((r) => setTimeout(r, 50));
    }
  }

  dispose(): void {
    for (const v of this.vinculos.values()) v.dispose();
    this.vinculos.clear();
    for (const d of this.descartaveis.splice(0)) d.dispose();
  }

  private async resolverIrmaVinculada(
    uri: vscode.Uri,
    instancia: Instancia,
  ): Promise<{ uri: vscode.Uri; colecaoId: string } | undefined> {
    let lista: ColecaoResumida[];
    try {
      lista = await this.cliente(instancia).listar();
    } catch {
      return undefined;
    }
    const chave = uri.toString();
    if (lista.some((c) => c.source?.key === chave)) return undefined;
    const irmas = colecoesIrmasVinculadas(lista, chave);
    if (irmas.length === 0) return undefined;

    let idPedido;
    try {
      const conteudoPedido = await lerSalvo(uri);
      idPedido = extrairIdentidade(conteudoPedido, formatoPeloNome(uri.path), true);
    } catch {
      return undefined;
    }
    if (!idPedido.protocolo) return undefined;

    const pastas = this.pastas();
    for (const irma of irmas) {
      const chaveIrma = irma.source!.key;
      if (!chaveDentroDasPastas(chaveIrma, pastas)) continue;
      let uriIrma: vscode.Uri;
      try {
        uriIrma = vscode.Uri.parse(chaveIrma, true);
      } catch {
        continue;
      }
      if (!(await existeArquivo(uriIrma))) continue;
      try {
        const conteudoIrma = await lerSalvo(uriIrma);
        const idIrma = extrairIdentidade(conteudoIrma, formatoPeloNome(uriIrma.path), true);
        if (identidadesCompativeis(idPedido, idIrma)) {
          return { uri: uriIrma, colecaoId: irma.id };
        }
      } catch {
        continue;
      }
    }
    return undefined;
  }

  private criarVinculo(uri: vscode.Uri, colecao: string | undefined): Vinculo {
    const v = new Vinculo(uri, colecao, (x) => this.sincronizarEmFundo(x));
    this.vinculos.set(v.chave, v);
    this.mudouEmissor.fire();
    return v;
  }

  private soltar(v: Vinculo): void {
    if (this.vinculos.get(v.chave) === v) {
      this.vinculos.delete(v.chave);
      this.mudouEmissor.fire();
    }
    v.dispose();
    this.servidor.log.info(`coleção sincronizada deixou de acompanhar ${v.uri.fsPath}`);
    this.atualizarFaixa();
  }

  private pastas(): string[] {
    return (vscode.workspace.workspaceFolders ?? []).map((f) => f.uri.toString());
  }

  private cliente(i: Instancia): ClienteDeColecoes {
    return new ClienteDeColecoes(i.url, i.token, idiomaDoResqui(vscode.env.language));
  }

  // A subida do servidor: lê a lista, solta o que sumiu dela, passa a
  // acompanhar o que está vinculado a arquivos deste workspace e sincroniza
  // tudo. Vínculo que está no meio de uma sincronização (o comando acabou
  // de criá-lo, por exemplo) não é solto aqui: ele confere a lista sozinho
  // na próxima sincronização de fundo.
  private async reconciliar(i: Instancia): Promise<void> {
    let lista;
    try {
      lista = await this.cliente(i).listar();
    } catch (err) {
      this.servidor.log.warn(`listar coleções sincronizadas: ${mensagem(err)}`);
      return;
    }
    if (this.servidor.instancia !== i) return; // outra subida chegou no meio
    const { acompanhar } = this.soltarOsDesvinculados(lista);
    for (const { chave, id } of acompanhar) {
      const uri = vscode.Uri.parse(chave, true);
      if (this.vinculos.has(chave) || !(await existeArquivo(uri))) continue;
      if (!this.vinculos.has(chave)) this.criarVinculo(uri, id);
    }
    for (const v of this.vinculos.values()) void v.serializador.pedir();
  }

  // A página avisou que a pessoa desvinculou ou excluiu uma coleção: solta o
  // que deixou de estar vinculado (soltar refaz a faixa). Só solta; quem
  // passa a acompanhar é a subida do servidor.
  private async conferirLista(): Promise<void> {
    const i = this.servidor.instancia;
    if (!i || this.vinculos.size === 0) return;
    let lista;
    try {
      lista = await this.cliente(i).listar();
    } catch (err) {
      this.servidor.log.warn(`listar coleções sincronizadas: ${mensagem(err)}`);
      return;
    }
    if (this.servidor.instancia !== i) return;
    this.soltarOsDesvinculados(lista);
  }

  // Solta os vínculos cuja coleção sumiu da lista ou perdeu o source. O que
  // está no meio de uma sincronização (o comando acabou de criá-lo, por
  // exemplo) fica: ele confere a lista sozinho na próxima rodada de fundo, e
  // o envio de fundo, com create: false, recebe 404 se a coleção sumiu.
  private soltarOsDesvinculados(lista: readonly ColecaoResumida[]): ReturnType<typeof reconciliar> {
    const r = reconciliar(lista, this.pastas(), this.vinculos.values());
    for (const chave of r.parar) {
      const v = this.vinculos.get(chave);
      if (v && v.colecao !== undefined && !v.fila.ocupada) this.soltar(v);
    }
    return r;
  }

  // Sincronização de fundo (vigia, subida do servidor, renomeação). Só com o
  // servidor no ar — uma mudança no arquivo não sobe o processo; a próxima
  // subida sincroniza —, só com o arquivo parado (puro/leitura) e só se a
  // coleção ainda estiver vinculada.
  private async sincronizarEmFundo(v: Vinculo): Promise<void> {
    const i = this.servidor.instancia;
    if (!i) return;
    let conteudo: string | undefined;
    try {
      conteudo = await v.leitor.ler();
    } catch (err) {
      // Apagado: nada a fazer (a coleção fica). Grande demais: a faixa diz.
      // Outro erro: só o log — a próxima mudança tenta de novo.
      if (arquivoSumiu(err)) return;
      this.servidor.log.warn(`ler ${v.uri.fsPath} para a coleção sincronizada: ${mensagem(err)}`);
      if (destinoDaFalhaDeFundo(err) === 'faixa') this.avisarFalha(v, err);
      return;
    }
    // Arquivo ainda mudando, ou com uma mudança mais nova agendada: a rodada
    // agendada lê de novo.
    if (conteudo === undefined) return;
    if (!precisaEnviar(v, v.ultimo.avisoSeRepetido(i, conteudo) !== undefined)) return;
    let lista;
    try {
      lista = await this.cliente(i).listar();
    } catch (err) {
      this.servidor.log.warn(`listar coleções sincronizadas: ${mensagem(err)}`);
      return;
    }
    const colecao = colecaoDoVinculo(lista, v);
    if (!colecao) {
      // Apagada ou desvinculada pela tela (ou por outro cliente da API).
      this.soltar(v);
      return;
    }
    v.colecao = colecao.id;
    // O arquivo mudou enquanto a lista vinha: o conteúdo lido já é velho, e a
    // rodada agendada leva o novo.
    if (v.adiador.pendente) return;
    try {
      await this.enviar(v, i, conteudo, false);
    } catch (err) {
      switch (destinoDaFalhaDeFundo(err)) {
        case 'soltar':
          // Apagada ou desvinculada entre a lista e o envio: o servidor não a
          // recriou (create: false), e o vínculo acaba aqui, como acima.
          this.soltar(v);
          return;
        case 'invalido':
          return; // a faixa já diz (enviar)
        case 'faixa':
          this.servidor.log.warn(`sincronizar ${v.uri.fsPath}: ${mensagem(err)}`);
          this.avisarFalha(v, err);
          return;
        case 'log':
          this.servidor.log.warn(`sincronizar ${v.uri.fsPath}: ${mensagem(err)}`);
      }
    }
  }

  // A falha que a faixa mostra até a próxima sincronização que der certo
  // (avisoDepoisDoSucesso): a coleção ficou como estava, e a pessoa precisa
  // saber que o arquivo parou de ser acompanhado.
  private avisarFalha(v: Vinculo, err: unknown): void {
    v.aviso = { tipo: 'erro', mensagem: textoDaFalha(err) };
    this.atualizarFaixa();
  }

  // O envio comum ao comando e ao fundo: manda, guarda o que voltou, avisa a
  // interface se algo mudou e atualiza a faixa. Lança a falha para quem
  // chamou decidir como contar à pessoa. Só o comando cria (criar); o fundo
  // só atualiza a coleção que existe.
  private async enviar(v: Vinculo, i: Instancia, conteudo: string, criar: boolean): Promise<ResultadoDaSincronizacao> {
    const pedido = pedidoDeSincronizacao(v, vscode.workspace.asRelativePath(v.uri), conteudo, criar);
    let r: ResultadoDaSincronizacao;
    try {
      r = await this.cliente(i).sincronizar(pedido);
    } catch (err) {
      if (err instanceof ErroDaApi && err.documentoInvalido) {
        // A coleção continua na última versão válida; a faixa da interface
        // diz por quê, e o mesmo conteúdo não vai de novo.
        v.ultimo.registrar(i, conteudo, 'invalido');
        v.aviso = { tipo: 'invalido', mensagem: textoDaFalha(err) };
        this.atualizarFaixa();
      }
      throw err;
    }
    v.ultimo.registrar(i, conteudo, '');
    // O servidor agora conhece a chave do pedido. Se o arquivo foi renomeado
    // de novo enquanto o pedido estava em voo, é ela que vai como
    // previousKey na próxima vez — senão a próxima criaria outra coleção.
    v.anterior = v.chave === pedido.key ? undefined : pedido.key;
    v.colecao = r.collection.id;
    v.aviso = avisoDepoisDoSucesso(v.aviso, r);
    this.atualizarFaixa();
    if (interfaceDeveRecarregar(r)) this.painel.colecaoMudou(r.collection.id, mudancasParaAInterface(r, !criar));
    const { added, updated, removed } = r.requests;
    this.servidor.log.info(
      `coleção sincronizada com ${v.uri.fsPath}: ${r.created ? 'criada' : r.unchanged ? 'sem mudança' : `${added} nova(s), ${updated} alterada(s), ${removed} removida(s)`}`,
    );
    for (const aviso of r.warnings) this.servidor.log.info(`aviso da sincronização de ${v.uri.fsPath}: ${aviso}`);
    return r;
  }

  private atualizarFaixa(): void {
    const linhas: string[] = [];
    for (const v of this.vinculos.values()) {
      if (!v.aviso || !v.ativo) continue;
      // Nome de arquivo, de fluxo e texto do servidor vêm de fora: passam por
      // semLinks como em toda mensagem da extensão.
      const arquivo = semLinks(vscode.workspace.asRelativePath(v.uri));
      if (v.aviso.tipo === 'invalido') {
        linhas.push(vscode.l10n.t('{0} has errors, and the synced collection keeps its last valid version: {1}', arquivo, semLinks(v.aviso.mensagem)));
      } else if (v.aviso.tipo === 'erro') {
        linhas.push(vscode.l10n.t('{0} could not be synced, and the synced collection stays as it was: {1}', arquivo, semLinks(v.aviso.mensagem)));
      } else {
        const fluxos = v.aviso.fluxos.map((f) => vscode.l10n.t('{0} ({1})', semLinks(f.flowName), String(f.steps))).join(', ');
        linhas.push(vscode.l10n.t('Requests removed from {0} were used by flows: {1}. Review those flows.', arquivo, fluxos));
      }
    }
    this.painel.avisar(juntarAvisos(linhas));
  }

  // Arquivo renomeado ou movido (inclusive dentro de uma pasta renomeada): o
  // vínculo segue o arquivo, e a próxima sincronização leva a chave antiga
  // como previousKey, para o servidor trocar a chave da MESMA coleção.
  private renomear(de: vscode.Uri, para: vscode.Uri): void {
    let mudou = false;
    for (const v of [...this.vinculos.values()]) {
      const depois = renomearVinculo(v, de.toString(), para.toString());
      if (!depois || this.vinculos.has(depois.chave)) continue;
      this.vinculos.delete(v.chave);
      v.mudarPara(depois.chave === para.toString() ? para : vscode.Uri.parse(depois.chave, true), depois.anterior);
      this.vinculos.set(v.chave, v);
      v.adiador.pedir();
      mudou = true;
    }
    if (mudou) this.mudouEmissor.fire();
  }
}
