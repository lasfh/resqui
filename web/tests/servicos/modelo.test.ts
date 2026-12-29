// As contas dos serviços em contêiner que a tela faz sem o React
// (lib/servicos.ts): a linguagem de um arquivo pela extensão, as recusas de
// caminho e de campo antes de salvar, o envio, a comparação com o salvo, o
// endereço pela porta do mock e a frase de cada estado.
import assert from 'node:assert/strict'
import { test } from 'node:test'
import { definirIdioma, textosDe } from '../../src/i18n/index.ts'
import {
  aprovacaoEsperaAsPredefinicoes,
  argsDoTexto,
  arquivoInicial,
  botoesDoServico,
  comandoParaMostrar,
  construcaoTemInternet,
  dicaDoSelo,
  fraseDoEstado,
  headersDaRequisicaoDoServico,
  imagensDoDockerfile,
  instalacaoEfetiva,
  linguagemDoArquivo,
  mostraDesdeQuando,
  mudancaDePrefixo,
  nomeDoStatus,
  nomeLivre,
  ofereceBaixar,
  ocupadosDe,
  paraEnvioDoServico,
  precisaConstruir,
  prefixoEhRaiz,
  prefixoLivre,
  problemaDaVariavel,
  problemaDoCaminho,
  problemaDosArquivos,
  problemasDoServico,
  releituraNecessaria,
  servicoAlterado,
  servicoCompleto,
  servicoDaPredefinicao,
  servicoDeDockerfile,
  servicoDeImagem,
  servicoVazio,
  statusEfetivo,
  textoDosArgs,
  voltarParaPredefinicao,
  tomDoEstado,
  urlDoServico,
  type ContextoDaFrase,
} from '../../src/lib/servicos.ts'
import type { MockService, ServicePreset, ServiceStatus } from '../../src/lib/servicos-types.ts'

/** Um serviço salvo como o servidor o devolve; cada teste troca o que interessa. */
function servico(campos: Partial<MockService> = {}): MockService {
  const base = servicoCompleto({
    ...servicoVazio('col-1'),
    id: 'svc-1',
    name: 'node-1',
    mode: 'preset',
    preset: 'node',
    image: 'node:lts-alpine',
    command: ['node', 'server.js'],
    files: [{ path: 'server.js', content: 'console.log(1)\n' }],
    createdAt: '2026-12-21T10:00:00Z',
    updatedAt: '2026-12-21T10:00:00Z',
  })
  // Por cima, sem os padrões: um campo zerado na tela fica zerado no rascunho.
  return { ...base, ...campos }
}

const NODE: ServicePreset = {
  id: 'node',
  name: 'Node.js',
  image: 'node:lts-alpine',
  imageSizeMB: 68,
  command: ['node', 'server.js'],
  port: 8080,
  env: [{ name: 'NODE_ENV', value: 'development' }],
  memoryMiB: 512,
  manifests: ['package.json', 'package-lock.json'],
  install: ['npm', 'install', '--omit=dev'],
  files: [{ path: 'server.js', content: 'const port = process.env.PORT' }],
  readyTimeoutSec: 30,
}

test('a linguagem do editor sai da extensão ou do nome do arquivo', () => {
  const casos: [string, string][] = [
    ['server.js', 'javascript'],
    ['src/rotas.mjs', 'javascript'],
    ['lib/a.cjs', 'javascript'],
    ['server.ts', 'javascript'],
    ['App.tsx', 'javascript'],
    ['package.json', 'json'],
    ['public/index.html', 'xml'],
    ['dados.xml', 'xml'],
    ['schema.graphql', 'graphql'],
    ['server.py', 'python'],
    ['main.go', 'go'],
    ['router.php', 'php'],
    ['app.rb', 'ruby'],
    ['start.sh', 'shell'],
    ['config.yaml', 'yaml'],
    ['config.yml', 'yaml'],
    ['Cargo.toml', 'toml'],
    ['Dockerfile', 'dockerfile'],
    ['docker/Dockerfile.dev', 'dockerfile'],
    ['build.dockerfile', 'dockerfile'],
    ['go.mod', 'plain'],
    ['go.sum', 'plain'],
    ['requirements.txt', 'plain'],
    ['LEIAME', 'plain'],
    ['.env', 'plain'],
    ['notas.md', 'plain'],
  ]
  for (const [caminho, esperada] of casos) assert.equal(linguagemDoArquivo(caminho), esperada, caminho)
})

test('o caminho de um arquivo segue a regra do servidor', () => {
  const casos: [string, string[], string | null][] = [
    ['server.js', [], null],
    ['src/rotas/a.js', [], null],
    ['', [], 'vazio'],
    ['/etc/passwd', [], 'absoluto'],
    ['src\\a.js', [], 'barraInvertida'],
    ['a//b.js', [], 'segmento'],
    ['a/./b.js', [], 'segmento'],
    ['../fora.js', [], 'segmento'],
    ['pasta/', [], 'segmento'],
    ['a\u0000b', [], 'controle'],
    ['a\nb', [], 'controle'],
    ['x'.repeat(257), [], 'longo'],
    ['é'.repeat(129), [], 'longo'],
    ['App.js', ['app.js'], 'repetido'],
    ['app.js', ['app.js'], 'repetido'],
  ]
  for (const [caminho, outros, esperado] of casos) {
    assert.equal(problemaDoCaminho(caminho, outros), esperado, JSON.stringify(caminho))
  }
})

