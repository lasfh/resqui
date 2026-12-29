/**
 * Quem deve receber o foco de volta quando fecha um diálogo aberto a partir de
 * `ativo`. Aberto pelo item de um menu, o item some junto com o menu, e devolver
 * o foco a ele o deixaria no <body>: o dono é o botão que abriu o menu, que o
 * Radix aponta no `aria-labelledby` do conteúdo. Num submenu esse botão é um
 * item do menu de fora, e a busca sobe até sair dos menus.
 */
export function donoDoFoco(ativo: Element | null): Element | null {
  let dono = ativo
  for (let menu = dono?.closest('[role="menu"]'); menu; menu = dono?.closest('[role="menu"]')) {
    const id = menu.getAttribute('aria-labelledby')
    const botao = id ? menu.ownerDocument.getElementById(id) : null
    // Sem botão, ou com um que aponta para o próprio menu: fica o que há.
    if (!botao || menu.contains(botao)) return dono
    dono = botao
  }
  return dono
}
