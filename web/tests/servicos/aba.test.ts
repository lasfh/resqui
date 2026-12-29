// Aba de serviço em contêiner: ids, rascunho sujo, persistência na bancada
// (sem arquivos inalterados) e tratamento pela barra de abas e coleção sincronizada.
import assert from 'node:assert/strict'
import { test } from 'node:test'
import { textosDe } from '../../src/i18n/index.ts'
import { ApiError } from '../../src/lib/api.ts'
import { dicaDaAba, marcaDeAlterada, metodoDaAba, rotuloDaAba } from '../../src/lib/barra-de-abas.ts'
import { servicoCompleto, servicoVazio } from '../../src/lib/servicos.ts'
import type { MockService, ServiceWithStatus } from '../../src/lib/servicos-types.ts'
import { reconciliarAbas } from '../../src/lib/sincronizada.ts'
import {
  TETO_DO_RASCUNHO_DE_SERVICO,
  abaAlterada,
  abaComServicoLigado,
  abaDeServicoNovo,
  abaDepoisDeSalvarServico,
  abaDoServico,
  abaSemServico,
  colecaoDaAba,
  ehAbaDeMock,
  ehAbaDeRequisicao,
  ehAbaDeServico,
  ehServicoNovo,
  idDaAbaDeServico,
  idDeServicoNovo,
  maiorServicoNovo,
  mockIdDaAba,
  paraBancada,
  restaurarAbaDeServico,
  servicoEditado,
  servicoIdDaAba,
  temTrabalhoNaoSalvo,
  type AbaAberta,
  type ServiceTab,
} from '../../src/lib/tabs.ts'
import type { OpenTab } from '../../src/lib/types.ts'
import { restaurarAbas } from '../../src/hooks/workspace/restauracao.ts'
import { requisicao } from '../lib/apoio.ts'

const pt = textosDe('pt-BR')

/** Um serviço salvo como o servidor o devolve. */
function servicoDoServidor(campos: Partial<MockService> = {}): MockService {
  return servicoCompleto({
    ...servicoVazio('col-1'),
    id: 'svc1',
    name: 'node-1',
    preset: 'node',
    image: 'node:lts-alpine',
    command: ['node', 'server.js'],
    files: [
      { path: 'server.js', content: 'console.log("servidor")\n' },
      { path: 'lib/grande.js', content: 'x'.repeat(5000) },
    ],
    position: 1,
    createdAt: '2026-12-21T10:00:00Z',
    updatedAt: '2026-12-21T10:00:00Z',
    ...campos,
  })
}

test('os ids da aba de serviço não se confundem com os de mock nem com os de rascunho', () => {
  assert.equal(idDaAbaDeServico('abc'), 'servico:abc')
  assert.equal(idDeServicoNovo(3), 'servico:novo:3')
  assert.equal(servicoIdDaAba('servico:abc'), 'abc')
  assert.equal(servicoIdDaAba('servico:novo:3'), null)
  assert.equal(servicoIdDaAba('mock:abc'), null)
  assert.equal(mockIdDaAba('servico:abc'), null)
  assert.equal(ehServicoNovo('servico:novo:1'), true)
  assert.equal(maiorServicoNovo([{ id: 'servico:novo:2' }, { id: 'servico:novo:7' }, { id: 'mock:novo:9' }]), 7)
})

test('o tipo da aba: serviço não é requisição nem mock; a coleção é a do serviço', () => {
  const aba = abaDoServico(servicoDoServidor())
  assert.equal(ehAbaDeServico(aba), true)
  assert.equal(ehAbaDeMock(aba), false)
  assert.equal(ehAbaDeRequisicao(aba), false)
  assert.equal(colecaoDaAba(aba), 'col-1')
  assert.equal(aba.arquivo, 'server.js', 'abre no arquivo do comando')
  assert.equal(aba.escolhendo, false)
})

