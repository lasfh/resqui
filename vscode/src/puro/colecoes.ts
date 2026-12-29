// Cliente da API das coleções sincronizadas com um arquivo ("modo
// avançado"): POST /api/collections/sync e GET /api/collections.
// Desvincular (DELETE /api/collections/{id}/source) não está aqui: é a
// pessoa quem desvincula, pela tela; a extensão só fica sabendo (pela lista,
// ou pela mensagem collections-changed da página) e para de acompanhar.
//
// O conteúdo vai SEMPRE no corpo do pedido: o servidor não lê o disco, e o
// path é só o rótulo que a tela mostra. A chave (key) é a identidade do
// vínculo; a extensão usa o endereço do arquivo (Uri.toString()).

import { ErroDaApi, TETO_DO_DOCUMENTO, chamarApi, type Buscar, type DestinoDaApi } from './api';

/** Teto da chave no servidor, em bytes. */
export const TETO_DA_CHAVE = 2048;

/** Teto do rótulo (path) no servidor, em bytes. */
export const TETO_DO_CAMINHO = 1024;

/** O vínculo da coleção com o arquivo. */
export interface FonteDaColecao {
  key: string;
  path: string;
  syncedAt: string;
}

/** O que a extensão usa de uma coleção. */
export interface ColecaoResumida {
  id: string;
  name: string;
  /** Presente só na coleção sincronizada com um arquivo. */
  source?: FonteDaColecao;
}

/** Corpo do POST /api/collections/sync. */
export interface PedidoDeSincronizacao {
  key: string;
  /** O arquivo foi renomeado: a coleção que tinha esta chave passa a ter a nova. */
  previousKey?: string;
  path: string;
  content: string;
  /**
   * false proíbe criar: sem coleção com key nem com previousKey, o servidor
   * responde 404 e não grava nada. Ausente, cria. A sincronização de fundo
   * manda false; só o comando, que a pessoa pede, cria.
   */
  create?: boolean;
}

/** Fluxo com passos que apontavam para requisições que saíram do documento. */
export interface PassosOrfaos {
  flowId: string;
  flowName: string;
  steps: number;
}

/** Resposta do POST /api/collections/sync. */
export interface ResultadoDaSincronizacao {
  collection: ColecaoResumida;
  created: boolean;
  /** Conteúdo igual ao da última sincronização: nada foi escrito. */
  unchanged: boolean;
  requests: { added: number; updated: number; removed: number; total: number };
  folders: { added: number; removed: number; total: number };
  variablesAdded: string[];
  orphanFlowSteps: PassosOrfaos[];
  warnings: string[];
}

/** ClienteDeColecoes fala com um servidor específico (base + token daquela execução). */
export class ClienteDeColecoes {
  private readonly destino: DestinoDaApi;

  constructor(base: string, token: string, idioma: string, buscar: Buscar = fetch) {
    this.destino = { base, token, idioma, buscar };
  }

  /**
   * sincronizar cria ou atualiza a coleção do arquivo. 422 (documento
   * ilegível, ou que não é Swagger/OpenAPI) deixa a coleção como estava; a
   * mensagem do erro é a do servidor, no idioma pedido.
   */
  async sincronizar(pedido: PedidoDeSincronizacao): Promise<ResultadoDaSincronizacao> {
    // Conferir antes de mandar poupa serializar e transmitir 32 MiB só para
    // ouvir um 413; o servidor confere de novo do lado dele.
    if (Buffer.byteLength(pedido.content, 'utf8') > TETO_DO_DOCUMENTO) {
      throw new ErroDaApi(413, 'sincronizar coleção: documento maior que o limite de 32 MiB', 'local');
    }
    const dados = await chamarApi(this.destino, 'POST', '/api/collections/sync', 'sincronização da coleção', JSON.stringify(pedido));
    return lerResultado(dados);
  }

