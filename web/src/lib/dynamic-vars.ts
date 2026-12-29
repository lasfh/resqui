/**
 * As variáveis dinâmicas do Postman — `{{$guid}}`, `{{$timestamp}}`, a família
 * `$random...` —, com o `$` que faz parte do nome, e o que a interface diz de
 * cada uma no balão de sugestão e na dica do realce.
 *
 * Quem gera os valores é o servidor, a cada ocorrência (`internal/domain/variable`); a
 * fonte dos NOMES é `GET /api/variables/dynamic`, que devolve o que o servidor
 * de fato sabe gerar. Esta tabela guarda só o que a API não manda — categoria
 * e um exemplo; a descrição vem do dicionário do idioma em vigor — e serve de
 * lista enquanto a resposta não chega. Um nome que o servidor mande e não
 * esteja aqui continua valendo: aparece com uma descrição genérica
 * (`dinamicasDoServidor`). Diferenciam maiúsculas: `$randomIP` existe,
 * `$randomIp` não.
 *
 * As descrições seguem o idioma da interface, mas os valores gerados são em
 * inglês, como no Postman: é o vocabulário do faker que ele usa, e trocá-lo
 * mudaria o que uma coleção importada envia.
 */

// A extensão vai escrita porque os testes carregam este módulo direto pelo Node.
import { textos, type Textos } from '../i18n/index.ts'

/**
 * As 17 categorias da documentação do Postman, na ordem dela. São
 * identificadores, e não texto de tela: a interface agrupa por elas mas não as
 * escreve, e por isso elas não passam pelo dicionário.
 */
export type CategoriaDinamica =
  | 'comuns'
  | 'textoNumerosECores'
  | 'internet'
  | 'nomes'
  | 'profissao'
  | 'localizacao'
  | 'imagens'
  | 'financas'
  | 'negocios'
  | 'slogans'
  | 'bancosDeDados'
  | 'datas'
  | 'dominios'
  | 'arquivos'
  | 'lojas'
  | 'gramatica'
  | 'loremIpsum'

/**
 * Uma variável dinâmica e o que se diz dela a quem vai usá-la, no idioma em
 * vigor quando foi montada: monte de novo (`descreverDinamica`,
 * `dinamicasDoServidor`) a cada desenho, em vez de guardar.
 */
export interface VariavelDinamica {
  /** O nome com o `$`, como se escreve entre as chaves. */
  name: string
  /** `'outras'` para o nome que o servidor gera e esta tabela não conhece. */
  categoria: CategoriaDinamica | 'outras'
  /** O que o valor é, numa frase curta. */
  descricao: string
  /** Um valor que ela poderia gerar. Vazio quando não cabe numa linha. */
  exemplo: string
}

/**
 * Os nomes que a tabela conhece. Vêm das chaves do dicionário: assim o
 * compilador acusa a dinâmica que entrar na tabela sem descrição — e, pelo
 * tipo dos outros idiomas, sem tradução.
 */
type NomeDinamico = keyof Textos['variaveis']['dinamicas']['descricoes']

type Linha = readonly [nome: NomeDinamico, exemplo: string]

/**
 * A tabela, por categoria. Escrita como lista de pares, e não de objetos, para
 * caber na tela: são 118 linhas, conferidas contra `variable.DynamicNames()` pelo teste em tests/variables.
 */