test('rascunho sujo: editar suja; o ligado e a aprovação que vêm de ação não sujam', () => {
  const aba = abaDoServico(servicoDoServidor())
  assert.equal(abaAlterada(aba), false)
  assert.equal(temTrabalhoNaoSalvo(aba), false)
  assert.equal(servicoEditado(aba, {}), aba, 'sem mudança, a mesma aba')
  const editada = servicoEditado(aba, (d) => ({ port: d.port + 1 }))
  assert.equal(abaAlterada(editada), true)
  assert.equal(temTrabalhoNaoSalvo(editada), true)
  const parada = abaComServicoLigado(aba, false)
  assert.equal(parada.saved?.enabled, false)
  assert.equal(parada.draft.enabled, false)
  assert.equal(abaAlterada(parada), false)
})

test('a aba de um serviço novo: nos cartões não há trabalho a perder; fora deles, há', () => {
  const nova = abaDeServicoNovo('servico:novo:1', 'col-1')
  assert.equal(nova.escolhendo, true)
  assert.equal(abaAlterada(nova), true, 'nunca salvo')
  assert.equal(temTrabalhoNaoSalvo(nova), false)
  assert.equal(temTrabalhoNaoSalvo({ ...nova, escolhendo: false }), true)
})

test('depois de salvar: o id passa a ser o do serviço; o que se digitou no meio fica', () => {
  const nova = { ...abaDeServicoNovo('servico:novo:1', 'col-1'), escolhendo: false }
  const enviado = { ...nova.draft, name: 'node-1', image: 'node:lts-alpine' }
  const comRascunho: ServiceTab = { ...nova, draft: enviado }
  const salvo = servicoDoServidor()
  const depois = abaDepoisDeSalvarServico(comRascunho, enviado, salvo)
  assert.equal(depois.id, 'servico:svc1')
  assert.equal(depois.draft.id, 'svc1')
  assert.equal(abaAlterada(depois), false)
  const digitou = abaDepoisDeSalvarServico({ ...comRascunho, draft: { ...enviado, port: 9999 } }, enviado, salvo)
  assert.equal(digitou.draft.port, 9999)
  assert.equal(digitou.draft.id, 'svc1')
  assert.equal(abaAlterada(digitou), true)
})

test('"Atualizar serviço" do diálogo (servicoGravadoFora): o aiTargets gravado chega ao rascunho da aba', () => {
  const aba = abaDoServico({ ...servicoDoServidor(), aiTargets: ['r1'] })
  // O diálogo manda o rascunho da aba como "enviado": a aba passa a ser o
  // gravado. O caminho já existia antes dos alvos; o teste é a trava de que
  // ele continua levando o campo (a aba atrasada não fica com alvos velhos).
  const depois = abaDepoisDeSalvarServico(aba, aba.draft, { ...servicoDoServidor(), aiTargets: ['r2', 'r3'] })
  assert.deepEqual(depois.draft.aiTargets, ['r2', 'r3'], 'o Salvar seguinte não grava o velho por cima')
  assert.deepEqual(depois.saved?.aiTargets, ['r2', 'r3'])
  assert.equal(abaAlterada(depois), false)
})

test('bancada: sem edição só o id; com edição o rascunho, sem o conteúdo dos arquivos que não mudaram', () => {
  const aba = abaDoServico(servicoDoServidor())
  const [semEdicao] = paraBancada([aba], aba.id).tabs
  assert.deepEqual(semEdicao, { id: 'servico:svc1', kind: 'service', serviceId: 'svc1' })

  const editada = servicoEditado(aba, (d) => ({
    files: (d.files ?? []).map((f) => (f.path === 'server.js' ? { ...f, content: 'mudou' } : f)),
  }))
  const [comEdicao] = paraBancada([editada], editada.id).tabs
  assert.equal(comEdicao.kind, 'service')
  assert.equal(comEdicao.serviceId, 'svc1')
  assert.equal(comEdicao.dirty, true)
  const arquivos = comEdicao.service?.files ?? []
  assert.deepEqual(arquivos.find((f) => f.path === 'server.js'), { path: 'server.js', content: 'mudou' })
  assert.deepEqual(arquivos.find((f) => f.path === 'lib/grande.js'), { path: 'lib/grande.js', content: '', size: 5000 })
  assert.equal(comEdicao.draft, undefined)
  assert.equal(comEdicao.mock, undefined)
})

