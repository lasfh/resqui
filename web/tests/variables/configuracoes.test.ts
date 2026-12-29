// O que as telas de variáveis e de pasta fazem com a resposta do servidor:
// criar um ambiente uma vez só, e dizer o que falhou junto com a causa. Os
// componentes são desenhados rasos (tests/lib/raso.ts), porque aqui o que conta
// é o clique e o efeito, que o desenho em texto não tem.
import assert from 'node:assert/strict'
import { after, afterEach, before, test } from 'node:test'
import { achar, comTexto, doComponente, elementos, montar, textoDe } from '../lib/raso.ts'
import { carregar, fechar } from './render.ts'

type Componente = (props: Record<string, unknown>) => unknown
let EnvironmentSettings: Componente
let GlobalsSettings: Componente
let FolderDialog: Componente
let WorkspaceContext: unknown

const fetchOriginal = globalThis.fetch

before(async () => {
  ;({ EnvironmentSettings } = await carregar<{ EnvironmentSettings: Componente }>(
    '/src/components/settings/environment-settings.tsx',
  ))
  ;({ GlobalsSettings } = await carregar<{ GlobalsSettings: Componente }>(
    '/src/components/settings/globals-settings.tsx',
  ))
  ;({ FolderDialog } = await carregar<{ FolderDialog: Componente }>('/src/components/folder-dialog.tsx'))
  ;({ WorkspaceContext } = await carregar<{ WorkspaceContext: unknown }>('/src/hooks/use-workspace.tsx'))
})

afterEach(() => {
  globalThis.fetch = fetchOriginal
})

after(fechar)

/** Deixa as promessas em curso terminarem. */
const assentar = () => new Promise<void>((ok) => setImmediate(ok))

const json = (v: unknown, status = 200) =>
  new Response(JSON.stringify(v), { status, headers: { 'Content-Type': 'application/json' } })

/** A aba "Ambientes" sobre uma coleção com estes ambientes. */
function ambientes(nomes: string[]) {
  const ws = {
    activeCollection: { id: 'col', name: 'Loja' },
    environments: nomes.map((name) => ({ id: name, collectionId: 'col', name, variables: [] })),
    reloadEnvironments: async () => {},
  }
  return montar(EnvironmentSettings, new Map([[WorkspaceContext, ws]]))
}

test('criar ambiente: o segundo clique, antes da resposta, não cria outro igual', async () => {
  const pedidos: string[] = []
  let responder: (r: Response) => void = () => {}
  globalThis.fetch = ((url: string) => {
    pedidos.push(url)
    return new Promise<Response>((ok) => (responder = ok))
  }) as typeof fetch

  const aba = ambientes([])
  const campo = () => achar(aba.desenhar({}), (e) => e.props.id === 'env-name', 'o campo do nome')
  const botao = () => comTexto(aba.desenhar({}), 'Criar')
  ;(campo().props.onChange as (e: unknown) => void)({ target: { value: 'hml' } })
  assert.equal(botao().props.disabled, false)

  ;(botao().props.onClick as () => void)()
  assert.equal(botao().props.disabled, true, 'desligado enquanto cria')
  ;(botao().props.onClick as () => void)()
  ;(campo().props.onKeyDown as (e: unknown) => void)({ key: 'Enter' })
  assert.equal(pedidos.length, 1)

  // Com a recusa, o nome continua lá e dá para tentar de novo.
  responder(json({ error: 'nome repetido' }, 409))
  await assentar()
  assert.equal(campo().props.value, 'hml')
  assert.equal(botao().props.disabled, false)
})

test('ambientes: o formulário fica depois da lista e depois da frase de vazio', () => {
  const posicoes = (nomes: string[], antes: (e: ReturnType<typeof elementos>[number]) => boolean) => {
    const todos = elementos(ambientes(nomes).desenhar({}))
    return [todos.findIndex(antes), todos.findIndex((e) => e.props.id === 'env-name')]
  }
  const [frase, semLista] = posicoes([], (e) => e.type === 'p' && textoDe(e).startsWith('Nenhum ambiente ainda.'))
  assert.ok(frase >= 0 && frase < semLista)
  const [secao, comLista] = posicoes(['local', 'produção'], (e) => e.props.title === 'Variáveis de “local”')
  assert.ok(secao >= 0 && secao < comLista)
})

test('globais: a falha ao carregar diz a ação e a causa', async () => {
  const visto = async (resposta: () => Promise<Response>) => {
    globalThis.fetch = resposta as typeof fetch
    const aba = montar(GlobalsSettings)
    aba.desenhar({})
    aba.efeitos()
    await assentar()
    return textoDe(aba.desenhar({}))
  }
  assert.match(
    await visto(async () => json({ error: 'buscar globais: banco ocupado' }, 500)),
    /^Não foi possível carregar as variáveis globais\.Buscar globais: banco ocupado\. ?Tentar de novo$/,
  )
  // Uma falha que não veio do servidor não tem causa que ajude quem usa.
  assert.match(
    await visto(async () => new Response('isto não é JSON')),
    /^Não foi possível carregar as variáveis globais\. ?Tentar de novo$/,
  )
})

test('pasta: a falha ao salvar diz a ação e a causa, e o diálogo continua aberto', async () => {
  const { ApiError } = await carregar<typeof import('../../src/lib/api.ts')>('/src/lib/api.ts')
  const visto = async (falha: unknown) => {
    let fechou = false
    const aberto = montar(FolderDialog).desenhar({
      open: true,
      onOpenChange: () => (fechou = true),
      folder: { id: 'p', collectionId: 'col', name: 'Produtos' },
      onSave: () => Promise.reject(falha),
    })
    const no = doComponente(aberto, 'Formulario')
    const formulario = montar(no.type as Componente)
    const desenhar = () => formulario.desenhar(no.props)
    const nome = achar(desenhar(), (e) => e.props.id === 'pasta-nome', 'o campo do nome')
    ;(nome.props.onChange as (e: unknown) => void)({ target: { value: 'Catálogo' } })
    ;(comTexto(desenhar(), 'Salvar').props.onClick as () => void)()
    await assentar()
    assert.equal(fechou, false)
    const alerta = elementos(desenhar()).find((e) => e.props.role === 'alert')
    return textoDe(alerta)
  }
  assert.equal(
    await visto(new ApiError('buscar pasta: não encontrado', 404)),
    'Não foi possível salvar a pasta.Buscar pasta: não encontrado.',
  )
  assert.equal(await visto(new TypeError('x is not a function')), 'Não foi possível salvar a pasta.')
})
