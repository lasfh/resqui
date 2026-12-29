/**
 * O que um comando cURL colado no campo de URL faz com a requisição da aba.
 * Conta pura: quem interpreta o comando é o servidor (`POST /api/import/curl`),
 * e aqui só se decide o que do rascunho dele substitui o que está na tela.
 */

// A extensão vai escrita porque este módulo também é carregado direto pelo
// Node, nos testes.
import { normalizarQuery } from './query.ts'
import { clean, overrideCount, type RequestModel } from './types.ts'

/**
 * Os campos que o comando traz e que trocam os da aba.
 *
 * Fica o que um cURL não tem como dizer: o nome, os scripts, a descrição, os
 * exemplos e o lugar na árvore — colar um comando numa requisição documentada
 * não pode apagar a documentação. A autenticação só é trocada quando o comando
 * traz uma (`-u`, por exemplo): sem ela, a aba continua herdando o que
 * herdava. As opções de execução seguem a mesma regra, campo a campo: o que o
 * comando diz (`-k`, `-m`, `--http3-only`…) vale, e o que ele não diz fica como
 * estava na aba — sem isso, um `--http3-only` colado sairia em outra versão
 * sem ninguém avisar. Query e variáveis de caminho são refeitas a partir da
 * URL nova, como se ela tivesse sido digitada.
 */
export function camposDoCurl(
  atual: Pick<RequestModel, 'auth' | 'options' | 'pathVariables'>,
  vindo: Partial<RequestModel>,
): Partial<RequestModel> {
  const tipo = vindo.auth?.type
  const comAuth = Boolean(tipo) && tipo !== 'none' && tipo !== 'inherit'
  const enderecos = normalizarQuery({
    url: vindo.url ?? '',
    query: vindo.query ?? [],
    pathVariables: atual.pathVariables ?? [],
  })
  return {
    method: vindo.method || 'GET',
    url: enderecos.url,
    query: enderecos.query,
    pathVariables: enderecos.pathVariables ?? [],
    headers: vindo.headers ?? [],
    cookies: vindo.cookies ?? [],
    body: vindo.body?.mode ? vindo.body : { mode: 'none' },
    ...(comAuth && vindo.auth ? { auth: vindo.auth } : {}),
    ...(overrideCount(vindo.options) > 0
      ? { options: { ...atual.options, ...clean(vindo.options) } }
      : {}),
  }
}