test('bancada: um serviço nunca salvo vai com o rascunho inteiro; grande demais, sem ele', () => {
  const nova = abaDeServicoNovo('servico:novo:2', 'col-1')
  const [guardada] = paraBancada([nova], nova.id).tabs
  assert.equal(guardada.kind, 'service')
  assert.equal(guardada.serviceId, undefined)
  assert.equal(guardada.service?.collectionId, 'col-1')
  assert.equal(guardada.dirty, undefined)

  const enorme = servicoEditado(abaDoServico(servicoDoServidor()), {
    files: [{ path: 'enorme.txt', content: 'x'.repeat(TETO_DO_RASCUNHO_DE_SERVICO + 1) }],
  })
  const [semRascunho] = paraBancada([enorme], enorme.id).tabs
  assert.deepEqual(semRascunho, { id: 'servico:svc1', kind: 'service', serviceId: 'svc1' })
})

test('reabrir: sem edição, a versão do servidor; com edição, o rascunho com o conteúdo tirado de volta', () => {
  const noServidor = servicoDoServidor({ updatedAt: '2026-12-21T11:00:00Z' })
  const idDeNovo = () => 'servico:novo:99'

  const semEdicao = restaurarAbaDeServico({ id: 'servico:svc1', kind: 'service', serviceId: 'svc1' }, noServidor, idDeNovo)
  assert.equal(semEdicao?.id, 'servico:svc1')
  assert.equal(semEdicao?.draft.updatedAt, '2026-12-21T11:00:00Z')
  assert.equal(semEdicao && abaAlterada(semEdicao), false)

  const guardada: OpenTab = {
    id: 'servico:svc1',
    kind: 'service',
    serviceId: 'svc1',
    dirty: true,
    service: {
      ...servicoDoServidor(),
      port: 3000,
      files: [
        { path: 'server.js', content: 'mudou' },
        { path: 'lib/grande.js', content: '', size: 5000 },
      ],
    },
  }
  const comEdicao = restaurarAbaDeServico(guardada, noServidor, idDeNovo)
  assert.equal(comEdicao?.draft.port, 3000)
  assert.equal(comEdicao?.draft.updatedAt, '2026-12-21T11:00:00Z', 'a identidade é a do servidor')
  assert.equal(comEdicao?.draft.files?.find((f) => f.path === 'lib/grande.js')?.content, 'x'.repeat(5000))
  assert.equal(comEdicao?.draft.files?.find((f) => f.path === 'server.js')?.content, 'mudou')
  assert.equal(comEdicao && abaAlterada(comEdicao), true)
})

test('reabrir um serviço que saiu: sem edição a aba some; com edição vira serviço novo', () => {
  const idDeNovo = () => 'servico:novo:5'
  assert.equal(restaurarAbaDeServico({ id: 'servico:svc1', kind: 'service', serviceId: 'svc1' }, null, idDeNovo), null)
  const solta = restaurarAbaDeServico(
    { id: 'servico:svc1', kind: 'service', serviceId: 'svc1', dirty: true, service: servicoDoServidor({ port: 3000 }) },
    null,
    idDeNovo,
  )
  assert.equal(solta?.id, 'servico:novo:5')
  assert.equal(solta?.saved, null)
  assert.equal(solta?.draft.id, '')
  assert.equal(solta?.draft.port, 3000)
  // O que não é aba de serviço bem formada não volta.
  assert.equal(restaurarAbaDeServico({ id: 'servico:svc1', kind: 'mock' }, null, idDeNovo), null)
  assert.equal(restaurarAbaDeServico({ id: 'outra', kind: 'service', serviceId: 'x' }, servicoDoServidor(), idDeNovo), null)
  // A nova sem coleção não tem onde ser salva.
  assert.equal(restaurarAbaDeServico({ id: 'servico:novo:1', kind: 'service' }, null, idDeNovo), null)
  const nova = restaurarAbaDeServico(
    { id: 'servico:novo:1', kind: 'service', service: servicoVazio('col-1') },
    null,
    idDeNovo,
  )
  assert.equal(nova?.escolhendo, true, 'a nova em branco volta para os cartões')
})

