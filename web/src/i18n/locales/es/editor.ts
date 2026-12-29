import type { editor as base } from '../pt-BR/editor.ts'

export const editor: typeof base = {
  nomeDoCampo: {
    json: 'Editor de JSON',
    xml: 'Editor de XML o HTML',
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
    'Tab aplica sangría y Mayús+Tab la quita. Para salir del editor con el teclado, presiona Esc y después Tab.',

  erros: {
    rotuloDaLista: 'Errores en el código',
    irParaOErro: 'Ir al error',
    linha: (linha: number) => `línea ${linha}`,
    linhaEColuna: (linha: number, coluna: number) => `línea ${linha}, columna ${coluna}`,
    resumoDeUm: (onde: string, mensagem: string) => `Error en la ${onde}: ${mensagem}`,
    resumoDeVarios: (total: number, onde: string, mensagem: string) =>
      `${total} errores en el código. El primero, en la ${onde}: ${mensagem}`,
  },
}