test('os campos que o servidor recusaria são apontados antes de salvar', () => {
  assert.deepEqual(problemasDoServico(servico()), [])
  const casos: [Partial<MockService>, string][] = [
    [{ name: '' }, 'nome'],
    [{ name: 'Node' }, 'nome'],
    [{ name: '-x' }, 'nome'],
    [{ name: 'a'.repeat(49) }, 'nome'],
    [{ port: 0 }, 'porta'],
    [{ port: 65536 }, 'porta'],
    [{ port: 80.5 }, 'porta'],
    [{ pathPrefix: 'api' }, 'prefixo'],
    [{ pathPrefix: '/api/' }, 'prefixo'],
    [{ pathPrefix: '/a b' }, 'prefixo'],
    [{ pathPrefix: '/a/../b' }, 'prefixo'],
    [{ image: '  ' }, 'imagem'],
    [{ mode: 'image', image: '' }, 'imagem'],
    [{ mode: 'dockerfile', image: '', dockerfile: 'Dockerfile' }, 'dockerfile'],
    [{ memoryMiB: 64 }, 'memoria'],
    [{ memoryMiB: 5000 }, 'memoria'],
    [{ cpus: 0.3 }, 'cpus'],
    [{ cpus: 5 }, 'cpus'],
    [{ readyTimeoutSec: 0 }, 'prazo'],
    [{ readyTimeoutSec: 301 }, 'prazo'],
    [{ user: 'root' }, 'usuario'],
    [{ user: '99999999999' }, 'usuario'],
    [{ workdir: '/' }, 'pasta'],
    [{ workdir: 'app' }, 'pasta'],
    [{ workdir: '/app/../etc' }, 'pasta'],
    [{ env: [{ name: 'PORT', value: '1' }] }, 'variaveis'],
    [{ env: [{ name: '1A', value: '1' }] }, 'variaveis'],
  ]
  for (const [campos, esperado] of casos) {
    assert.deepEqual(problemasDoServico(servico(campos)), [esperado], JSON.stringify(campos))
  }
  // Prefixo com segmentos e usuário numérico (incluindo root e uids arbitrários).
  for (const campos of [{ pathPrefix: '/auth/v1' }, { user: '1000:1000' }, { user: '0:0' }, { user: '65533' }, { user: '65533:0' }, { cpus: 0.25 }]) {
    assert.deepEqual(problemasDoServico(servico(campos)), [], JSON.stringify(campos))
  }
  // O modo dockerfile não pede imagem; pede o Dockerfile entre os arquivos.
  assert.deepEqual(
    problemasDoServico(servico({ mode: 'dockerfile', image: '', files: [{ path: 'Dockerfile', content: 'FROM x' }] })),
    [],
  )
})

test('as variáveis: do Resqui, repetidas, fora da regra; a linha em branco não conta', () => {
  const todas = [
    { name: 'A', value: '1' },
    { name: 'A', value: '2' },
  ]
  assert.equal(problemaDaVariavel(todas[0], todas), 'repetida')
  assert.equal(problemaDaVariavel({ name: 'HOME', value: '' }, []), 'doResqui')
  assert.equal(problemaDaVariavel({ name: 'RESQUI_X', value: '' }, []), 'doResqui')
  assert.equal(problemaDaVariavel({ name: 'a-b', value: '' }, []), 'invalida')
  assert.equal(problemaDaVariavel({ name: '', value: '' }, []), null)
  assert.equal(problemaDaVariavel({ name: '', value: 'x' }, []), 'invalida')
})

test('os tetos dos arquivos: quantos, cada um e o total', () => {
  assert.equal(problemaDosArquivos([]), null)
  const grande = 'x'.repeat((1 << 20) + 1)
  assert.deepEqual(problemaDosArquivos([{ path: 'a', content: grande }]), { tipo: 'grande', caminho: 'a' })
  const quase = 'x'.repeat(1 << 20)
  const nove = Array.from({ length: 9 }, (_, i) => ({ path: `f${i}`, content: quase }))
  assert.deepEqual(problemaDosArquivos(nove), { tipo: 'totalGrande' })
  const muitos = Array.from({ length: 501 }, (_, i) => ({ path: `f${i}`, content: '' }))
  assert.deepEqual(problemaDosArquivos(muitos), { tipo: 'muitos' })
})

test('argumentos como texto, um por linha, sem as linhas em branco', () => {
  assert.equal(argsDoTexto(''), undefined)
  assert.equal(argsDoTexto('\n  \n'), undefined)
  assert.deepEqual(argsDoTexto('node\nserver.js\n'), ['node', 'server.js'])
  assert.deepEqual(argsDoTexto('sh\r\n-c\r\nphp -S 0.0.0.0:$PORT router.php'), ['sh', '-c', 'php -S 0.0.0.0:$PORT router.php'])
  assert.equal(textoDosArgs(['node', 'server.js']), 'node\nserver.js')
  assert.equal(textoDosArgs(undefined), '')
})

test('o envio: nomes aparados, inteiros onde o servidor lê inteiros, sem o tamanho das listagens', () => {
  const envio = paraEnvioDoServico(
    servico({
      name: ' node-1 ',
      port: 8080.7,
      pathPrefix: '',
      user: '  ',
      env: [
        { name: ' A ', value: '1' },
        { name: '', value: '' },
      ],
      files: [{ path: 'a.js', content: 'x', size: 1 }],
    }),
  )
  assert.equal(envio.name, 'node-1')
  assert.equal(envio.port, 8080)
  assert.equal(envio.pathPrefix, '/')
  assert.equal(envio.user, undefined)
  assert.deepEqual(envio.env, [{ name: 'A', value: '1' }])
  assert.deepEqual(envio.files, [{ path: 'a.js', content: 'x' }])
})

test('rascunho sujo: o que o Salvar mandaria, sem a identidade, o ligado e a aprovação', () => {
  const salvo = servico()
  assert.equal(servicoAlterado(salvo, null), true, 'nunca salvo é sempre alterado')
  assert.equal(servicoAlterado({ ...salvo }, salvo), false)
  assert.equal(servicoAlterado({ ...salvo, enabled: false, approved: false, updatedAt: 'outro' }, salvo), false)
  assert.equal(servicoAlterado({ ...salvo, env: [{ name: '', value: '' }] }, salvo), false, 'linha nova em branco')
  assert.equal(servicoAlterado({ ...salvo, files: [{ path: 'server.js', content: 'console.log(1)\n', size: 15 }] }, salvo), false)
  assert.equal(servicoAlterado({ ...salvo, port: 3000 }, salvo), true)
  assert.equal(servicoAlterado({ ...salvo, files: [{ path: 'server.js', content: 'mudou' }] }, salvo), true)
  assert.equal(servicoAlterado({ ...salvo, stripPrefix: true }, salvo), true)
  // false e ausente são o mesmo para um booleano que o servidor omite.
  assert.equal(servicoAlterado({ ...salvo, stripPrefix: undefined }, { ...salvo, stripPrefix: false }), false)
})