test('a restauração relê o serviço pela rota dele e avisa o que virou serviço novo', async () => {
  const pedidos: string[] = []
  const api = {
    requests: { get: async () => requisicao() },
    mocks: {
      get: async (): Promise<never> => {
        throw new ApiError('não', 404)
      },
    },
    services: {
      get: async (id: string): Promise<ServiceWithStatus> => {
        pedidos.push(id)
        if (id === 'sumiu') throw new ApiError('serviço não encontrado', 404)
        if (id === 'falha') throw new ApiError('fora do ar', 500)
        return { service: servicoDoServidor({ id }), status: { serviceId: id, state: 'ready', since: '' } }
      },
    },
  }
  const salvas: OpenTab[] = [
    { id: 'servico:svc1', kind: 'service', serviceId: 'svc1' },
    { id: 'servico:sumiu', kind: 'service', serviceId: 'sumiu', dirty: true, service: servicoDoServidor({ id: 'sumiu' }) },
    { id: 'servico:falha', kind: 'service', serviceId: 'falha' },
    { id: 'servico:novo:4', kind: 'service', service: servicoVazio('col-1') },
  ]
  const r = await restaurarAbas(api, salvas, new Set())
  assert.deepEqual(pedidos.sort(), ['falha', 'sumiu', 'svc1'])
  assert.deepEqual(
    r.abas.map((a) => a.id),
    ['servico:svc1', 'servico:novo:5', 'servico:novo:4'],
  )
  assert.deepEqual(r.servicosSoltos, ['node-1'])
  assert.equal(r.renomeadas.get('servico:sumiu'), 'servico:novo:5')

  // Sem a rota dos serviços (um teste antigo), a aba de serviço salvo não volta.
  const semServicos = await restaurarAbas({ requests: api.requests, mocks: api.mocks }, salvas.slice(0, 1), new Set())
  assert.deepEqual(semServicos.abas, [])
})

test('a barra de abas: ícone no lugar do verbo, o nome ou "Serviço", e a dica com o prefixo', () => {
  const aba = abaDoServico(servicoDoServidor({ pathPrefix: '/auth' }))
  assert.equal(metodoDaAba(aba), '')
  assert.equal(rotuloDaAba(aba, pt), 'node-1')
  assert.equal(rotuloDaAba(abaDeServicoNovo('servico:novo:1', 'col-1'), pt), 'Serviço')
  assert.match(dicaDaAba(aba, pt), /Serviço em \/auth/)
  assert.equal(marcaDeAlterada(aba, pt, true), null)
  assert.equal(marcaDeAlterada(servicoEditado(aba, { port: 1 }), pt, true), pt.comum.estados.naoSalva)
})

test('a coleção sincronizada passa a aba de serviço sem tocar nela', () => {
  const aba = abaDoServico(servicoDoServidor())
  const abas: AbaAberta[] = [aba]
  const r = reconciliarAbas(abas, new Map([['servico:svc1', null]]), () => 'draft:1')
  assert.equal(r.abas[0], aba)
  assert.deepEqual(r.fechadas, [])
})

test('abaSemServico: o serviço sumiu do servidor — sem edição a aba fecha; com edição vira serviço novo com o rascunho', () => {
  const aba = abaDoServico(servicoDoServidor())
  assert.equal(abaSemServico(aba, 'servico:novo:7'), null, 'sem edição: fecha')
  const editada = servicoEditado(aba, { files: [{ path: 'server.js', content: 'mudou' }] })
  const solta = abaSemServico(editada, 'servico:novo:7')
  assert.ok(solta)
  assert.equal(solta.id, 'servico:novo:7')
  assert.equal(solta.saved, null)
  assert.equal(solta.draft.id, '')
  assert.equal(solta.draft.approved, true, 'salvar pela tela é a pessoa criando')
  assert.equal(solta.draft.files?.[0].content, 'mudou')
  assert.equal(solta.escolhendo, false)
  assert.ok(ehServicoNovo(solta.id))
})
