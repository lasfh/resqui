// Decisões das coleções sincronizadas com um arquivo: o que
// sincronizar, quando e com que chave. Tudo aqui é puro; a camada do editor
// (editor/vinculadas.ts) só lê o disco, vigia os arquivos e chama a API.
//
// A regra que atravessa tudo: a extensão nunca recria sozinha uma coleção
// que a pessoa apagou ou desvinculou pela tela. Por isso uma sincronização
// de fundo só acontece para uma coleção que a lista do servidor ainda mostra
// vinculada àquele arquivo; só o comando "Abrir documento de API", que a
// pessoa pediu, cria.

import type { MudancasDaColecao } from './aba';
import { TETO_DA_CHAVE, TETO_DO_CAMINHO, type ColecaoResumida, type PassosOrfaos, type PedidoDeSincronizacao, type ResultadoDaSincronizacao } from './colecoes';
import { mesmoParDeFormato, prioridadeDoFormato } from './deteccao';
import { ErroDaApi } from './api';

/** O que a extensão sabe de um arquivo vinculado. */
export interface EstadoDoVinculo {
  /** Endereço atual do arquivo (Uri.toString()): a key do servidor. */
  chave: string;
  /**
   * Chave que o servidor ainda conhece, quando o arquivo foi renomeado e a
   * troca ainda não chegou lá (vai como previousKey).
   */
  anterior?: string;
}

/**
 * chaveDentroDasPastas diz se a chave é um arquivo dentro de uma das pastas
 * do workspace. A chave vem do banco, que pode ser compartilhado entre
 * workspaces (resqui.databasePath) ou ter sido escrito por outro cliente da
 * API: um arquivo fora das pastas não é deste projeto, e a extensão não o lê
 * nem o vigia. Segmento "." ou ".." (mesmo codificado) não passa: com ele um
 * prefixo de pasta não diria nada sobre onde o arquivo está.
 */
export function chaveDentroDasPastas(chave: string, pastas: readonly string[]): boolean {
  if (chave.includes('?') || chave.includes('#')) return false;
  for (const pasta of pastas) {
    const base = pasta.endsWith('/') ? pasta : pasta + '/';
    if (!chave.startsWith(base) || chave.length === base.length) continue;
    let segmentos: string[];
    try {
      segmentos = chave.slice(base.length).split('/').map(decodeURIComponent);
    } catch {
      return false;
    }
    return segmentos.every((s) => s !== '' && s !== '.' && s !== '..' && !s.includes('/') && !s.includes('\\'));
  }
  return false;
}

/** colecaoDoVinculo acha, na lista do servidor, a coleção ainda vinculada ao arquivo. */
export function colecaoDoVinculo(lista: readonly ColecaoResumida[], v: EstadoDoVinculo): ColecaoResumida | undefined {
  return (
    lista.find((c) => c.source?.key === v.chave) ?? (v.anterior !== undefined ? lista.find((c) => c.source?.key === v.anterior) : undefined)
  );
}

/**
 * colecoesIrmasVinculadas devolve as coleções vinculadas a arquivos irmãos
 * (.json, .yaml, .yml com mesmo nome-base na mesma pasta), ordenadas por
 * prioridade de formato (.json > .yaml > .yml) e depois pela chave.
 */
export function colecoesIrmasVinculadas(lista: readonly ColecaoResumida[], chave: string): ColecaoResumida[] {
  return lista
    .filter((c) => {
      const k = c.source?.key;
      return k !== undefined && mesmoParDeFormato(k, chave);
    })
    .sort((a, b) => {
      const ka = a.source!.key;
      const kb = b.source!.key;
      const dp = prioridadeDoFormato(ka) - prioridadeDoFormato(kb);
      return dp !== 0 ? dp : ka.localeCompare(kb);
    });
}

/** O que fazer com os vínculos depois de ler a lista de coleções. */
export interface Reconciliacao {
  /** Coleções vinculadas a arquivos do workspace que a extensão ainda não acompanha. */
  acompanhar: { chave: string; id: string }[];
  /** Vínculos cuja coleção sumiu da lista ou foi desvinculada: param de ser vigiados. */
  parar: string[];
}

/**
 * reconciliar compara a lista do servidor (a cada subida dele) com os
 * vínculos que a extensão acompanha. A lista é a fonte da verdade: o que não
 * está nela vinculado não é sincronizado, e o que está, dentro das pastas do
 * workspace, passa a ser (se o arquivo existir — isso a camada do editor
 * confere).
 */