test('os alvos da última geração (aiTargets) não sujam a aba, e o Salvar os repassa como leu', () => {
  const salvo = { ...servico(), aiTargets: ['r1', 'r2'] }
  // Não é editável na aba: o diálogo de geração os grava; diferir não é edição.
  assert.equal(servicoAlterado({ ...salvo, aiTargets: ['r3'] }, salvo), false)
  assert.equal(servicoAlterado({ ...salvo, aiTargets: undefined }, salvo), false)
  // A edição de verdade continua contando.
  assert.equal(servicoAlterado({ ...salvo, aiTargets: ['r3'], port: 3000 }, salvo), true)
  assert.deepEqual(paraEnvioDoServico(salvo).aiTargets, ['r1', 'r2'])
})

test('nome e prefixo de um serviço novo não colidem com os da coleção', () => {
  assert.equal(nomeLivre('node', []), 'node-1')
  assert.equal(nomeLivre('node', ['node-1', 'node-2']), 'node-3')
  assert.equal(nomeLivre('Serviço Ágil', []), 'servico-agil-1')
  assert.equal(prefixoLivre('node-1', []), '/')
  assert.equal(prefixoLivre('node-2', ['/']), '/node-2')
  assert.equal(prefixoLivre('node-2', ['/', '/node-2']), '/node-2-2')
})

test('o serviço da predefinição copia o exemplo e nasce com a rede da construção automática', () => {
  const s = servicoDaPredefinicao(NODE, 'col-1', { nomes: ['node-1'], prefixos: ['/'] })
  assert.equal(s.name, 'node-2')
  assert.equal(s.pathPrefix, '/node-2')
  assert.equal(s.mode, 'preset')
  assert.equal(s.preset, 'node')
  assert.equal(s.image, 'node:lts-alpine')
  // O comando e a instalação não são copiados: vazios, valem os da
  // predefinição, que o servidor lê a cada subida (um conserto na
  // predefinição chega a quem já tem o serviço).
  assert.equal(s.command, undefined)
  assert.equal(s.install, undefined)
  assert.equal(s.readyTimeoutSec, 30)
  // Automática: um package.json adicionado depois liga a internet sem ação manual.
  assert.equal(s.buildNetwork, 'auto')
  assert.equal(s.enabled, true)
  assert.equal(s.approved, true)
  assert.notEqual(s.files?.[0], NODE.files?.[0], 'o arquivo é uma cópia')
  const comManifesto = servicoDaPredefinicao(
    { ...NODE, files: [...(NODE.files ?? []), { path: 'package.json', content: '{}' }] },
    'col-1',
    { nomes: [], prefixos: [] },
  )
  assert.equal(comManifesto.buildNetwork, 'auto')
  assert.equal(servicoVazio('col-1').buildNetwork, 'auto', 'o serviço em branco também')
  assert.equal(servicoDeDockerfile('col-1', { nomes: [], prefixos: [] }, 'servico', NODE).buildNetwork, 'auto')
  assert.equal(servicoCompleto({ collectionId: 'c1' }).buildNetwork, 'auto', 'ausente é automática')
  assert.equal(
    servicoDaPredefinicao({ ...NODE, id: 'go', readyTimeoutSec: 120 }, 'col-1', { nomes: [], prefixos: [] })
      .readyTimeoutSec,
    120,
    'o prazo da predefinição vale (adendo 12.6)',
  )
})

test('o modo Dockerfile nasce com um Dockerfile a partir da imagem do Node e o exemplo dele', () => {
  const s = servicoDeDockerfile('col-1', { nomes: [], prefixos: [] }, 'servico', NODE)
  assert.equal(s.mode, 'dockerfile')
  assert.equal(s.dockerfile, 'Dockerfile')
  assert.match(s.files?.[0].content ?? '', /^FROM node:lts-alpine\n/)
  assert.ok(s.files?.some((f) => f.path === 'server.js'))
  assert.deepEqual(problemasDoServico(s), [])
})

test('o arquivo que a aba abre é o do comando', () => {
  assert.equal(arquivoInicial(servico({ files: [{ path: 'package.json', content: '' }, { path: 'server.js', content: '' }] })), 'server.js')
  assert.equal(arquivoInicial(servico({ command: undefined, files: [{ path: 'go.mod', content: '' }, { path: 'main.go', content: '' }] })), 'main.go')
  assert.equal(arquivoInicial(servico({ files: [] })), null)
})

test('o endereço do serviço é a base do mock com o prefixo; sem mock no ar, nenhum', () => {
  assert.equal(urlDoServico('http://127.0.0.1:4010', '/'), 'http://127.0.0.1:4010/')
  assert.equal(urlDoServico('http://127.0.0.1:4010/', '/auth'), 'http://127.0.0.1:4010/auth')
  assert.equal(urlDoServico('', '/'), null)
  assert.equal(urlDoServico(undefined, '/'), null)
})

const CTX: ContextoDaFrase = { port: 8080, memoryMiB: 512, readyTimeoutSec: 30, mode: 'preset' }

function frase(status: Partial<ServiceStatus>, ctx: Partial<ContextoDaFrase> = {}, idioma: 'pt-BR' | 'en' | 'es' = 'pt-BR') {
  return fraseDoEstado(
    textosDe(idioma),
    { serviceId: 'svc-1', state: 'stopped', since: '', ...status } as ServiceStatus,
    { ...CTX, ...ctx },
  )
}

