// Texto de fora (nome de arquivo, caminho, saída de um processo) dentro de uma
// notificação do editor.
//
// O VS Code transforma "[rótulo](command:...)" no texto de
// showInformationMessage, showWarningMessage e showErrorMessage num link
// clicável, e o abre com permissão para rodar qualquer comando, com
// argumentos — não há escape. Um repositório que traga um arquivo chamado
// "[Open documentation](command:...) openapi.yaml" poria, ao lado do botão de
// verdade, um link idêntico que roda o comando que ele escolheu. Todo texto
// que não foi escrito pela extensão passa por aqui antes de entrar numa
// dessas mensagens.

/**
 * semLinks quebra a sequência "](" que o VS Code lê como link: com um espaço
 * no meio o texto continua legível e deixa de ser link. Os colchetes ficam —
 * um "api[v2].yaml" continua aparecendo com o nome que tem.
 */
export function semLinks(texto: string): string {
  return texto.replace(/\]\(/g, '] (');
}