const TABELA: readonly (readonly [CategoriaDinamica, readonly Linha[]])[] = [
  [
    'comuns',
    [
      ['$guid', '611c2e81-2ccb-42d8-9ddc-2d0bfa65c1b4'],
      ['$timestamp', '1797005892'],
      ['$isoTimestamp', '2026-12-11T16:18:11.521Z'],
      ['$randomUUID', '6929bb52-3ab2-448a-9796-d6480ecad36b'],
    ],
  ],
  [
    'textoNumerosECores',
    [
      ['$randomAlphaNumeric', 'y'],
      ['$randomBoolean', 'true'],
      ['$randomInt', '802'],
      ['$randomColor', 'sky blue'],
      ['$randomHexColor', '#47594a'],
      ['$randomAbbreviation', 'JSON'],
    ],
  ],
  [
    'internet',
    [
      ['$randomIP', '241.102.234.100'],
      ['$randomIPV6', 'dbe2:7ae6:119b:c161:11c8:2af4:5b3e:3c0a'],
      ['$randomMACAddress', '33:d4:68:5f:b4:c7'],
      ['$randomPassword', 't9iXe7COoDKv8k3'],
      ['$randomLocale', 'ny'],
      ['$randomUserAgent', 'Mozilla/5.0 (Windows NT 6.1; Win64; x64; rv:13.6) Gecko/20100101 Firefox/13.6.3'],
      ['$randomProtocol', 'https'],
      ['$randomSemver', '7.0.5'],
    ],
  ],
  [
    'nomes',
    [
      ['$randomFirstName', 'Ethan'],
      ['$randomLastName', 'Schaden'],
      ['$randomFullName', 'Jonathon Kunze'],
      ['$randomNamePrefix', 'Dr.'],
      ['$randomNameSuffix', 'PhD'],
    ],
  ],
  [
    'profissao',
    [
      ['$randomJobDescriptor', 'Forward'],
      ['$randomJobArea', 'Mobility'],
      ['$randomJobType', 'Supervisor'],
      ['$randomJobTitle', 'Senior Accounts Engineer'],
    ],
  ],
  [
    'localizacao',
    [
      ['$randomPhoneNumber', '494-261-3424'],
      ['$randomPhoneNumberExt', '27-199-983-3864'],
      ['$randomCity', 'East Ryan'],
      ['$randomStreetName', 'Mckenna Pines'],
      ['$randomStreetAddress', '5742 Harvey Streets'],
      ['$randomCountry', 'Kazakhstan'],
      ['$randomCountryCode', 'CV'],
      ['$randomLatitude', '-27.3644'],
      ['$randomLongitude', '40.6609'],
    ],
  ],
  [
    'imagens',
    [
      ['$randomAvatarImage', 'https://avatars.githubusercontent.com/u/48213377'],
      ['$randomImageUrl', 'http://placeimg.com/640/480'],
      ['$randomAbstractImage', 'http://placeimg.com/640/480/abstract'],
      ['$randomAnimalsImage', 'http://placeimg.com/640/480/animals'],
      ['$randomBusinessImage', 'http://placeimg.com/640/480/business'],
      ['$randomCatsImage', 'http://placeimg.com/640/480/cats'],
      ['$randomCityImage', 'http://placeimg.com/640/480/city'],
      ['$randomFoodImage', 'http://placeimg.com/640/480/food'],
      ['$randomNightlifeImage', 'http://placeimg.com/640/480/nightlife'],
      ['$randomFashionImage', 'http://placeimg.com/640/480/fashion'],
      ['$randomPeopleImage', 'http://placeimg.com/640/480/people'],
      ['$randomNatureImage', 'http://placeimg.com/640/480/nature'],
      ['$randomSportsImage', 'http://placeimg.com/640/480/sports'],
      ['$randomTransportImage', 'http://placeimg.com/640/480/transport'],
      ['$randomImageDataUri', 'data:image/svg+xml;charset=UTF-8,%3Csvg…'],
    ],
  ],
  [
    'financas',
    [
      ['$randomBankAccount', '59454073'],
      ['$randomBankAccountName', 'Home Loan Account'],
      ['$randomCreditCardMask', '3622'],
      ['$randomBankAccountBic', 'EZIAUGJ1'],
      ['$randomBankAccountIban', 'GB32XWTM53912468175394'],
      ['$randomTransactionType', 'invoice'],
      ['$randomCurrencyCode', 'CDF'],
      ['$randomCurrencyName', 'CFP Franc'],
      ['$randomCurrencySymbol', '£'],
      ['$randomBitcoin', '1F8hTqmTWn3vWYxmNkGXyGEUUBdn9MV3'],
    ],
  ],
  [
    'negocios',
    [
      ['$randomCompanyName', 'Grady LLC'],
      ['$randomCompanySuffix', 'Inc'],
      ['$randomBs', 'e-enable cross-media architectures'],
      ['$randomBsBuzz', 'repurpose'],
      ['$randomBsAdjective', 'viral'],
      ['$randomBsNoun', 'markets'],
    ],
  ],
  [
    'slogans',
    [
      ['$randomCatchPhrase', 'Future-proofed heuristic open architecture'],
      ['$randomCatchPhraseAdjective', 'Self-enabling'],
      ['$randomCatchPhraseDescriptor', 'bandwidth-monitored'],
      ['$randomCatchPhraseNoun', 'analyzer'],
    ],
  ],
  [
    'bancosDeDados',
    [
      ['$randomDatabaseColumn', 'updatedAt'],
      ['$randomDatabaseType', 'tinyint'],
      ['$randomDatabaseCollation', 'utf8_bin'],
      ['$randomDatabaseEngine', 'InnoDB'],
    ],
  ],
  [
    'datas',
    [
      ['$randomDateFuture', 'Tue Mar 16 2027 13:13:50 GMT+0000 (Coordinated Universal Time)'],
      ['$randomDatePast', 'Sun Jun 21 2026 04:02:17 GMT+0000 (Coordinated Universal Time)'],
      ['$randomDateRecent', 'Fri Dec 11 2026 02:41:09 GMT+0000 (Coordinated Universal Time)'],
      ['$randomWeekday', 'Thursday'],
      ['$randomMonth', 'February'],
    ],
  ],
  [
    'dominios',
    [
      ['$randomDomainSuffix', 'org'],
      ['$randomDomainWord', 'wilhelmine'],
      ['$randomDomainName', 'gracie.biz'],
      ['$randomUrl', 'https://anais.net'],
      ['$randomUserName', 'Jarrell.Gutkowski'],
      ['$randomEmail', 'Pablo62@gmail.com'],
      ['$randomExampleEmail', 'Talon28@example.com'],
    ],
  ],
  [
    'arquivos',
    [
      ['$randomFileExt', 'war'],
      ['$randomFileType', 'audio'],
      ['$randomMimeType', 'application/x-font-otf'],
      ['$randomCommonFileType', 'image'],
      ['$randomCommonFileExt', 'png'],
      ['$randomFileName', 'soft_keyboard.dxf'],
      ['$randomCommonFileName', 'well_modulated.mp4'],
      ['$randomDirectoryPath', '/usr/local/bin'],
      ['$randomFilePath', '/home/user/handmade_chips.cpio'],
    ],
  ],
  [
    'lojas',
    [
      ['$randomPrice', '531.55'],
      ['$randomProduct', 'Shoes'],
      ['$randomProductAdjective', 'Tasty'],
      ['$randomProductMaterial', 'Steel'],
      ['$randomProductName', 'Handmade Concrete Tuna'],
      ['$randomDepartment', 'Tools'],
    ],
  ],
  [
    'gramatica',
    [
      ['$randomNoun', 'matrix'],
      ['$randomVerb', 'synthesize'],
      ['$randomIngverb', 'navigating'],
      ['$randomAdjective', 'auxiliary'],
      ['$randomWord', 'withdrawal'],
      ['$randomWords', 'Samoa sticky copying Grocery'],
      ['$randomPhrase', 'We need to parse the virtual SQL driver!'],
    ],
  ],
  [
    'loremIpsum',
    [
      ['$randomLoremWord', 'est'],
      ['$randomLoremWords', 'vel repellat nobis'],
      ['$randomLoremSlug', 'eos-aperiam-accusamus'],
      ['$randomLoremSentence', 'Molestias consequuntur nisi non quod.'],
      ['$randomLoremSentences', ''],
      ['$randomLoremParagraph', ''],
      // As duas que quebram linha: dentro de uma string JSON, invalidam o corpo.
      ['$randomLoremParagraphs', ''],
      ['$randomLoremLines', ''],
      ['$randomLoremText', ''],
    ],
  ],
]