test('o selo do ligado à espera da porta não diz "Desligado" ao lado do interruptor ligado', () => {
  const pt = textosDe('pt-BR')
  assert.equal(nomeDoStatus(pt, { state: 'stopped', reason: 'port-off' }), 'Esperando o servidor mock')
  assert.equal(nomeDoStatus(pt, { state: 'stopped' }), 'Desligado', 'o desligado pela pessoa continua assim')
  assert.equal(nomeDoStatus(pt, null), 'Desligado')
  assert.equal(nomeDoStatus(pt, { state: 'ready' }), 'No ar')
  assert.equal(nomeDoStatus(textosDe('en'), { state: 'stopped', reason: 'port-off' }), 'Waiting for the mock server')
  assert.equal(nomeDoStatus(textosDe('es'), { state: 'stopped', reason: 'port-off' }), 'Esperando el servidor de mocks')
})

test('releitura da lista: com o mock ligado sempre; desligado, só até tudo parar (tela-8)', () => {
  assert.equal(releituraNecessaria(true, ['stopped']), true)
  assert.equal(releituraNecessaria(true, []), false, 'sem serviço, nada a reler')
  // O servidor para os serviços em segundo plano: logo depois de desligar a
  // porta a lista ainda diz `ready`, e sem reler o ponto ficava verde.
  assert.equal(releituraNecessaria(false, ['ready']), true)
  assert.equal(releituraNecessaria(false, ['stopped', 'starting']), true)
  assert.equal(releituraNecessaria(false, ['stopped', 'needs-approval', 'untrusted']), false)
})

test('a frase de cada estado e motivo (contrato 11, 4.10)', () => {
  const casos: [Partial<ServiceStatus>, Partial<ContextoDaFrase>, string | null][] = [
    // Sem frase: o selo, a linha do endereço, a faixa "Confiar" ou o quadro
    // sem motor já dizem.
    [{ state: 'stopped' }, {}, null],
    [{ state: 'stopped', reason: 'port-off' }, {}, null],
    [{ state: 'untrusted' }, {}, null],
    [{ state: 'no-engine', reason: 'engine-down', engine: 'docker' }, {}, null],
    [{ state: 'ready', readyMs: 420 }, {}, null],
    [{ state: 'sleeping' }, {}, 'Sobe na primeira requisição.'],
    [{ state: 'needs-approval' }, {}, 'Veio de um arquivo importado. Confira o que ele roda antes de ligar.'],
    [
      { state: 'needs-image', image: 'node:lts-alpine' },
      {},
      'A imagem node:lts-alpine não está neste computador.',
    ],
    [
      { state: 'needs-image', image: 'empresa/api:2' },
      {},
      'A imagem empresa/api:2 não está neste computador.',
    ],
    [{ state: 'needs-image', image: 'x/y:1', reason: 'pull-not-found' }, {}, 'A imagem x/y:1 não existe no registro (ou é privada).'],
    // A imagem de outra arquitetura roda emulada, em qualquer modo: o
    // `needs-image` é sempre a imagem que falta, com ou sem `emulated`.
    [
      { state: 'needs-image', image: 'x/y:1', emulated: true, detail: 'amd64' },
      {},
      'A imagem x/y:1 não está neste computador.',
    ],
    [{ state: 'pulling', image: 'node:lts-alpine' }, {}, 'Baixando node:lts-alpine…'],
    [{ state: 'building', detail: 'package.json' }, {}, 'Instalando dependências (package.json)…'],
    [{ state: 'building' }, { mode: 'dockerfile' }, 'Construindo o Dockerfile…'],
    [{ state: 'starting' }, {}, 'Esperando o servidor abrir a porta 8080…'],
    [{ state: 'exited', reason: 'exit', exitCode: 1 }, {}, 'O servidor saiu com o código 1. Veja o console.'],
    [
      { state: 'exited', reason: 'memory', exitCode: 137 },
      {},
      'O servidor foi encerrado. Passou de 512 MiB de memória ou foi parado por fora do Resqui.',
    ],
    [{ state: 'failed', reason: 'build', detail: '[3/4] RUN npm ci' }, {}, 'A construção falhou em [3/4] RUN npm ci. Veja o console.'],
    [{ state: 'failed', reason: 'no-buildx' }, {}, 'Falta o BuildKit (buildx) no Docker deste computador. Atualize o Docker Desktop.'],
    [
      { state: 'limit', detail: '2048/2457' },
      {},
      'Os serviços no ar já usam 2048 de 2457 MiB. Desligue outro ou diminua a memória deste.',
    ],
    [{ state: 'limit' }, {}, 'Já há 8 serviços no ar, o máximo. Desligue outro para ligar este.'],
  ]
  for (const [status, ctx, esperada] of casos) assert.equal(frase(status, ctx)?.texto ?? null, esperada, JSON.stringify(status))
  // O servidor preso a ::1 é o caso que a frase do prazo precisa citar.
  assert.match(frase({ state: 'failed', reason: 'not-listening' })?.texto ?? '', /::1/)
  // Um erro continua em vermelho.
  assert.equal(frase({ state: 'exited', reason: 'exit', exitCode: 1 })?.tom, 'erro')
  // Um estado que a tela não conhece não fica em branco.
  assert.ok(frase({ state: 'novo-estado' as ServiceStatus['state'] })?.texto)
  assert.equal(frase({ state: 'sleeping' }, {}, 'es')?.texto, 'Arranca con la primera solicitud.')
})

test('a dica do selo: a porta e o tempo de quem está no ar, e nada nos outros estados', () => {
  const st = (campos: Partial<ServiceStatus>) => ({ serviceId: 's1', state: 'ready', since: '', ...campos }) as ServiceStatus
  const pt = textosDe('pt-BR')
  assert.equal(dicaDoSelo(pt, st({ readyMs: 420 }), { port: 8080 }), 'Porta 8080 no contêiner, pronto em 420 ms')
  assert.equal(dicaDoSelo(pt, st({}), { port: 8080 }), 'Porta 8080 no contêiner')
  assert.equal(dicaDoSelo(pt, st({ state: 'stopped' }), { port: 8080 }), undefined)
  // A duração sai no formato do idioma em vigor: na tela, é o mesmo dos textos.
  definirIdioma('en')
  assert.equal(dicaDoSelo(textosDe('en'), st({ readyMs: 1500 }), { port: 8080 }), 'Port 8080 in the container, ready in 1.5 s')
  definirIdioma('pt-BR')
  // O tempo no selo só fora dos neutros.
  assert.deepEqual(['stopped', 'sleeping', 'novo-estado'].map(mostraDesdeQuando), [false, false, false])
  assert.deepEqual(['ready', 'failed', 'pulling', 'no-engine'].map(mostraDesdeQuando), [true, true, true, true])
})