export function reconciliar(
  lista: readonly ColecaoResumida[],
  pastas: readonly string[],
  vinculos: Iterable<EstadoDoVinculo>,
): Reconciliacao {
  const conhecidas = new Set<string>();
  const parar: string[] = [];
  for (const v of vinculos) {
    conhecidas.add(v.chave);
    if (v.anterior !== undefined) conhecidas.add(v.anterior);
    if (!colecaoDoVinculo(lista, v)) parar.push(v.chave);
  }
  const acompanhar: { chave: string; id: string }[] = [];
  const vistas = new Set<string>();
  for (const c of lista) {
    const chave = c.source?.key;
    if (!chave || conhecidas.has(chave) || vistas.has(chave) || !chaveDentroDasPastas(chave, pastas)) continue;
    vistas.add(chave);
    acompanhar.push({ chave, id: c.id });
  }
  return { acompanhar, parar };
}

/**
 * chaveDepoisDeRenomear diz para onde foi um arquivo quando "de" virou
 * "para": o próprio arquivo, ou uma pasta que o contém (renomear a pasta
 * move tudo o que está dentro). undefined: o arquivo não foi afetado.
 */
export function chaveDepoisDeRenomear(chave: string, de: string, para: string): string | undefined {
  if (chave === de) return para;
  const pasta = de.endsWith('/') ? de : de + '/';
  if (!chave.startsWith(pasta)) return undefined;
  return (para.endsWith('/') ? para : para + '/') + chave.slice(pasta.length);
}

/**
 * renomearVinculo devolve o vínculo depois da renomeação, ou undefined se ele
 * não foi afetado. A chave anterior que vai ao servidor é a que ELE conhece:
 * renomear duas vezes antes de a primeira chegar lá (servidor parado) ainda
 * manda a original.
 */
export function renomearVinculo(v: EstadoDoVinculo, de: string, para: string): EstadoDoVinculo | undefined {
  const nova = chaveDepoisDeRenomear(v.chave, de, para);
  if (nova === undefined || nova === v.chave) return undefined;
  const anterior = v.anterior ?? v.chave;
  return anterior === nova ? { chave: nova } : { chave: nova, anterior };
}

/** chaveCabe diz se a chave cabe no teto do servidor. */
export function chaveCabe(chave: string): boolean {
  return chave !== '' && Buffer.byteLength(chave, 'utf8') <= TETO_DA_CHAVE;
}

/**
 * rotuloDoCaminho cabe o caminho no teto do servidor cortando o começo: o
 * fim (o nome do arquivo) é o que identifica o documento na tela.
 */
export function rotuloDoCaminho(caminho: string, teto = TETO_DO_CAMINHO): string {
  if (Buffer.byteLength(caminho, 'utf8') <= teto) return caminho;
  const reticencias = '…';
  const limite = teto - Buffer.byteLength(reticencias, 'utf8');
  const letras = [...caminho];
  let bytes = 0;
  let inicio = letras.length;
  while (inicio > 0) {
    const b = Buffer.byteLength(letras[inicio - 1], 'utf8');
    if (bytes + b > limite) break;
    bytes += b;
    inicio--;
  }
  return reticencias + letras.slice(inicio).join('');
}

/**
 * pedidoDeSincronizacao monta o corpo do POST para o estado do vínculo. Sem
 * `criar` (a sincronização de fundo), o pedido leva `create: false`: a lista
 * conferida antes do envio pode ter ficado velha — a pessoa apagou a coleção
 * pela tela nesse meio-tempo —, e é o servidor, na mesma transação que
 * procura a coleção, quem garante que ela não volta.
 */
export function pedidoDeSincronizacao(v: EstadoDoVinculo, caminho: string, conteudo: string, criar: boolean): PedidoDeSincronizacao {
  const pedido: PedidoDeSincronizacao = { key: v.chave, path: rotuloDoCaminho(caminho), content: conteudo };
  if (v.anterior !== undefined && v.anterior !== v.chave) pedido.previousKey = v.anterior;
  if (!criar) pedido.create = false;
  return pedido;
}

/**
 * precisaEnviar decide se o conteúdo vai ao servidor em segundo plano. Ignora
 * conteúdo repetido, exceto quando há troca de chave pendente ou erro anterior
 * na faixa (que não é registrado como último envio e precisa ser limpo).
 */
