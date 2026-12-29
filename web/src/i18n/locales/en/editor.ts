import type { editor as base } from '../pt-BR/editor.ts'

export const editor: typeof base = {
  nomeDoCampo: {
    json: 'JSON editor',
    xml: 'XML or HTML editor',
    javascript: 'JavaScript editor',
    graphql: 'GraphQL editor',
    plain: 'Text editor',
    python: 'Python editor',
    go: 'Go editor',
    php: 'PHP editor',
    ruby: 'Ruby editor',
    shell: 'Shell editor',
    dockerfile: 'Dockerfile editor',
    yaml: 'YAML editor',
    toml: 'TOML editor',
  },
  ajudaDoTeclado:
    'Tab indents and Shift+Tab outdents. To leave the editor with the keyboard, press Esc and then Tab.',

  erros: {
    rotuloDaLista: 'Errors in the code',
    irParaOErro: 'Go to error',
    linha: (linha: number) => `line ${linha}`,
    linhaEColuna: (linha: number, coluna: number) => `line ${linha}, column ${coluna}`,
    resumoDeUm: (onde: string, mensagem: string) => `Error on ${onde}: ${mensagem}`,
    resumoDeVarios: (total: number, onde: string, mensagem: string) =>
      `${total} errors in the code. The first is on ${onde}: ${mensagem}`,
  },
}