/** Uma dinâmica conhecida, sem o texto: o que não muda com o idioma. */
interface Conhecida {
  name: NomeDinamico
  categoria: CategoriaDinamica
  exemplo: string
}

const CONHECIDAS: readonly Conhecida[] = TABELA.flatMap(([categoria, linhas]) =>
  linhas.map(([name, exemplo]) => ({ name, categoria, exemplo })),
)

/**
 * Só os nomes, na ordem das categorias. É a lista de reserva do contexto de
 * variáveis enquanto `GET /api/variables/dynamic` não respondeu, e precisa
 * casar com `variable.DynamicNames()` do lado Go.
 */
export const VARIAVEIS_DINAMICAS: readonly string[] = CONHECIDAS.map((d) => d.name)

const POR_NOME: ReadonlyMap<string, Conhecida> = new Map(CONHECIDAS.map((d) => [d.name, d]))

/** A dinâmica com a descrição no idioma em vigor. */
function comDescricao(d: Conhecida, t: Textos): VariavelDinamica {
  return { ...d, descricao: t.variaveis.dinamicas.descricoes[d.name] }
}

/**
 * Todas as dinâmicas conhecidas pela interface, na ordem das categorias, com
 * a descrição no idioma de `t` — por padrão, o em vigor. É função, e não
 * lista pronta, porque a descrição muda quando o idioma muda.
 */
export function dinamicasConhecidas(t: Textos = textos()): VariavelDinamica[] {
  return CONHECIDAS.map((d) => comDescricao(d, t))
}

/**
 * O que a interface sabe da dinâmica de nome `nome`, no idioma de `t` (por
 * padrão, o em vigor); undefined se não for uma. Um componente passa o
 * `useTextos()` dele, para a descrição acompanhar a troca de idioma.
 */
export function descreverDinamica(nome: string, t: Textos = textos()): VariavelDinamica | undefined {
  const d = POR_NOME.get(nome)
  return d && comDescricao(d, t)
}

/**
 * Junta a lista de nomes que o servidor mandou com as descrições daqui. Vale
 * a lista do servidor — é ele quem gera —, na ordem das categorias; o nome que
 * esta tabela não conhece vai para o fim, em `'outras'`, e o que ela conhece e
 * o servidor não mandou fica de fora, porque iria literal na requisição. As
 * descrições saem no idioma de `t`, por padrão o em vigor.
 */
export function dinamicasDoServidor(nomes: readonly string[], t: Textos = textos()): VariavelDinamica[] {
  const doServidor = new Set(nomes)
  const conhecidas = CONHECIDAS.filter((d) => doServidor.has(d.name)).map((d) => comDescricao(d, t))
  const novas = [...doServidor]
    .filter((nome) => nome.startsWith('$') && !POR_NOME.has(nome))
    .sort()
    .map<VariavelDinamica>((name) => ({
      name,
      // texto-fixo: identificador da categoria (CategoriaDinamica), que a tela não escreve
      categoria: 'outras',
      descricao: t.variaveis.dinamicas.geradaACadaUso,
      exemplo: '',
    }))
  return [...conhecidas, ...novas]
}
