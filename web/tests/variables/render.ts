// Desenha componentes React em texto para tests/variables via Vite e
// `react-dom/server` (sem DOM nem efeitos). Não é um arquivo de teste.
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { fileURLToPath } from 'node:url'
import { createElement, type ComponentType } from 'react'
import { renderToStaticMarkup } from 'react-dom/server'
import { createServer, type ViteDevServer } from 'vite'

const WEB = fileURLToPath(new URL('../..', import.meta.url))

let servidor: Promise<ViteDevServer> | null = null

function vite(): Promise<ViteDevServer> {
  servidor ??= createServer({
    root: WEB,
    configFile: 'vite.config.ts',
    configLoader: 'native',
    logLevel: 'silent',
    // O cache do Vite fica fora do repositório: o teste não escreve nada nele.
    cacheDir: join(tmpdir(), 'resqui-testes-vite'),
    // Em modo middleware o Vite não abre porta nenhuma.
    server: { middlewareMode: true, hmr: false, ws: false, watch: null },
    appType: 'custom',
    optimizeDeps: { noDiscovery: true, include: [] },
  })
  return servidor
}

/** Carrega um módulo de src/ pelo caminho dele, como `/src/components/x.tsx`. */
export async function carregar<T>(caminho: string): Promise<T> {
  return (await (await vite()).ssrLoadModule(caminho)) as T
}

/** Desenha o componente com as props dadas e devolve o HTML. */
export function desenhar<P extends object>(componente: ComponentType<P>, props: P): string {
  return renderToStaticMarkup(createElement(componente, props))
}

/** Fecha o Vite; chame no `after` do arquivo de teste. */
export async function fechar(): Promise<void> {
  if (servidor) await (await servidor).close()
  servidor = null
}