test('o tom do estado e quando o botão de baixar aparece', () => {
  assert.equal(tomDoEstado('ready'), 'ok')
  assert.equal(tomDoEstado('starting'), 'andamento')
  assert.equal(tomDoEstado('failed'), 'erro')
  assert.equal(tomDoEstado('needs-image'), 'aviso')
  assert.equal(tomDoEstado('desconhecido'), 'neutro')
  const s = (status: Partial<ServiceStatus>) => ({ serviceId: 'x', state: 'stopped', since: '', ...status }) as ServiceStatus
  assert.equal(ofereceBaixar(s({ state: 'needs-image' })), true)
  assert.equal(ofereceBaixar(s({ state: 'needs-image', reason: 'pull-limit' })), true)
  assert.equal(ofereceBaixar(s({ state: 'needs-image', reason: 'pull-auth' })), false, 'o registro pede login: é o terminal')
  assert.equal(ofereceBaixar(s({ state: 'needs-image', reason: 'pull-not-found' })), false)
  assert.equal(ofereceBaixar(s({ state: 'ready' })), false)
})

test('o comando mostrado para aprovar deixa ver onde cada argumento começa e termina', () => {
  assert.equal(comandoParaMostrar(['node', 'server.js']), 'node server.js')
  assert.equal(comandoParaMostrar(['npm', 'ci', '--omit=dev']), 'npm ci --omit=dev')
  // Um `sh -c` leva o roteiro inteiro num argumento só: sem as aspas, o texto
  // diria `sh -c php`, com o resto como parâmetros.
  assert.equal(
    comandoParaMostrar(['sh', '-c', 'php -S 0.0.0.0:$PORT router.php']),
    "sh -c 'php -S 0.0.0.0:$PORT router.php'",
  )
  assert.equal(
    comandoParaMostrar(['sh', '-c', 'cp go.mod /tmp/go.mod && { cp go.sum /tmp/go.sum 2>/dev/null || true; } && exec go run -modfile=/tmp/go.mod .']),
    "sh -c 'cp go.mod /tmp/go.mod && { cp go.sum /tmp/go.sum 2>/dev/null || true; } && exec go run -modfile=/tmp/go.mod .'",
  )
  // A aspa simples de dentro sai fechando, escapando e reabrindo, como no shell.
  assert.equal(comandoParaMostrar(['echo', "it's"]), "echo 'it'\\''s'")
  assert.equal(comandoParaMostrar(['printf', '']), "printf ''")
  assert.equal(comandoParaMostrar([]), '')
  // Sem aspas só o que é de letras, números e _ . / : @ % + , - = (o = não
  // no começo): o que algum shell interpreta, e o que não se vê, ganha aspas.
  assert.equal(comandoParaMostrar(['go', 'run', '-modfile=/tmp/go.mod', '.']), 'go run -modfile=/tmp/go.mod .')
  assert.equal(comandoParaMostrar(['echo', '[ab].go', '=ls', 'a^b', '~/x']), "echo '[ab].go' '=ls' 'a^b' '~/x'")
  assert.equal(comandoParaMostrar(['echo', 'a\u200bb', 'café', 'a\nb']), "echo 'a\u200bb' 'café' 'a\nb'")
  // Duas listas diferentes nunca dão o mesmo texto.
  assert.notEqual(comandoParaMostrar(['a b']), comandoParaMostrar(['a', 'b']))
  assert.notEqual(comandoParaMostrar(['a', '']), comandoParaMostrar(['a']))
})

test('o arquivo que a aba abre: o do comando; sem comando, o de nome de entrada, e não o primeiro da ordem alfabética', () => {
  const arq = (...caminhos: string[]) => caminhos.map((path) => ({ path, content: '' }))
  // O serviço de uma predefinição não guarda o comando dela.
  assert.equal(arquivoInicial(servico({ command: undefined, files: arq('db.js', 'server.js', 'package.json') })), 'server.js')
  assert.equal(arquivoInicial(servico({ command: undefined, files: arq('app.py', 'server.py', 'requirements.txt') })), 'server.py')
  assert.equal(arquivoInicial(servico({ command: undefined, files: arq('auth.go', 'go.mod', 'main.go') })), 'main.go')
  assert.equal(arquivoInicial(servico({ command: undefined, files: arq('lib.php', 'router.php') })), 'router.php')
  // O comando escrito no serviço vale antes do nome.
  assert.equal(arquivoInicial(servico({ command: ['node', 'db.js'], files: arq('db.js', 'server.js') })), 'db.js')
  // Só na raiz: um src/server.js não passa na frente do arquivo da raiz.
  assert.equal(arquivoInicial(servico({ command: undefined, files: arq('a.js', 'src/server.js') })), 'a.js')
  // Sem nome de entrada, o primeiro de código; sem código, o primeiro.
  assert.equal(arquivoInicial(servico({ command: undefined, files: arq('b.js', 'a.js', 'package.json') })), 'a.js')
  assert.equal(arquivoInicial(servico({ command: undefined, files: arq('package.json') })), 'package.json')
  assert.equal(arquivoInicial(servico({ command: undefined, files: [] })), null)
})

test('imagensDoDockerfile: FROM de cada estágio e COPY --from de imagem; sem scratch, estágios, comentários nem repetição', () => {
  const texto = [
    '# FROM comentario:1',
    'FROM --platform=linux/arm64 golang:1-alpine AS build',
    'RUN go build \\',
    '  -o /app .',
    'FROM scratch',
    'COPY --from=build /app /app',
    'COPY --from=nginx:alpine /etc/nginx /etc/nginx',
    'from python:3-alpine',
    'FROM golang:1-alpine',
  ].join('\n')
  assert.deepEqual(imagensDoDockerfile(texto), ['golang:1-alpine', 'nginx:alpine', 'python:3-alpine'])
  assert.deepEqual(imagensDoDockerfile(''), [])
})

