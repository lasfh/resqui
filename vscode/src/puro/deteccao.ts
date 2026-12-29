// Detecção e agrupamento de documentos Swagger/OpenAPI sem biblioteca de YAML.
//
// A extensão só precisa de um palpite barato para listar os documentos e
// agrupar pares irmãos (.json, .yaml, .yml) da mesma API: quem valida o
// documento de verdade é o servidor, na hora de sincronizar (e responde 422
// quando o palpite errou).

/** Padrão de busca dos candidatos pelo nome do arquivo. */
export const PADRAO_DE_CANDIDATOS = '**/*{swagger,openapi,api-docs,apidocs}*.{json,yaml,yml}';

/**
 * Diretórios que nunca entram na busca: dependências e saídas de build
 * costumam trazer centenas de documentos de terceiros, que não são do projeto.
 */
export const PADRAO_DE_EXCLUSAO = '**/{node_modules,vendor,.git,dist,build,target}/**';

/** Teto de candidatos por nome numa varredura, para workspace grande não travar. */
export const MAXIMO_DE_CANDIDATOS = 50;

/**
 * Quanto do começo do arquivo é farejado. A chave de versão fica na raiz e
 * quase sempre nas primeiras linhas; 256 KiB cobre até quem a põe no fim de um
 * documento pequeno, sem ler um arquivo enorme inteiro.
 */
export const LIMITE_DO_FAREJO = 256 * 1024;

/** Formato do texto, deduzido da extensão do arquivo. */
export type Formato = 'json' | 'yaml';

