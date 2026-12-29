// Idioma do servidor a partir do idioma do VS Code.
//
// A extensão segue o editor (vscode.env.language, como "pt-br", "es",
// "en-us", "zh-cn") e repassa ao resqui pelo RESQUI_LANG, ao Accept-Language
// da API e ao campo language das sessões. A regra é a do resto do projeto:
// prefixo pt → pt-BR, es → es; qualquer outro idioma declarado → inglês.

/** Idiomas que o resqui fala. */
export type IdiomaDoResqui = 'pt-BR' | 'en' | 'es';

/** idiomaDoResqui casa o idioma do editor com um dos três suportados. */
export function idiomaDoResqui(idiomaDoEditor: string): IdiomaDoResqui {
  const prefixo = idiomaDoEditor.toLowerCase().split(/[-_]/)[0];
  if (prefixo === 'pt') return 'pt-BR';
  if (prefixo === 'es') return 'es';
  return 'en';
}