export function precisaEnviar(v: EstadoDoVinculo & { aviso?: AvisoDoVinculo }, repetido: boolean): boolean {
  return v.anterior !== undefined || v.aviso?.tipo === 'erro' || !repetido;
}

/** interfaceDeveRecarregar: a sincronização mudou algo que a interface mostra. */
export function interfaceDeveRecarregar(r: ResultadoDaSincronizacao): boolean {
  return !r.unchanged;
}

/**
 * mudancasParaAInterface são as contagens que vão no collection-changed: só
 * nas sincronizações de fundo (a pessoa não pediu, e a interface diz que a
 * coleção acompanhou o arquivo) e só quando algo mudou. O que o servidor
 * mandou fora de inteiro ≥ 0 vira zero — a página confere de novo.
 */
export function mudancasParaAInterface(r: ResultadoDaSincronizacao, deFundo: boolean): MudancasDaColecao | undefined {
  if (!deFundo || r.unchanged) return undefined;
  const contagem = (n: number) => (Number.isSafeInteger(n) && n >= 0 ? n : 0);
  return { added: contagem(r.requests.added), updated: contagem(r.requests.updated), removed: contagem(r.requests.removed) };
}

/**
 * binarioSemSincronizacao diz se a falha do comando é de um resqui antigo sem
 * suporte a sincronização: ele não conhece POST /api/collections/sync e responde
 * 405 (a rota cai em /api/collections/{id}, que não aceita POST) ou 404. O
 * comando nunca manda create: false, então um 404 do servidor novo não chega
 * aqui. Na sincronização de fundo o 404 é outra coisa (a coleção sumiu).
 */
export function binarioSemSincronizacao(err: unknown): boolean {
  return err instanceof ErroDaApi && (err.origem === 'servidor' || err.origem === 'status') && (err.status === 404 || err.status === 405);
}

/** O que a sincronização de fundo faz com uma falha. */
export type DestinoDaFalha =
  /** A coleção foi apagada ou desvinculada (404 com create: false): o vínculo acaba. */
  | 'soltar'
  /** Documento inválido (422): já foi para a faixa no envio. */
  | 'invalido'
  /** O servidor respondeu com outro erro (409, 413, 500…): a faixa diz, com a mensagem dele. */
  | 'faixa'
  /** Rede, prazo, leitura do disco: só o log — a próxima mudança ou subida tenta de novo. */
  | 'log';

/**
 * destinoDaFalhaDeFundo classifica falhas da sincronização de fundo. Erros
 * HTTP diferentes de 404/422 (ex.: 409, 500) e 413 vão para a faixa para que o
 * usuário saiba que a coleção parou de acompanhar o arquivo.
 */
export function destinoDaFalhaDeFundo(err: unknown): DestinoDaFalha {
  if (!(err instanceof ErroDaApi)) return 'log';
  if (err.origem === 'servidor' && err.status === 404) return 'soltar';
  if (err.documentoInvalido) return 'invalido';
  if (err.status === 413 || err.origem === 'servidor' || err.origem === 'status') return 'faixa';
  return 'log';
}

/** Aviso que um vínculo deixa na faixa da aba da interface. */
export type AvisoDoVinculo =
  | { tipo: 'invalido'; mensagem: string }
  | { tipo: 'erro'; mensagem: string }
  | { tipo: 'orfaos'; fluxos: PassosOrfaos[] };

/**
 * avisoDepoisDoSucesso decide o aviso que fica depois de uma sincronização
 * aceita. Passos órfãos são notícia daquela sincronização e ficam até a
 * próxima que mude algo (uma sem mudança não diz que o problema passou); o
 * aviso de documento inválido e o de erro do servidor saem assim que uma
 * sincronização dá certo.
 */
export function avisoDepoisDoSucesso(atual: AvisoDoVinculo | undefined, r: ResultadoDaSincronizacao): AvisoDoVinculo | undefined {
  if (r.orphanFlowSteps.length > 0) return { tipo: 'orfaos', fluxos: r.orphanFlowSteps };
  if (r.unchanged && atual?.tipo === 'orfaos') return atual;
  return undefined;
}

/** juntarAvisos monta o texto da faixa: um aviso por linha, sem repetir. */
export function juntarAvisos(avisos: Iterable<string>): string {
  return [...new Set([...avisos].filter((a) => a !== ''))].join('\n');
}