test('statusEfetivo: o importado não aprovado espera aprovação mesmo desligado; o resto fica como o servidor disse', () => {
  const st = (state: ServiceStatus['state']): ServiceStatus => ({ serviceId: 's1', state, since: '2026-12-21T00:00:00Z' })
  const naoAprovado = { id: 's1', approved: false }
  assert.equal(statusEfetivo(naoAprovado, st('stopped'))?.state, 'needs-approval')
  assert.equal(statusEfetivo(naoAprovado, st('sleeping'))?.state, 'needs-approval')
  assert.equal(statusEfetivo(naoAprovado, null)?.state, 'needs-approval', 'antes do primeiro estado também')
  assert.equal(statusEfetivo(naoAprovado, st('untrusted'))?.state, 'untrusted', 'coleção de agente vem antes')
  assert.equal(statusEfetivo(naoAprovado, st('no-engine'))?.state, 'no-engine')
  assert.equal(statusEfetivo({ id: 's1', approved: true }, st('stopped'))?.state, 'stopped')
  assert.equal(statusEfetivo(null, st('stopped'))?.state, 'stopped', 'serviço nunca salvo: o que veio')
})

test('predefinição num prefixo que não é a raiz tira o prefixo: o exemplo responde em /hello', () => {
  const preset = { id: 'python', name: 'Python', image: 'python:3-alpine', imageSizeMB: 20, port: 8080, memoryMiB: 512 } as ServicePreset
  const primeiro = servicoDaPredefinicao(preset, 'c1', { nomes: [], prefixos: [] })
  assert.equal(primeiro.pathPrefix, '/')
  assert.ok(!primeiro.stripPrefix, 'na raiz não há o que tirar')
  const segundo = servicoDaPredefinicao(preset, 'c1', { nomes: ['node-1'], prefixos: ['/'] })
  assert.equal(segundo.pathPrefix, '/python-1')
  assert.equal(segundo.stripPrefix, true)
  const doDockerfile = servicoDeDockerfile('c1', { nomes: ['node-1'], prefixos: ['/'] }, 'servico', null)
  assert.equal(doDockerfile.stripPrefix, true)
})

// --- botões pelo estado "ligado" do servidor ---

test('os botões do cabeçalho seguem o ligado do servidor e o estado (13.1)', () => {
  const st = (state: ServiceStatus['state'], reason?: ServiceStatus['reason']): ServiceStatus => ({
    serviceId: 's1',
    state,
    since: '',
    ...(reason ? { reason } : {}),
  })
  // Quem liga e desliga é o interruptor. Desligado, não há o que reiniciar.
  assert.deepEqual(botoesDoServico(false, st('stopped')), { reiniciar: false })
  assert.deepEqual(botoesDoServico(false, null), { reiniciar: false })
  // Ligado e no ar, ou dormindo.
  assert.deepEqual(botoesDoServico(true, st('ready')), { reiniciar: true })
  assert.deepEqual(botoesDoServico(true, st('sleeping')), { reiniciar: true })
  // Ligado e caído: o Reiniciar é quem o levanta.
  assert.deepEqual(botoesDoServico(true, st('exited', 'exit')), { reiniciar: true })
  assert.deepEqual(botoesDoServico(true, st('failed', 'build')), { reiniciar: true })
  // Ligado à espera da porta do mock: sobe sozinho quando ela ligar.
  assert.deepEqual(botoesDoServico(true, st('stopped', 'port-off')), { reiniciar: false })
  // O servidor recusa os dois primeiros com 409; o quadro sem motor já tem o "Verificar de novo".
  for (const estado of ['needs-approval', 'untrusted', 'no-engine'] as const) {
    assert.deepEqual(botoesDoServico(true, st(estado)), { reiniciar: false }, estado)
  }
})

test('voltar a Origem para Predefinição repõe a predefinição e a imagem dela', () => {
  const PYTHON: Pick<ServicePreset, 'id' | 'image'> = { id: 'python', image: 'python:3-alpine' }
  const lista = [NODE, PYTHON]
  const fora = { preset: undefined, image: 'wiremock/wiremock:3' }
  // A do serviço salvo, com a imagem salva (pode ser outra versão da linguagem).
  assert.deepEqual(voltarParaPredefinicao(fora, { mode: 'preset', preset: 'python', image: 'python:3.12' }, lista), {
    mode: 'preset',
    preset: 'python',
    image: 'python:3.12',
  })
  // A linguagem trocada e ainda não salva vale mais que a salva.
  const salvoEmNode = { mode: 'preset' as const, preset: 'node' as const, image: 'node:lts-alpine' }
  assert.deepEqual(voltarParaPredefinicao({ ...fora, image: 'python:3-alpine' }, salvoEmNode, lista), {
    mode: 'preset',
    preset: 'python',
    image: 'python:3-alpine',
  })
  // E a versão digitada e não salva fica.
  for (const image of ['node:22-alpine', 'node', 'node:22@sha256:abc']) {
    assert.deepEqual(voltarParaPredefinicao({ ...fora, image }, salvoEmNode, lista), { mode: 'preset', preset: 'node', image })
  }
  // Uma imagem de outro registro não é a da linguagem: volta a salva.
  assert.deepEqual(voltarParaPredefinicao({ ...fora, image: 'localhost:5000/node:22' }, salvoEmNode, lista), salvoEmNode)
  // Sem uma salva: a da imagem que está no campo; senão, a primeira.
  const imagemPronta = { mode: 'image' as const, preset: undefined, image: 'x:1' }
  assert.deepEqual(voltarParaPredefinicao({ ...fora, image: 'python:3-alpine' }, imagemPronta, lista), {
    mode: 'preset',
    preset: 'python',
    image: 'python:3-alpine',
  })
  assert.deepEqual(voltarParaPredefinicao(fora, null, lista), { mode: 'preset', preset: 'node', image: 'node:lts-alpine' })
  // O rascunho que ainda tem a dele não muda; sem a lista, só o modo.
  assert.deepEqual(voltarParaPredefinicao({ preset: 'node', image: 'node:22' }, null, lista), { mode: 'preset' })
  assert.deepEqual(voltarParaPredefinicao(fora, null, null), { mode: 'preset' })
})

