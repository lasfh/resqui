// Permite que o Node carregue módulos `.tsx` sem JSX (o executor só ignora
// arquivos fora de `*.test.ts`). Quem usa precisa importar os `.tsx` depois,
// com `await import(...)`, porque imports estáticos rodam antes deste gancho.
import { registerHooks } from 'node:module'

registerHooks({
  load(url, context, nextLoad) {
    if (url.startsWith('file:') && url.endsWith('.tsx')) {
      return nextLoad(url, { ...context, format: 'module-typescript' })
    }
    return nextLoad(url, context)
  },
})