  /** listar devolve todas as coleções do banco desta execução. */
  async listar(): Promise<ColecaoResumida[]> {
    const dados = await chamarApi(this.destino, 'GET', '/api/collections', 'lista de coleções');
    if (!Array.isArray(dados)) throw new ErroDaApi(0, 'listar coleções: resposta não é uma lista', 'resposta');
    // Uma coleção estranha não derruba a lista: ela só fica de fora.
    return dados.flatMap((d) => {
      try {
        return [lerColecao(d)];
      } catch {
        return [];
      }
    });
  }

  /**
   * buscarRequisicaoPorChave consulta a árvore da coleção e devolve o id da
   * requisição cuja sourceKey casa com a operação pedida (CodeLens).
   */
  async buscarRequisicaoPorChave(colecaoId: string, sourceKey: string): Promise<string | undefined> {
    if (!idDeColecaoValido(colecaoId) || !sourceKey) return undefined;
    const dados = await chamarApi(
      this.destino,
      'GET',
      `/api/collections/${encodeURIComponent(colecaoId)}/tree`,
      'árvore da coleção',
    );
    return acharPorSourceKey(dados, sourceKey);
  }
}

function acharPorSourceKey(nos: unknown, sourceKey: string): string | undefined {
  if (!Array.isArray(nos)) return undefined;
  for (const bruto of nos) {
    if (!bruto || typeof bruto !== 'object') continue;
    const n = bruto as Record<string, unknown>;
    if (n.type === 'request' && n.sourceKey === sourceKey && idDeColecaoValido(n.id)) {
      return n.id;
    }
    const achado = acharPorSourceKey(n.children, sourceKey);
    if (achado) return achado;
  }
  return undefined;
}

// O id vai para o endereço da interface (?collection=) e para a mensagem à
// página: só o alfabeto dos ids do resqui, que não precisa de escape.
const ID_VALIDO = /^[A-Za-z0-9_-]{1,128}$/;

/** idDeColecaoValido diz se o texto pode ser id de coleção no endereço e nas mensagens. */
export function idDeColecaoValido(id: unknown): id is string {
  return typeof id === 'string' && ID_VALIDO.test(id);
}

const texto = (v: unknown) => (typeof v === 'string' ? v : '');
const numero = (v: unknown) => (typeof v === 'number' && Number.isFinite(v) ? v : 0);

function lerColecao(dados: unknown): ColecaoResumida {
  const d = (dados ?? {}) as Record<string, unknown>;
  if (!idDeColecaoValido(d.id)) throw new ErroDaApi(0, 'ler coleção: id ausente ou inválido', 'resposta');
  const colecao: ColecaoResumida = { id: d.id, name: texto(d.name) };
  const s = d.source as Record<string, unknown> | null | undefined;
  if (s && typeof s === 'object' && typeof s.key === 'string' && s.key !== '') {
    colecao.source = { key: s.key, path: texto(s.path), syncedAt: texto(s.syncedAt) };
  }
  return colecao;
}

function lerResultado(dados: unknown): ResultadoDaSincronizacao {
  const d = (dados ?? {}) as Record<string, unknown>;
  const req = (d.requests ?? {}) as Record<string, unknown>;
  const pastas = (d.folders ?? {}) as Record<string, unknown>;
  const lista = (v: unknown) => (Array.isArray(v) ? v : []);
  return {
    collection: lerColecao(d.collection),
    created: d.created === true,
    unchanged: d.unchanged === true,
    requests: { added: numero(req.added), updated: numero(req.updated), removed: numero(req.removed), total: numero(req.total) },
    folders: { added: numero(pastas.added), removed: numero(pastas.removed), total: numero(pastas.total) },
    variablesAdded: lista(d.variablesAdded).filter((v): v is string => typeof v === 'string'),
    orphanFlowSteps: lista(d.orphanFlowSteps).flatMap((o) => {
      const f = (o ?? {}) as Record<string, unknown>;
      const passos = numero(f.steps);
      return passos > 0 ? [{ flowId: texto(f.flowId), flowName: texto(f.flowName), steps: passos }] : [];
    }),
    warnings: lista(d.warnings).filter((v): v is string => typeof v === 'string'),
  };
}