// --- rede efetiva da construção ---

/** Manifestos de cada predefinição retornados por GET /api/services/presets (service.ServicePresetManifests). */
const MANIFESTOS: Record<string, string[]> = {
  node: ['package.json', 'package-lock.json'],
  bun: ['package.json', 'bun.lock'],
  python: ['requirements.txt'],
  go: ['go.mod', 'go.sum'],
  php: [],
}

test('a rede efetiva da construção: a mesma tabela de entity.MockService.BuildNeedsInternet (13.2)', () => {
  const arq = (...caminhos: string[]) => caminhos.map((path) => ({ path, content: '' }))
  // [modo, predefinição, buildNetwork, arquivos, internet esperada, porquê]
  const casos: [MockService['mode'], string | undefined, MockService['buildNetwork'], string[], boolean, string][] = [
    // A escolha escrita vale sempre, em qualquer modo.
    ['preset', 'node', 'internet', [], true, 'escolhida'],
    ['preset', 'node', 'none', ['package.json'], false, 'escolhida'],
    ['dockerfile', undefined, 'none', ['Dockerfile'], false, 'escolhida'],
    ['image', undefined, 'internet', [], true, 'escolhida'],
    // Automática: o Dockerfile próprio tem internet.
    ['dockerfile', undefined, 'auto', ['Dockerfile'], true, 'dockerfile'],
    // Automática na predefinição: qualquer manifesto dela entre os arquivos.
    ['preset', 'node', 'auto', ['server.js'], false, 'nadaAInstalar'],
    ['preset', 'node', 'auto', ['server.js', 'package.json'], true, 'manifesto'],
    ['preset', 'node', 'auto', ['package-lock.json'], true, 'manifesto'],
    ['preset', 'bun', 'auto', ['bun.lock'], true, 'manifesto'],
    ['preset', 'python', 'auto', ['server.py', 'requirements.txt'], true, 'manifesto'],
    ['preset', 'go', 'auto', ['go.mod', 'main.go'], true, 'manifesto'],
    ['preset', 'php', 'auto', ['router.php', 'composer.json'], false, 'nadaAInstalar'],
    // O manifesto fora da raiz não conta (o servidor compara o caminho inteiro).
    ['preset', 'node', 'auto', ['src/package.json'], false, 'nadaAInstalar'],
    // O manifesto de outra predefinição não conta.
    ['preset', 'python', 'auto', ['package.json'], false, 'nadaAInstalar'],
    // Imagem pronta não constrói.
    ['image', undefined, 'auto', ['package.json'], false, 'nadaAInstalar'],
  ]
  for (const [mode, preset, buildNetwork, caminhos, internet, porque] of casos) {
    const s = { mode, preset: preset as MockService['preset'], buildNetwork, files: arq(...caminhos) }
    const r = construcaoTemInternet(s, preset ? { manifests: MANIFESTOS[preset] } : null)
    assert.deepEqual([r.internet, r.porque], [internet, porque], JSON.stringify([mode, preset, buildNetwork, caminhos]))
  }
  // O manifesto que ligou é dito, para a frase.
  assert.equal(
    construcaoTemInternet({ mode: 'preset', preset: 'node', buildNetwork: 'auto', files: arq('package.json') }, { manifests: MANIFESTOS.node }).manifesto,
    'package.json',
  )
  // Sem as predefinições lidas, a predefinição conta como sem manifesto.
  assert.equal(construcaoTemInternet({ mode: 'preset', preset: 'node', buildNetwork: 'auto', files: arq('package.json') }, null).internet, false)
})

test('a construção e a instalação que ela roda: o espelho de NeedsBuild e da instalacao do gerente', () => {
  const node = { id: 'node' as const, manifests: MANIFESTOS.node, install: ['npm', 'install', '--omit=dev'] }
  const go = { id: 'go' as const, manifests: MANIFESTOS.go, install: ['go', 'mod', 'download'] }
  const arq = (path: string, content = '') => ({ path, content })
  assert.equal(precisaConstruir({ mode: 'preset', preset: 'node', files: [arq('server.js')] }, node), false)
  assert.equal(precisaConstruir({ mode: 'preset', preset: 'node', files: [arq('package.json')] }, node), true)
  // Só a trava de versão não pede construção (o manifesto principal é o primeiro).
  assert.equal(precisaConstruir({ mode: 'preset', preset: 'node', files: [arq('package-lock.json')] }, node), false)
  // No Go, só com require.
  assert.equal(precisaConstruir({ mode: 'preset', preset: 'go', files: [arq('go.mod', 'module exemplo\n\ngo 1.27\n')] }, go), false)
  assert.equal(
    precisaConstruir({ mode: 'preset', preset: 'go', files: [arq('go.mod', 'module exemplo\n\nrequire github.com/coder/websocket v1.8.14\n')] }, go),
    true,
  )
  assert.equal(precisaConstruir({ mode: 'dockerfile', files: [] }, null), true)
  assert.equal(precisaConstruir({ mode: 'image', files: [arq('package.json')] }, node), false)

  assert.deepEqual(instalacaoEfetiva({ preset: 'node', files: [arq('package.json')] }, node), ['npm', 'install', '--omit=dev'])
  assert.deepEqual(
    instalacaoEfetiva({ preset: 'node', files: [arq('package.json'), arq('package-lock.json')] }, node),
    ['npm', 'ci', '--omit=dev'],
    'com a trava, npm ci',
  )
  assert.deepEqual(instalacaoEfetiva({ preset: 'node', install: ['npm', 'i'], files: [] }, node), ['npm', 'i'], 'a escrita vale')
  assert.deepEqual(instalacaoEfetiva({ preset: 'node', files: [] }, null), [], 'sem a predefinição lida, nada se supõe')
})

