/**
 * A marca do resqui: a requisição indo e a resposta voltando.
 *
 * O traço herda a cor de quem a usa (`currentColor`), então a mesma marca serve
 * na barra lateral, no tema claro e no escuro. As cópias em arquivo — o favicon
 * e os ícones do app e da barra de menus — repetem estas mesmas linhas.
 */
export function Logo({ className }: { className?: string }) {
  return (
    <svg
      viewBox="0 0 32 32"
      fill="none"
      stroke="currentColor"
      strokeWidth={3}
      strokeLinecap="round"
      strokeLinejoin="round"
      aria-hidden
      className={className}
    >
      <path d="M9 12.5h11" />
      <path d="M17 9.5l3 3-3 3" />
      <path d="M23 19.5H12" />
      <path d="M15 16.5l-3 3 3 3" />
    </svg>
  )
}