// No YAML a chave precisa estar na coluna zero (raiz do documento); a versão
// pode vir entre aspas ou não. No JSON a coluna não diz nada (o arquivo pode
// estar minificado numa linha só), e o que diz se a chave é da raiz é a
// profundidade: quem cuida disso é chaveDeVersaoNaRaizJson.
const CHAVE_YAML = /^(openapi|swagger)\s*:\s*["']?\d/m;

/** formatoPeloNome deduz o formato pela extensão; undefined quando não é json/yaml. */
export function formatoPeloNome(nome: string): Formato | undefined {
  const minusculo = nome.toLowerCase();
  if (minusculo.endsWith('.json')) return 'json';
  if (minusculo.endsWith('.yaml') || minusculo.endsWith('.yml')) return 'yaml';
  return undefined;
}

/**
 * pareceDocumentoDeApi diz se o começo do texto tem cara de Swagger 2.0 ou
 * OpenAPI 3. Sem formato conhecido tenta os dois. Um arquivo .yaml também é
 * testado como JSON, porque JSON é YAML válido e há quem salve assim.
 */
export function pareceDocumentoDeApi(texto: string, formato?: Formato): boolean {
  let trecho = texto.length > LIMITE_DO_FAREJO ? texto.slice(0, LIMITE_DO_FAREJO) : texto;
  if (trecho.charCodeAt(0) === 0xfeff) trecho = trecho.slice(1);
  if (formato === 'json') return chaveDeVersaoNaRaizJson(trecho);
  return CHAVE_YAML.test(trecho) || chaveDeVersaoNaRaizJson(trecho);
}

/**
 * chaveDeVersaoNaRaizJson verifica se o objeto JSON raiz contém "openapi" ou
 * "swagger" com string iniciada por dígito. Faz varredura manual (sem
 * JSON.parse) porque recebe um prefixo de até LIMITE_DO_FAREJO, ignora
 * comentários jsonc e evita falsos positivos como dependências em package.json.
 */
export function chaveDeVersaoNaRaizJson(texto: string): boolean {
  const n = texto.length;
  let i = texto.charCodeAt(0) === 0xfeff ? 1 : 0;
  while (i < n && ehEspaco(texto[i])) i++;
  // Só objeto na raiz: um array de documentos, um texto solto ou um número
  // não são um documento OpenAPI.
  if (texto[i] !== '{') return false;

  let profundidade = 0;
  // No objeto raiz: a próxima string é uma chave (logo depois de "{" ou ",").
  let esperandoChave = false;
  // A chave da raiz que acabou de ser lida, à espera do ":".
  let chave: string | undefined;
  // Depois do ":" de "openapi"/"swagger" na raiz: o próximo valor é a versão.
  let esperandoVersao = false;

  for (; i < n; i++) {
    const c = texto[i];
    if (ehEspaco(c)) continue;
    if (c === '"') {
      const inicio = i + 1;
      let fim = inicio;
      while (fim < n && texto[fim] !== '"') fim += texto[fim] === '\\' ? 2 : 1;
      if (fim >= n) return false; // cortado no meio da string
      if (profundidade === 1) {
        if (esperandoVersao && fim > inicio && ehDigito(texto[inicio])) return true;
        if (esperandoChave) chave = texto.slice(inicio, fim);
      }
      esperandoChave = false;
      esperandoVersao = false;
      i = fim;
      continue;
    }
    if (c === '/' && (texto[i + 1] === '/' || texto[i + 1] === '*')) {
      const fim = texto[i + 1] === '/' ? texto.indexOf('\n', i + 2) : texto.indexOf('*/', i + 2);
      if (fim < 0) return false; // cortado no meio do comentário
      i = texto[i + 1] === '/' ? fim : fim + 1;
      continue;
    }
    // Qualquer outro valor depois do ":" (número, objeto, true) não é versão.
    esperandoVersao = false;
    if (c === '{' || c === '[') {
      profundidade++;
      esperandoChave = profundidade === 1;
    } else if (c === '}' || c === ']') {
      profundidade--;
      // O objeto raiz fechou sem a chave: o resto do texto não é dele.
      if (profundidade <= 0) return false;
    } else if (c === ',' && profundidade === 1) {
      esperandoChave = true;
      chave = undefined;
    } else if (c === ':' && profundidade === 1) {
      esperandoVersao = chave === 'openapi' || chave === 'swagger';
      chave = undefined;
    }
  }
  return false;
}

function ehEspaco(c: string): boolean {
  return c === ' ' || c === '\t' || c === '\n' || c === '\r';
}

function ehDigito(c: string): boolean {
  return c >= '0' && c <= '9';
}

/** Como um documento detectado aparece na árvore e na lista de escolha. */
export interface RotuloDoDocumento {
  /** O nome do arquivo. */
  rotulo: string;
  /** O diretório, relativo ao workspace; undefined para arquivo na raiz. */
  descricao: string | undefined;
}

/**
 * rotuloDoDocumento separa nome e diretório do caminho relativo retornado por
 * vscode.workspace.asRelativePath(uri), omitindo descrição na raiz.
 */
export function rotuloDoDocumento(relativo: string): RotuloDoDocumento {
  const barra = relativo.lastIndexOf('/');
  if (barra < 0) return { rotulo: relativo, descricao: undefined };
  return { rotulo: relativo.slice(barra + 1), descricao: relativo.slice(0, barra) || undefined };
}

/** Identificadores de linguagem do editor que valem a pena farejar. */
const LINGUAGENS = new Set(['json', 'jsonc', 'yaml']);

/**
 * deveFarejar diz se um documento aberto no editor merece o farejo: pela
 * linguagem que o editor atribuiu ou pela extensão do nome (um .yml pode estar
 * associado a outra linguagem por extensão de terceiros).
 */
export function deveFarejar(idDaLinguagem: string, nome: string): boolean {
  return LINGUAGENS.has(idDaLinguagem) || formatoPeloNome(nome) !== undefined;
}

/** Extensões de formato suportadas para agrupar pares da mesma API. */
export type ExtensaoDeFormato = 'json' | 'yaml' | 'yml';

/** Caminho sem a extensão de formato e a própria extensão normalizada. */
export interface PartesDoIrmao {
  base: string;
  extensao: ExtensaoDeFormato;
}

const SUFIXO_DE_FORMATO = /\.(json|yaml|yml)$/i;

/**
 * partesDoIrmao separa o caminho-base da extensão (.json, .yaml ou .yml).
 * Arquivos ocultos como ".json" ou "dir/.yaml" não têm nome-base e devolvem
 * undefined.
 */
export function partesDoIrmao(caminho: string): PartesDoIrmao | undefined {
  const m = SUFIXO_DE_FORMATO.exec(caminho);
  if (!m) return undefined;
  const base = caminho.slice(0, m.index);
  if (base === '' || base.endsWith('/')) return undefined;
  return { base, extensao: m[1].toLowerCase() as ExtensaoDeFormato };
}

/**
 * mesmoParDeFormato diz se dois caminhos são irmãos na mesma pasta, com o
 * mesmo nome-base e extensões de formato diferentes (.json vs .yaml/.yml).
 */
export function mesmoParDeFormato(a: string, b: string): boolean {
  if (a === b) return false;
  const pa = partesDoIrmao(a);
  const pb = partesDoIrmao(b);
  return pa !== undefined && pb !== undefined && pa.base === pb.base && pa.extensao !== pb.extensao;
}

/** prioridadeDoFormato define a preferência padrão entre irmãos: .json > .yaml > .yml. */
export function prioridadeDoFormato(caminho: string): number {
  const p = partesDoIrmao(caminho);
  if (!p) return 3;
  if (p.extensao === 'json') return 0;
  if (p.extensao === 'yaml') return 1;
  return 2;
}

/** Identidade leve de uma spec Swagger/OpenAPI para comparar pares irmãos. */
export interface IdentidadeDaSpec {
  protocolo?: 'openapi' | 'swagger';
  versaoSpec?: string;
  titulo?: string;
  versaoApi?: string;
  caminhos?: string[];
}

/**
 * extrairIdentidade lê protocolo, versão da spec, info.title, info.version e
 * chaves de paths (quando `completo` é true) sem dependências externas.
 */
export function extrairIdentidade(texto: string, formato?: Formato, completo = true): IdentidadeDaSpec {
  const semBom = texto.charCodeAt(0) === 0xfeff ? texto.slice(1) : texto;
  const aparado = semBom.trimStart();
  if (formato === 'json' || aparado.startsWith('{')) {
    return extrairIdentidadeJson(semBom, completo);
  }
  return extrairIdentidadeYaml(semBom, completo);
}

function extrairIdentidadeJson(texto: string, completo: boolean): IdentidadeDaSpec {
  try {
    const parsed: unknown = JSON.parse(texto);
    if (typeof parsed !== 'object' || parsed === null || Array.isArray(parsed)) return {};
    const doc = parsed as Record<string, unknown>;
    const id: IdentidadeDaSpec = {};
    const openapi = valorEscalarTexto(doc.openapi);
    const swagger = valorEscalarTexto(doc.swagger);
    if (openapi !== undefined && /^\d/.test(openapi)) {
      id.protocolo = 'openapi';
      id.versaoSpec = openapi;
    } else if (swagger !== undefined && /^\d/.test(swagger)) {
      id.protocolo = 'swagger';
      id.versaoSpec = swagger;
    }
    if (typeof doc.info === 'object' && doc.info !== null && !Array.isArray(doc.info)) {
      const info = doc.info as Record<string, unknown>;
      const titulo = valorEscalarTexto(info.title);
      const versaoApi = valorEscalarTexto(info.version);
      if (titulo !== undefined) id.titulo = titulo;
      if (versaoApi !== undefined) id.versaoApi = versaoApi;
    }
    if (completo && typeof doc.paths === 'object' && doc.paths !== null && !Array.isArray(doc.paths)) {
      id.caminhos = Object.keys(doc.paths as Record<string, unknown>).sort();
    }
    return id;
  } catch {
    return extrairIdentidadeJsonParcial(texto);
  }
}

function valorEscalarTexto(valor: unknown): string | undefined {
  if (typeof valor === 'string') return valor.trim();
  if (typeof valor === 'number' && Number.isFinite(valor)) return String(valor);
  return undefined;
}

// Scanner leve para JSON truncado (prefixo de até LIMITE_DO_FAREJO): lê apenas
// openapi/swagger na raiz e title/version dentro de info na raiz; caminhos fica undefined.
function extrairIdentidadeJsonParcial(texto: string): IdentidadeDaSpec {
  const n = texto.length;
  let i = 0;
  while (i < n && ehEspaco(texto[i])) i++;
  if (texto[i] !== '{') return {};

  const id: IdentidadeDaSpec = {};
  let profundidade = 0;
  let emInfo = false;
  let esperandoChave = false;
  let chave: string | undefined;
  let esperandoValor = false;
  let esperandoObjetoInfo = false;

  for (; i < n; i++) {
    const c = texto[i];
    if (ehEspaco(c)) continue;
    if (c === '"') {
      const lido = lerStringJson(texto, i);
      if (!lido) break;
      if (profundidade === 1) {
        if (esperandoValor && chave) {
          const val = lido.valor.trim();
          if ((chave === 'openapi' || chave === 'swagger') && /^\d/.test(val) && !id.protocolo) {
            id.protocolo = chave;
            id.versaoSpec = val;
          }
          chave = undefined;
        } else if (esperandoChave) {
          chave = lido.valor;
        }
      } else if (profundidade === 2 && emInfo) {
        if (esperandoValor && chave) {
          const val = lido.valor.trim();
          if (chave === 'title' && id.titulo === undefined) id.titulo = val;
          else if (chave === 'version' && id.versaoApi === undefined) id.versaoApi = val;
          chave = undefined;
        } else if (esperandoChave) {
          chave = lido.valor;
        }
      }
      esperandoChave = false;
      esperandoValor = false;
      esperandoObjetoInfo = false;
      i = lido.fim;
      continue;
    }
    if (c === '/' && (texto[i + 1] === '/' || texto[i + 1] === '*')) {
      const fim = texto[i + 1] === '/' ? texto.indexOf('\n', i + 2) : texto.indexOf('*/', i + 2);
      if (fim < 0) break;
      i = texto[i + 1] === '/' ? fim : fim + 1;
      continue;
    }
    if (c === '{' || c === '[') {
      profundidade++;
      if (profundidade === 2 && c === '{' && esperandoObjetoInfo) {
        emInfo = true;
        esperandoChave = true;
      } else if (profundidade === 1 && c === '{') {
        esperandoChave = true;
      } else {
        esperandoChave = false;
      }
      chave = undefined;
      esperandoValor = false;
      esperandoObjetoInfo = false;
    } else if (c === '}' || c === ']') {
      if (profundidade === 2 && emInfo) emInfo = false;
      profundidade--;
      esperandoChave = false;
      esperandoValor = false;
      esperandoObjetoInfo = false;
      chave = undefined;
      if (profundidade <= 0) break;
    } else if (c === ',') {
      esperandoChave = profundidade === 1 || (profundidade === 2 && emInfo);
      esperandoValor = false;
      esperandoObjetoInfo = false;
      chave = undefined;
    } else if (c === ':') {
      if (profundidade === 1) {
        esperandoObjetoInfo = chave === 'info';
        esperandoValor = chave === 'openapi' || chave === 'swagger';
      } else if (profundidade === 2 && emInfo) {
        esperandoValor = chave === 'title' || chave === 'version';
      } else {
        esperandoValor = false;
        esperandoObjetoInfo = false;
      }
    } else if (esperandoValor && chave && (ehDigito(c) || c === '-')) {
      let fim = i + 1;
      while (fim < n && /[0-9.eE+-]/.test(texto[fim])) fim++;
      const num = texto.slice(i, fim).trim();
      if (profundidade === 2 && emInfo) {
        if (chave === 'version' && id.versaoApi === undefined) id.versaoApi = num;
        else if (chave === 'title' && id.titulo === undefined) id.titulo = num;
      }
      esperandoValor = false;
      chave = undefined;
      i = fim - 1;
    } else {
      esperandoValor = false;
      esperandoObjetoInfo = false;
    }
  }
  return id;
}

function lerStringJson(texto: string, inicioAspa: number): { valor: string; fim: number } | undefined {
  const n = texto.length;
  let i = inicioAspa + 1;
  while (i < n && texto[i] !== '"') {
    i += texto[i] === '\\' ? 2 : 1;
  }
  if (i >= n) return undefined;
  try {
    return { valor: JSON.parse(texto.slice(inicioAspa, i + 1)) as string, fim: i };
  } catch {
    return { valor: texto.slice(inicioAspa + 1, i), fim: i };
  }
}

function extrairIdentidadeYaml(texto: string, completo: boolean): IdentidadeDaSpec {
  const id: IdentidadeDaSpec = {};
  const caminhos = new Set<string>();
  let viuPaths = false;
  let secao: 'info' | 'paths' | undefined;
  let recuoFilho: number | undefined;
  const linhas = texto.split(/\r?\n/);

  for (let idx = 0; idx < linhas.length; idx++) {
    const linha = linhas[idx];
    const aparada = linha.trim();
    if (aparada === '' || aparada.startsWith('#')) continue;
    const recuo = linha.length - linha.trimStart().length;
    if (recuo === 0) {
      if (aparada === '---') {
        if (idx === 0) continue;
        secao = undefined;
        recuoFilho = undefined;
        continue;
      }
      if (aparada === '...') break;
      secao = undefined;
      recuoFilho = undefined;
      const entrada = lerEntradaYaml(aparada);
      if (!entrada) continue;
      if (entrada.chave === 'openapi' || entrada.chave === 'swagger') {
        const val = desasparEscalarYaml(entrada.valor);
        if (val !== undefined && /^\d/.test(val)) {
          id.protocolo = entrada.chave;
          id.versaoSpec = val;
        }
      } else if (entrada.chave === 'info') {
        const resto = removerComentarioYaml(entrada.valor).trim();
        if (resto.startsWith('{') && resto.endsWith('}')) {
          lerInfoInlineYaml(resto, id);
        } else if (resto === '') {
          secao = 'info';
        }
      } else if (entrada.chave === 'paths') {
        const resto = removerComentarioYaml(entrada.valor).trim();
        if (resto === '{}') {
          viuPaths = true;
        } else if (resto === '') {
          secao = 'paths';
          viuPaths = true;
        }
      }
      continue;
    }

    if (!secao) continue;
    if (recuoFilho === undefined) recuoFilho = recuo;
    if (recuo < recuoFilho) {
      // Voltou para fora do bloco sem chegar na coluna 0 (ex.: YAML aninhado irregular).
      secao = undefined;
      recuoFilho = undefined;
      continue;
    }
    if (recuo > recuoFilho) continue;

    const entrada = lerEntradaYaml(aparada);
    if (!entrada) continue;
    if (secao === 'info') {
      if (entrada.chave === 'title') {
        const val = desasparEscalarYaml(entrada.valor);
        if (val !== undefined) id.titulo = val;
      } else if (entrada.chave === 'version') {
        const val = desasparEscalarYaml(entrada.valor);
        if (val !== undefined) id.versaoApi = val;
      }
    } else if (secao === 'paths' && completo) {
      caminhos.add(entrada.chave);
    }
  }

  if (completo && viuPaths) {
    id.caminhos = [...caminhos].sort();
  }
  return id;
}

function lerEntradaYaml(aparada: string): { chave: string; valor: string } | undefined {
  if (aparada.startsWith('"') || aparada.startsWith("'")) {
    const aspa = aparada[0];
    let i = 1;
    while (i < aparada.length) {
      if (aspa === '"' && aparada[i] === '\\') {
        i += 2;
        continue;
      }
      if (aspa === "'" && aparada[i] === "'" && aparada[i + 1] === "'") {
        i += 2;
        continue;
      }
      if (aparada[i] === aspa) break;
      i++;
    }
    if (i >= aparada.length) return undefined;
    const chaveBruta = aparada.slice(0, i + 1);
    const depois = aparada.slice(i + 1);
    const m = /^\s*:(?:\s+(.*))?$/.exec(depois);
    if (!m) return undefined;
    const chave = desasparEscalarYaml(chaveBruta) ?? aparada.slice(1, i);
    return { chave, valor: (m[1] ?? '').trim() };
  }
  // Bare key: para no primeiro ":" seguido de espaço ou fim da linha.
  const idx = aparada.search(/:(?:\s|$)/);
  if (idx <= 0) return undefined;
  const chave = aparada.slice(0, idx).trim();
  const valor = aparada.slice(idx + 1).trim();
  return chave === '' ? undefined : { chave, valor };
}

function lerInfoInlineYaml(mapa: string, id: IdentidadeDaSpec): void {
  const interior = mapa.slice(1, -1);
  const pares = dividirFluxoYaml(interior);
  for (const par of pares) {
    const entrada = lerEntradaYaml(par.trim());
    if (!entrada) continue;
    if (entrada.chave === 'title') {
      const val = desasparEscalarYaml(entrada.valor);
      if (val !== undefined) id.titulo = val;
    } else if (entrada.chave === 'version') {
      const val = desasparEscalarYaml(entrada.valor);
      if (val !== undefined) id.versaoApi = val;
    }
  }
}

function dividirFluxoYaml(texto: string): string[] {
  const partes: string[] = [];
  let inicio = 0;
  let aspa: '"' | "'" | undefined;
  for (let i = 0; i < texto.length; i++) {
    const c = texto[i];
    if (aspa) {
      if (aspa === '"' && c === '\\') {
        i++;
        continue;
      }
      if (aspa === "'" && c === "'" && texto[i + 1] === "'") {
        i++;
        continue;
      }
      if (c === aspa) aspa = undefined;
      continue;
    }
    if (c === '"' || c === "'") {
      aspa = c;
    } else if (c === ',') {
      partes.push(texto.slice(inicio, i));
      inicio = i + 1;
    }
  }
  partes.push(texto.slice(inicio));
  return partes;
}

function desasparEscalarYaml(bruto: string): string | undefined {
  const t = bruto.trim();
  if (t === '' || /^[|>][+-]?\d*(?:\s+#.*)?$/.test(t)) return undefined;
  if (t.startsWith('"')) {
    const lido = lerStringJson(t, 0);
    if (!lido) return undefined;
    const resto = t.slice(lido.fim + 1).trim();
    if (resto !== '' && !resto.startsWith('#')) return undefined;
    return lido.valor.trim();
  }
  if (t.startsWith("'")) {
    let i = 1;
    let valor = '';
    while (i < t.length) {
      if (t[i] === "'" && t[i + 1] === "'") {
        valor += "'";
        i += 2;
        continue;
      }
      if (t[i] === "'") {
        const resto = t.slice(i + 1).trim();
        if (resto !== '' && !resto.startsWith('#')) return undefined;
        return valor.trim();
      }
      valor += t[i];
      i++;
    }
    return undefined;
  }
  return removerComentarioYaml(t).trim();
}

function removerComentarioYaml(texto: string): string {
  const idx = texto.search(/\s+#/);
  return idx >= 0 ? texto.slice(0, idx) : texto;
}

function listasIguais(a: readonly string[], b: readonly string[]): boolean {
  if (a.length !== b.length) return false;
  for (let i = 0; i < a.length; i++) {
    if (a[i] !== b[i]) return false;
  }
  return true;
}

/**
 * identidadesCompativeis diz se dois arquivos irmãos descrevem a mesma API.
 * Campos ausentes num dos lados (ex.: arquivo truncado) não descartam o par;
 * divergência explícita em protocolo, versão, título ou rotas separa os dois.
 */
export function identidadesCompativeis(a: IdentidadeDaSpec, b: IdentidadeDaSpec): boolean {
  if (!a.protocolo || !b.protocolo) return false;
  if (a.protocolo !== b.protocolo) return false;
  if (a.versaoSpec !== undefined && b.versaoSpec !== undefined && a.versaoSpec !== b.versaoSpec) return false;
  if (a.titulo !== undefined && b.titulo !== undefined && a.titulo !== b.titulo) return false;
  if (a.versaoApi !== undefined && b.versaoApi !== undefined && a.versaoApi !== b.versaoApi) return false;
  if (a.caminhos !== undefined && b.caminhos !== undefined && !listasIguais(a.caminhos, b.caminhos)) return false;
  return true;
}

/** mesmaIdentidade compara igualdade exata entre duas identidades de spec. */
export function mesmaIdentidade(a: IdentidadeDaSpec | undefined, b: IdentidadeDaSpec | undefined): boolean {
  if (a === b) return true;
  if (!a || !b) return false;
  if (a.protocolo !== b.protocolo || a.versaoSpec !== b.versaoSpec || a.titulo !== b.titulo || a.versaoApi !== b.versaoApi) {
    return false;
  }
  if (a.caminhos === undefined || b.caminhos === undefined) return a.caminhos === b.caminhos;
  return listasIguais(a.caminhos, b.caminhos);
}

/** Documento detectado com a chave (URI) e a identidade extraída do arquivo. */
export interface DocumentoDetectado<T = string> {
  chave: string;
  valor: T;
  identidade: IdentidadeDaSpec;
}

/** Grupo de documentos irmãos equivalentes; `principal` aparece na árvore. */
export interface GrupoDeDocumento<T = string> {
  principal: DocumentoDetectado<T>;
  arquivos: DocumentoDetectado<T>[];
}

/**
 * agruparDocumentos junta irmãos (.json, .yaml, .yml) na mesma pasta com o
 * mesmo nome-base e specs compatíveis. Prioriza o arquivo já vinculado a uma
 * coleção sincronizada; sem vínculo, prefere .json > .yaml > .yml.
 * Dois irmãos já vinculados ficam separados para não esconder coleções duplicadas.
 */
export function agruparDocumentos<T>(
  documentos: readonly DocumentoDetectado<T>[],
  chavesVinculadas?: ReadonlySet<string>,
): GrupoDeDocumento<T>[] {
  const porBase = new Map<string, DocumentoDetectado<T>[]>();
  const semPar: GrupoDeDocumento<T>[] = [];
  for (const doc of documentos) {
    const partes = partesDoIrmao(doc.chave);
    if (!partes) {
      semPar.push({ principal: doc, arquivos: [doc] });
      continue;
    }
    const lista = porBase.get(partes.base);
    if (lista) lista.push(doc);
    else porBase.set(partes.base, [doc]);
  }

  const vinculados = chavesVinculadas ?? new Set<string>();
  const grupos: GrupoDeDocumento<T>[] = [...semPar];
  for (const candidatos of porBase.values()) {
    const ordenados = [...candidatos].sort((a, b) => {
      const av = vinculados.has(a.chave) ? 0 : 1;
      const bv = vinculados.has(b.chave) ? 0 : 1;
      if (av !== bv) return av - bv;
      const ap = prioridadeDoFormato(a.chave);
      const bp = prioridadeDoFormato(b.chave);
      if (ap !== bp) return ap - bp;
      return a.chave.localeCompare(b.chave);
    });

    const clusters: DocumentoDetectado<T>[][] = [];
    for (const cand of ordenados) {
      const extCand = partesDoIrmao(cand.chave)!.extensao;
      const candVinculado = vinculados.has(cand.chave);
      let destino: DocumentoDetectado<T>[] | undefined;
      for (const cluster of clusters) {
        const lider = cluster[0];
        if (candVinculado && vinculados.has(lider.chave)) continue;
        if (cluster.some((item) => partesDoIrmao(item.chave)!.extensao === extCand)) continue;
        if (!identidadesCompativeis(lider.identidade, cand.identidade)) continue;
        destino = cluster;
        break;
      }
      if (destino) destino.push(cand);
      else clusters.push([cand]);
    }
    for (const arquivos of clusters) {
      grupos.push({ principal: arquivos[0], arquivos });
    }
  }
  return grupos;
}

/**
 * descricaoDoGrupo monta a descrição exibida ao lado do nome do arquivo na
 * árvore e na lista de escolha, indicando formatos irmãos agrupados.
 */
export function descricaoDoGrupo(relativo: string, outrosFormatos: readonly ExtensaoDeFormato[]): string | undefined {
  const dir = rotuloDoDocumento(relativo).descricao;
  if (outrosFormatos.length === 0) return dir;
  const sufixo = `(+ ${outrosFormatos.map((ext) => `.${ext}`).join(', ')})`;
  return dir ? `${dir} ${sufixo}` : sufixo;
}