test('os nomes e prefixos ocupados de uma coleção (tela-11)', () => {
  assert.deepEqual(ocupadosDe([{ name: 'node-1', pathPrefix: '/' }, { name: 'auth', pathPrefix: '/auth' }]), {
    nomes: ['node-1', 'auth'],
    prefixos: ['/', '/auth'],
  })
})

test('o Aprovar espera a lista das predefinições só no modo preset, e não depois de a leitura falhar (seg-3)', () => {
  const lista = [{ id: 'node' as const, name: 'Node.js', image: 'node:lts-alpine', imageSizeMB: 68, port: 8080, memoryMiB: 512, readyTimeoutSec: 30 }]
  assert.equal(aprovacaoEsperaAsPredefinicoes({ mode: 'preset' }, null, null), true, 'lendo: espera')
  assert.equal(aprovacaoEsperaAsPredefinicoes({ mode: 'preset' }, null, 'falhou'), false, 'falhou: o lado seguro, sem esperar')
  assert.equal(aprovacaoEsperaAsPredefinicoes({ mode: 'preset' }, lista, null), false, 'lida')
  assert.equal(aprovacaoEsperaAsPredefinicoes({ mode: 'image' }, null, null), false, 'imagem pronta não depende dela')
  assert.equal(aprovacaoEsperaAsPredefinicoes({ mode: 'dockerfile' }, null, null), false, 'Dockerfile próprio também não')
})

test('headersDaRequisicaoDoServico: liga X-Resqui-Mock só quando há mock GET cobrindo o prefixo', () => {
  const go1 = { collectionId: 'col-1', name: 'go-1', pathPrefix: '/grpc' }
  const mocks = [
    { collectionId: 'col-1', enabled: true, method: 'GET', path: '/' },
    { collectionId: 'col-1', enabled: true, method: 'GET', path: '/ola' },
  ]
  assert.deepEqual(headersDaRequisicaoDoServico(go1, mocks), [{ key: 'X-Resqui-Mock', value: 'go-1', enabled: false }])
  assert.deepEqual(
    headersDaRequisicaoDoServico(go1, [...mocks, { collectionId: 'col-1', enabled: false, method: 'GET', path: '/grpc' }]),
    [{ key: 'X-Resqui-Mock', value: 'go-1', enabled: false }],
    'mock desligado não cobre a rota',
  )
  assert.deepEqual(
    headersDaRequisicaoDoServico(go1, [...mocks, { collectionId: 'col-1', enabled: true, method: 'POST', path: '/grpc' }]),
    [{ key: 'X-Resqui-Mock', value: 'go-1', enabled: false }],
    'outro método não cobre o GET inicial',
  )
  assert.deepEqual(
    headersDaRequisicaoDoServico(go1, [...mocks, { collectionId: 'col-2', enabled: true, method: 'GET', path: '/grpc' }]),
    [{ key: 'X-Resqui-Mock', value: 'go-1', enabled: false }],
    'mock de outra coleção não conta',
  )
  assert.deepEqual(
    headersDaRequisicaoDoServico(go1, [...mocks, { collectionId: 'col-1', enabled: true, method: 'GET', path: '/grpc/' }]),
    [{ key: 'X-Resqui-Mock', value: 'go-1', enabled: true }],
  )
  assert.deepEqual(
    headersDaRequisicaoDoServico({ collectionId: 'col-1', name: 'api', pathPrefix: '/' }, mocks),
    [{ key: 'X-Resqui-Mock', value: 'api', enabled: true }],
  )
})

test('prefixoEhRaiz, mudancaDePrefixo e servicoDeImagem cuidam do stripPrefix ao sair/voltar da raiz', () => {
  assert.equal(prefixoEhRaiz('/'), true)
  assert.equal(prefixoEhRaiz(''), true)
  assert.equal(prefixoEhRaiz(' / '), true)
  assert.equal(prefixoEhRaiz('/test'), false)

  // Sair de / para /test liga stripPrefix automaticamente (mesmo passando por '').
  const deRaiz = mudancaDePrefixo({ pathPrefix: '/', stripPrefix: undefined }, '/test')
  assert.deepEqual(deRaiz, { pathPrefix: '/test', stripPrefix: true })
  const apagado = mudancaDePrefixo({ pathPrefix: '/test', stripPrefix: true }, '')
  assert.deepEqual(apagado, { pathPrefix: '', stripPrefix: undefined })
  const redigitado = mudancaDePrefixo({ pathPrefix: '', stripPrefix: undefined }, '/test')
  assert.deepEqual(redigitado, { pathPrefix: '/test', stripPrefix: true })

  // Voltar de /test para / limpa stripPrefix (não suja em relação a salvo em /).
  assert.deepEqual(mudancaDePrefixo({ pathPrefix: '/test', stripPrefix: true }, '/'), {
    pathPrefix: '/',
    stripPrefix: undefined,
  })

  // Serviço salvo em /v1 mantendo o prefixo: renomear /v1 → '' → /v2 não liga stripPrefix.
  const salvoMantendo = { pathPrefix: '/v1', stripPrefix: false }
  assert.deepEqual(mudancaDePrefixo({ pathPrefix: '', stripPrefix: undefined }, '/v2', salvoMantendo), {
    pathPrefix: '/v2',
    stripPrefix: undefined,
  })

  // Escolha manual nesta aba sempre vence.
  assert.deepEqual(mudancaDePrefixo({ pathPrefix: '/', stripPrefix: undefined }, '/test', null, true), {
    pathPrefix: '/test',
  })
  assert.deepEqual(mudancaDePrefixo({ pathPrefix: '/test', stripPrefix: true }, '/', null, true), {
    pathPrefix: '/',
  })

  // servicoDeImagem acompanha os demais criadores: stripPrefix só fora da raiz.
  const primeiro = servicoDeImagem('c1', { nomes: [], prefixos: [] }, 'imagem')
  assert.equal(primeiro.pathPrefix, '/')
  assert.equal(primeiro.stripPrefix, undefined)
  const segundo = servicoDeImagem('c1', { nomes: ['imagem-1'], prefixos: ['/'] }, 'imagem')
  assert.equal(segundo.pathPrefix, '/imagem-2')
  assert.equal(segundo.stripPrefix, true)
})
