import type { ReactNode } from 'react'
import { marcar } from '../../marcacao.ts'

/**
 * Variáveis: os escopos e como cada um aparece, o balão de sugestão do campo
 * com `{{`, a dica do realce, o painel "Variáveis em vigor" e as descrições
 * das variáveis dinâmicas.
 */
export const variaveis = {
  // Selo de cada escopo: a sigla ao lado do valor, o nome por extenso e a dica.
  origens: {
    global: {
      sigla: 'glob',
      nome: 'Global',
      dica: 'Vem das variáveis globais',
    },
    colecao: {
      sigla: 'col',
      nome: 'Coleção',
      dica: 'Vem das variáveis da coleção',
    },
    ambiente: {
      sigla: 'amb',
      nome: 'Ambiente',
      dica: 'Vem do ambiente ativo',
    },
    dados: {
      sigla: 'dado',
      nome: 'Dados',
      dica: 'Vem do arquivo de dados da rodada',
    },
    local: {
      sigla: 'loc',
      nome: 'Local',
      dica: 'Vale só nesta execução (captura de fluxo ou script)',
    },
    // As dinâmicas não são escopo, mas aparecem ao lado deles com o mesmo selo.
    dinamica: {
      sigla: 'din',
      nome: 'Dinâmica',
      dica: 'Gerada em cada ocorrência',
    },
  },

  // A dica de um `{{nome}}` ao passar o mouse no campo (lib/variables.ts).
  dica: {
    vazio: '(vazio)',
    definida: (marcador: string, valor: string, origem: string) => `${marcador} = ${valor} · ${origem}`,
    secreta: (marcador: string, valor: string, origem: string) => `${marcador} = ${valor} (secreta) · ${origem}`,
    dinamica: (marcador: string) => `${marcador}: gerada a cada envio.`,
    dinamicaDescrita: (marcador: string, descricao: string) => `${marcador}: ${descricao}. Gerada a cada envio.`,
    dinamicaComExemplo: (marcador: string, descricao: string, exemplo: string) =>
      `${marcador}: ${descricao}, ex.: ${exemplo}. Gerada a cada envio.`,
    dinamicaDesconhecida: (marcador: string) => `${marcador} não é uma variável conhecida e será enviada como texto.`,
    indefinida: (marcador: string) => `${marcador} não está definida e será enviada como texto.`,
  },

  // O balão que abre ao digitar `{{` num campo.
  balao: {
    vazio: 'Nenhuma variável definida ainda. Digite $ para ver as dinâmicas.',
    nenhumaComEsseNome: 'Nenhuma variável com esse nome.',
    cabecalhoDinamicas: 'Dinâmicas · geradas a cada envio',
    criar: (marcador: ReactNode) => marcar('Criar ', marcador),
    valorDe: (marcador: ReactNode) => marcar('Valor de ', marcador),
    rotuloDoValor: (nome: string) => `Valor de ${nome}`,
    secreta: 'secreta',
    salvarVariavel: 'Salvar variável',
    editar: (nome: string) => `Editar ${nome}`,
    exemplo: (exemplo: ReactNode) => marcar(' · ex.: ', exemplo),
    // Onde a gravação vai parar, conforme a variável já exista e de onde ela é.
    salvaOndeEsta: {
      global: 'Salva nas variáveis globais.',
      colecao: 'Salva na coleção.',
      ambiente: 'Salva no ambiente ativo.',
      dados: 'Salva no arquivo de dados da rodada.',
      local: 'Vale só nesta execução.',
    },
    destinoDeNova: {
      global: 'Será criada nas variáveis globais.',
      colecao: 'Será criada na coleção, pois não há ambiente ativo.',
      ambiente: 'Será criada no ambiente ativo.',
      dados: 'Valerá só para esta linha de dados.',
      local: 'Valerá só nesta execução.',
    },
    semDestino: 'Não há onde salvar uma variável nova aqui.',
  },

  // O painel e o diálogo "Variáveis em vigor".
  quadro: {
    titulo: 'Variáveis em vigor',
    descricaoDoDialogo: 'O valor de cada variável nesta coleção e de onde ele vem.',
    filtrar: 'Filtrar por nome',
    rotuloDoFiltro: 'Filtrar variáveis por nome',
    soDestaRequisicao: 'Só as desta requisição',
    semValorTitulo: 'Sem valor:',
    semValor: (n: number, titulo: ReactNode, nomes: ReactNode) =>
      marcar(titulo, ' ', nomes, n === 1 ? '. Será enviada como texto.' : '. Serão enviadas como texto.'),
    dinamicas: 'Dinâmicas, geradas a cada envio.',
    dinamicaComExemplo: (descricao: string, exemplo: string) => `${descricao} · ex.: ${exemplo}`,
    geradaPeloServidor: 'Gerada pelo servidor',
    nenhumaDefinida: 'Nenhuma variável definida. Crie em Configurações.',
    requisicaoNaoUsa: 'Esta requisição não usa nenhuma variável definida.',
    escopoMaisADireitaVence: 'Se o nome se repete, vale o da direita.',
    usadaNestaRequisicao: 'Usada nesta requisição',
    editar: (nome: string, origem: string) => `Editar ${nome} (${origem})`,
    editarNasConfiguracoes: 'Editar nas configurações',
    encoberta: 'encoberta',
    valorSecreto: 'Valor secreto',
    valorResolvido: 'O valor com as variáveis citadas já resolvidas',
    secreta: 'Secreta',
  },

  // As variáveis dinâmicas (lib/dynamic-vars.ts): o que o valor é, numa frase
  // curta. A chave é o nome da variável, com o `$`.
  dinamicas: {
    geradaACadaUso: 'Gerada pelo servidor a cada uso',
    descricoes: {
      // Comuns
      $guid: 'UUID v4 em minúsculas',
      $timestamp: 'Segundos desde 1970 (Unix)',
      $isoTimestamp: 'Data e hora ISO 8601 em UTC',
      $randomUUID: 'UUID v4 em minúsculas, como $guid',
      // Texto, números e cores
      $randomAlphaNumeric: 'Um caractere de 0-9 ou a-z',
      $randomBoolean: 'true ou false',
      $randomInt: 'Inteiro de 0 a 1000',
      $randomColor: 'Nome de cor em inglês',
      $randomHexColor: 'Cor #rrggbb em hexadecimal',
      $randomAbbreviation: 'Sigla técnica',
      // Internet e endereços IP
      $randomIP: 'Endereço IPv4',
      $randomIPV6: 'Endereço IPv6 sem compressão',
      $randomMACAddress: 'Endereço MAC',
      $randomPassword: 'Senha de 15 caracteres',
      $randomLocale: 'Código de idioma',
      $randomUserAgent: 'User-Agent de navegador',
      $randomProtocol: 'http ou https',
      $randomSemver: 'Versão semântica X.Y.Z',
      // Nomes
      $randomFirstName: 'Prenome',
      $randomLastName: 'Sobrenome',
      $randomFullName: 'Nome completo, às vezes com tratamento',
      $randomNamePrefix: 'Tratamento',
      $randomNameSuffix: 'Sufixo de nome',
      // Profissão
      $randomJobDescriptor: 'Qualificador de cargo',
      $randomJobArea: 'Área de atuação',
      $randomJobType: 'Tipo de cargo',
      $randomJobTitle: 'Cargo completo',
      // Telefone, endereço e localização
      $randomPhoneNumber: 'Telefone NNN-NNN-NNNN',
      $randomPhoneNumberExt: 'Telefone com prefixo',
      $randomCity: 'Cidade inventada',
      $randomStreetName: 'Nome de rua',
      $randomStreetAddress: 'Número e nome de rua',
      $randomCountry: 'País, em inglês',
      $randomCountryCode: 'Código de país ISO de duas letras',
      $randomLatitude: 'Latitude com quatro casas',
      $randomLongitude: 'Longitude com quatro casas',
      // Imagens
      $randomAvatarImage: 'URL de avatar',
      $randomImageUrl: 'URL de imagem (sempre a mesma)',
      $randomAbstractImage: 'URL de imagem abstrata (sempre a mesma)',
      $randomAnimalsImage: 'URL de imagem de animais (sempre a mesma)',
      $randomBusinessImage: 'URL de imagem de negócios (sempre a mesma)',
      $randomCatsImage: 'URL de imagem de gatos (sempre a mesma)',
      $randomCityImage: 'URL de imagem de cidade (sempre a mesma)',
      $randomFoodImage: 'URL de imagem de comida (sempre a mesma)',
      $randomNightlifeImage: 'URL de imagem de vida noturna (sempre a mesma)',
      $randomFashionImage: 'URL de imagem de moda (sempre a mesma)',
      $randomPeopleImage: 'URL de imagem de pessoas (sempre a mesma)',
      $randomNatureImage: 'URL de imagem de natureza (sempre a mesma)',
      $randomSportsImage: 'URL de imagem de esportes (sempre a mesma)',
      $randomTransportImage: 'URL de imagem de transporte (sempre a mesma)',
      $randomImageDataUri: 'Imagem SVG em data URI',
      // Finanças
      $randomBankAccount: 'Conta bancária de 8 dígitos',
      $randomBankAccountName: 'Tipo de conta',
      $randomCreditCardMask: 'Últimos 4 dígitos de cartão',
      $randomBankAccountBic: 'Código BIC',
      $randomBankAccountIban: 'IBAN sem espaços',
      $randomTransactionType: 'Tipo de transação',
      $randomCurrencyCode: 'Código de moeda ISO 4217',
      $randomCurrencyName: 'Nome de moeda, em inglês',
      $randomCurrencySymbol: 'Símbolo de moeda',
      $randomBitcoin: 'Endereço com cara de bitcoin (sem checksum)',
      // Negócios
      $randomCompanyName: 'Nome de empresa',
      $randomCompanySuffix: 'Sufixo de empresa',
      $randomBs: 'Frase de jargão corporativo',
      $randomBsBuzz: 'Verbo de jargão',
      $randomBsAdjective: 'Adjetivo de jargão',
      $randomBsNoun: 'Substantivo de jargão, no plural',
      // Slogans
      $randomCatchPhrase: 'Slogan',
      $randomCatchPhraseAdjective: 'Adjetivo de slogan',
      $randomCatchPhraseDescriptor: 'Descritor de slogan',
      $randomCatchPhraseNoun: 'Substantivo de slogan',
      // Bancos de dados
      $randomDatabaseColumn: 'Nome de coluna',
      $randomDatabaseType: 'Tipo de coluna',
      $randomDatabaseCollation: 'Collation',
      $randomDatabaseEngine: 'Engine de banco',
      // Datas
      $randomDateFuture: 'Data no próximo ano, no formato do JavaScript',
      $randomDatePast: 'Data no último ano, no formato do JavaScript',
      $randomDateRecent: 'Data nas últimas 24 horas',
      $randomWeekday: 'Dia da semana, em inglês',
      $randomMonth: 'Mês, em inglês',
      // Domínios, e-mails e nomes de usuário
      $randomDomainSuffix: 'Sufixo de domínio',
      $randomDomainWord: 'Palavra de domínio',
      $randomDomainName: 'Nome de domínio',
      $randomUrl: 'URL sem caminho',
      $randomUserName: 'Nome de usuário',
      $randomEmail: 'E-mail',
      $randomExampleEmail: 'E-mail em domínio de exemplo',
      // Arquivos e diretórios
      $randomFileExt: 'Extensão de arquivo',
      $randomFileType: 'Categoria de tipo MIME',
      $randomMimeType: 'Tipo MIME',
      $randomCommonFileType: 'Categoria comum de arquivo',
      $randomCommonFileExt: 'Extensão comum',
      $randomFileName: 'Nome de arquivo',
      $randomCommonFileName: 'Nome de arquivo com extensão comum',
      $randomDirectoryPath: 'Caminho de diretório',
      $randomFilePath: 'Caminho de arquivo',
      // Lojas
      $randomPrice: 'Preço de 0.00 a 1000.00',
      $randomProduct: 'Produto',
      $randomProductAdjective: 'Adjetivo de produto',
      $randomProductMaterial: 'Material',
      $randomProductName: 'Nome de produto',
      $randomDepartment: 'Departamento',
      // Gramática
      $randomNoun: 'Substantivo técnico',
      $randomVerb: 'Verbo',
      $randomIngverb: 'Verbo terminado em -ing',
      $randomAdjective: 'Adjetivo técnico',
      $randomWord: 'Uma palavra',
      $randomWords: 'De 2 a 5 palavras',
      $randomPhrase: 'Frase técnica',
      // Lorem ipsum
      $randomLoremWord: 'Palavra em latim',
      $randomLoremWords: 'Três palavras em latim',
      $randomLoremSlug: 'Três palavras unidas por hífen',
      $randomLoremSentence: 'Frase de 3 a 10 palavras',
      $randomLoremSentences: 'De 2 a 6 frases',
      $randomLoremParagraph: 'Um parágrafo',
      $randomLoremParagraphs: 'Três parágrafos, com quebra de linha',
      $randomLoremLines: 'De 1 a 5 frases, uma por linha',
      $randomLoremText: 'Texto em latim de tamanho variado',
    },
  },
}
