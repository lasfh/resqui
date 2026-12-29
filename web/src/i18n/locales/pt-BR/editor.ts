/**
 * O editor de código (code-editor*): o nome do campo para leitores de tela, a
 * ajuda do teclado e a lista de erros embaixo do campo.
 */
export const editor = {
  // O nome do campo quando ninguém deu outro, pela linguagem do realce.
  nomeDoCampo: {
    json: 'Editor de JSON',
    xml: 'Editor de XML ou HTML',
    javascript: 'Editor de JavaScript',
    graphql: 'Editor de GraphQL',
    plain: 'Editor de texto',
    python: 'Editor de Python',
    go: 'Editor de Go',
    php: 'Editor de PHP',
    ruby: 'Editor de Ruby',
    shell: 'Editor de shell',
    dockerfile: 'Editor de Dockerfile',
    yaml: 'Editor de YAML',
    toml: 'Editor de TOML',
  },
  ajudaDoTeclado:
    'Tab recua e Shift+Tab desfaz o recuo. Para sair do editor pelo teclado, pressione Esc e depois Tab.',

  erros: {
    rotuloDaLista: 'Erros no código',
    irParaOErro: 'Ir para o erro',
    // "linha 12, coluna 5": por extenso, porque é o que o leitor de tela diz.
    linha: (linha: number) => `linha ${linha}`,
    linhaEColuna: (linha: number, coluna: number) => `linha ${linha}, coluna ${coluna}`,
    // `onde` é um dos dois acima.
    resumoDeUm: (onde: string, mensagem: string) => `Erro na ${onde}: ${mensagem}`,
    resumoDeVarios: (total: number, onde: string, mensagem: string) =>
      `${total} erros no código. O primeiro, na ${onde}: ${mensagem}`,
  },
}
