// Teste de integração que roda dentro do VS Code (--extensionTestsPath):
// percorre detecção, abertura da interface, reinício, parada e coleções
// sincronizadas (com dublê e, opcionalmente, com o binário real).
// Com o dublê também verifica as rotas /__teste (tema, idioma, protocolo de
// mensagens). Sai com 0 se run() resolver e 1 se rejeitar.

import * as assert from 'node:assert/strict';
import { readFile, realpath, symlink } from 'node:fs/promises';
import * as os from 'node:os';
import * as path from 'node:path';
import * as vscode from 'vscode';
import type { ApiDeTeste } from '../../extension';
import { idiomaDoResqui } from '../../puro/idioma';

const PRAZO_MS = 20_000;

async function esperarAte(descricao: string, condicao: () => boolean | Promise<boolean>, prazoMs = PRAZO_MS): Promise<void> {
  const fim = Date.now() + prazoMs;
  while (Date.now() < fim) {
    if (await condicao()) return;
    await new Promise((r) => setTimeout(r, 100));
  }
  throw new Error(`esperar ${descricao}: prazo de ${prazoMs} ms esgotado`);
}

function passo(texto: string): void {
  console.log(`[integração] ${texto}`);
}

function vivo(pid: number): boolean {
  try {
    process.kill(pid, 0);
    return true;
  } catch {
    return false;
  }
}

interface EstadoDoDuble {
  app: {
    cargas: number;
    temas: string[];
    temaInicial: string;
    idiomaInicial: string;
    apresentacoes: number;
    autenticacoes: number;
    autenticouComSessaoDistinta: boolean;
    colecaoInicial: string;
    comandos: { type: string; id: string; changes?: unknown }[];
    avisosMandados: number;
  };
  pedidosDeSincronizacao: { key: string; status: number }[];
}

/** run é chamado pelo VS Code depois de carregar a extensão em desenvolvimento. */
export async function run(): Promise<void> {
  const extensao = vscode.extensions.getExtension<ApiDeTeste | undefined>('lasfh.resqui');
  assert.ok(extensao, 'extensão carregada pelo manifesto');
  const api = await extensao.activate();
  assert.ok(api, 'activate devolve a API de teste no modo de teste');

  const pasta = vscode.workspace.workspaceFolders?.[0]?.uri;
  assert.ok(pasta, 'workspace de fixtures aberto');
  const petstore = vscode.Uri.joinPath(pasta, 'api', 'petstore.openapi.yaml');
  const swagger = vscode.Uri.joinPath(pasta, 'swagger.json');
  const naoApi = vscode.Uri.joinPath(pasta, 'openapi-config.json');

  passo('comandos registrados');
  const comandos = await vscode.commands.getCommands(true);
  for (const c of ['resqui.open', 'resqui.openDocument', 'resqui.refreshDocs', 'resqui.restart', 'resqui.showLog']) {
    assert.ok(comandos.includes(c), c);
  }
  await esperarAte('servidor subiu automaticamente na ativação', () => api.instancia() !== undefined);
  const inicial = api.instancia()!;

  passo('detecção dos documentos do workspace');
  // O aviso de documentos encontrados (resqui.docs.notify ligado no perfil do
  // teste) fica sem resposta; a varredura de novo não pode esperar por ele.
  await Promise.race([
    vscode.commands.executeCommand('resqui.refreshDocs'),
    new Promise((_, rejeitar) => setTimeout(() => rejeitar(new Error('varredura presa no aviso de documentos')), 10_000)),
  ]);
  const detectados = api.detectados();
  assert.ok(detectados.includes(petstore.toString()), 'petstore detectado');
  assert.ok(detectados.includes(swagger.toString()), 'swagger detectado');
  assert.ok(!detectados.includes(naoApi.toString()), 'json que não é documento de API ficou de fora');
  assert.ok(!detectados.some((d) => d.includes('/vendor/')), 'vendor ficou de fora');

  const duble = async (): Promise<EstadoDoDuble | undefined> => {
    // O binário real responde a rota desconhecida com o index.html da
    // interface (200, para o roteamento do lado do navegador): só JSON é o
    // dublê.
    const r = await fetch(`${api.instancia()!.url}/__teste/estado`);
    const json = (r.headers.get('content-type') ?? '').includes('application/json');
    return r.ok && json ? ((await r.json()) as EstadoDoDuble) : undefined;
  };
  const falso = (await duble()) !== undefined;
  passo(falso ? 'servidor: resqui de mentira' : 'servidor: binário real (conferências do dublê puladas)');

  if (!falso && (process.platform === 'darwin' || process.platform === 'linux')) {
    passo('registro da instância para MCP já existe antes de abrir a interface');
    const dirConfig =
      process.platform === 'darwin'
        ? path.join(os.homedir(), 'Library', 'Application Support')
        : process.env.XDG_CONFIG_HOME || path.join(os.homedir(), '.config');
    const arquivoInstancia = path.join(dirConfig, 'resqui', 'instancias', `pid-${inicial.pid}.json`);
    const pastaReal = await realpath(pasta.fsPath);
    await esperarAte('arquivo pid-<pid>.json do workspace', async () => {
      try {
        const reg = JSON.parse(await readFile(arquivoInstancia, 'utf8')) as {
          pid: number;
          kind: string;
          workspaces?: string[];
        };
        if (reg.pid !== inicial.pid || reg.kind !== 'vscode') return false;
        const wsReais = await Promise.all(
          (reg.workspaces ?? []).map((w) => realpath(w).catch(() => path.resolve(w))),
        );
        return wsReais.includes(pastaReal);
      } catch {
        return false;
      }
    });
  }

  passo('abrir interface reaproveita o servidor iniciado automaticamente');
  await vscode.commands.executeCommand('resqui.open');
  const primeira = api.instancia();
  assert.ok(primeira, 'servidor de pé');
  assert.equal(primeira.pid, inicial.pid, 'abrir interface reaproveita o servidor iniciado automaticamente');
  await esperarAte('ready da interface', () => api.prontosDaInterface() >= 1);
  passo('HTML sem token embutido e API exige credencial');
  const htmlRes = await fetch(`${api.instancia()!.url}/`);
  const htmlTexto = await htmlRes.text();
  assert.ok(!htmlTexto.includes('__RESQUI_TOKEN__'), 'HTML não deve expor __RESQUI_TOKEN__');
  assert.ok(!htmlTexto.includes(api.instancia()!.token), 'HTML não deve expor o token mestre');
  const semAuth = await fetch(`${api.instancia()!.url}/api/collections`);
  assert.equal(semAuth.status, 401, 'API sem credencial deve recusar com 401');
  if (falso) {
    assert.equal((await duble())!.app.temaInicial, 'dark', 'tema inicial por ?theme=');
    const estado = (await duble())!;
    assert.equal(estado.app.idiomaInicial, idiomaDoResqui(vscode.env.language), 'idioma da interface por ?lang=');
    // A resposta ao ready, que libera o desvio dos links para a extensão.
    await esperarAte('apresentação da extensão à página', async () => (await duble())!.app.apresentacoes >= 1);
    await esperarAte('sessão efêmera entregue ao iframe', async () => (await duble())!.app.autenticacoes >= 1);
    assert.equal((await duble())!.app.autenticouComSessaoDistinta, true, 'sessão do iframe não pode ser o token mestre');
  } else {
    passo('fluxo de código descartável, cookie HttpOnly e ticket WS no binário real');
    const inst = api.instancia()!;
    const rCode = await fetch(`${inst.url}/api/auth/code`, {
      method: 'POST',
      headers: { 'X-Resqui-Token': inst.token },
    });
    assert.equal(rCode.status, 200);
    const { code } = (await rCode.json()) as { code: string };
    const rCB = await fetch(`${inst.url}/auth/callback?code=${encodeURIComponent(code)}`, { redirect: 'manual' });
    assert.equal(rCB.status, 303);
    const setCookie = rCB.headers.get('set-cookie') ?? '';
    assert.ok(setCookie.includes('HttpOnly') && setCookie.includes('SameSite=Strict'), 'cookie HttpOnly e SameSite=Strict');
    const rReplay = await fetch(`${inst.url}/auth/callback?code=${encodeURIComponent(code)}`, { redirect: 'manual' });
    assert.equal(rReplay.status, 400, 'replay do código descartável deve falhar');
    const rTicket = await fetch(`${inst.url}/api/ws/ticket`, {
      method: 'POST',
      headers: { 'X-Resqui-Token': inst.token },
    });
    assert.equal(rTicket.status, 200);
    const { ticket } = (await rTicket.json()) as { ticket: string };
    assert.ok(ticket.length > 10, 'ticket WS emitido');

    passo('acesso na rede local bloqueado no modo gerenciado');
    const rNetGet = await fetch(`${inst.url}/api/network`, {
      headers: { 'X-Resqui-Token': inst.token },
    });
    assert.equal(rNetGet.status, 200);
    const netStatus = (await rNetGet.json()) as { allowLAN: boolean; available: boolean; managed: boolean; addresses: string[] };
    assert.deepEqual(netStatus, { allowLAN: false, available: false, managed: true, addresses: [] });
    const rNetPut = await fetch(`${inst.url}/api/network`, {
      method: 'PUT',
      headers: { 'X-Resqui-Token': inst.token, 'Content-Type': 'application/json' },
      body: JSON.stringify({ allowLAN: true }),
    });
    assert.equal(rNetPut.status, 403, 'modo gerenciado deve recusar PUT /api/network');
  }

  const escrever = async (uri: vscode.Uri, de: string, para: string) => {
    const texto = new TextDecoder().decode(await vscode.workspace.fs.readFile(uri));
    assert.ok(texto.includes(de), `trecho "${de}" no arquivo`);
    await vscode.workspace.fs.writeFile(uri, new TextEncoder().encode(texto.replace(de, para)));
  };

  if (falso) {
    passo('troca de tema do editor chega à página');
    await vscode.workspace.getConfiguration('workbench').update('colorTheme', 'Default Light Modern', vscode.ConfigurationTarget.Global);
    await esperarAte('tema claro na interface', async () => (await duble())!.app.temas.includes('light'));
  }

  passo('reiniciar recarrega a interface');
  await vscode.commands.executeCommand('resqui.restart');
  const segunda = api.instancia();
  assert.ok(segunda && segunda.pid !== primeira.pid, 'processo novo');
  assert.equal(vivo(primeira.pid), false, 'o processo antigo encerrou');
  await esperarAte('interface recarregada', () => api.prontosDaInterface() >= 2);

  await sincronizacaoDeDocumentos(api, pasta, falso, duble, escrever);

  passo('parar encerra o processo');
  await api.esperarVinculadas();
  await api.parar();
  assert.equal(api.instancia(), undefined);
  assert.equal(vivo(segunda.pid), false, 'processo encerrado');
  passo('tudo certo');
}

interface Colecao {
  id: string;
  name: string;
  source?: { key: string; path: string; syncedAt: string };
}

interface No {
  id: string;
  name: string;
  children?: No[];
}

async function sincronizacaoDeDocumentos(
  api: ApiDeTeste,
  pasta: vscode.Uri,
  falso: boolean,
  duble: () => Promise<EstadoDoDuble | undefined>,
  escrever: (uri: vscode.Uri, de: string, para: string) => Promise<void>,
): Promise<void> {
  // A API do servidor desta execução, como a interface ou o MCP a usariam.
  const daApi = async <T>(metodo: string, caminho: string, corpo?: unknown): Promise<{ status: number; dados: T }> => {
    const i = api.instancia();
    assert.ok(i, 'servidor de pé para a conferência pela API');
    const r = await fetch(i.url + caminho, {
      method: metodo,
      headers: { 'X-Resqui-Token': i.token, 'Content-Type': 'application/json' },
      body: corpo === undefined ? undefined : JSON.stringify(corpo),
    });
    const texto = await r.text();
    return { status: r.status, dados: (texto ? JSON.parse(texto) : undefined) as T };
  };
  const daChave = async (chave: string) => {
    const r = await daApi<Colecao[]>('GET', '/api/collections');
    assert.equal(r.status, 200);
    return r.dados.find((c) => c.source?.key === chave);
  };
  // Nome → id de toda pasta e requisição da coleção.
  const arvore = async (id: string) => {
    const r = await daApi<No[]>('GET', `/api/collections/${id}/tree`);
    assert.equal(r.status, 200);
    const nomes = new Map<string, string>();
    const percorrer = (nos: No[]) => {
      for (const n of nos) {
        nomes.set(n.name, n.id);
        percorrer(n.children ?? []);
      }
    };
    percorrer(r.dados);
    return nomes;
  };
  const acompanhado = (uri: vscode.Uri) => api.vinculadas().some((v) => v.chave === uri.toString());
  const codificar = (texto: string) => new TextEncoder().encode(texto);

  passo('sincronização: abrir um documento Swagger 2.0 sem host sincroniza a coleção');
  const estoque = vscode.Uri.joinPath(pasta, 'estoque.swagger.json');
  assert.ok(api.detectados().includes(estoque.toString()), 'estoque detectado');
  // Interface fechada: a aba que nasce leva a coleção no endereço.
  api.fecharInterface();
  await esperarAte('interface fechada', () => api.estadoDaInterface().url === undefined);
  await vscode.commands.executeCommand('resqui.openDocument', estoque);
  const colecao = await daChave(estoque.toString());
  assert.ok(colecao, 'coleção criada com source');
  assert.equal(colecao.source?.path, 'estoque.swagger.json');
  assert.ok(
    api.vinculadas().some((v) => v.chave === estoque.toString() && v.colecao === colecao.id),
    'a extensão acompanha o arquivo',
  );
  await esperarAte('interface aberta na coleção', () => (api.estadoDaInterface().url ?? '').includes(`collection=${colecao.id}`));
  if (falso) await esperarAte('a página recebeu ?collection=', async () => (await duble())!.app.colecaoInicial === colecao.id);
  // Chamar de novo para o mesmo arquivo não cria outra coleção.
  await vscode.commands.executeCommand('resqui.openDocument', estoque);
  const todas = (await daApi<Colecao[]>('GET', '/api/collections')).dados.filter((c) => c.source?.key === estoque.toString());
  assert.deepEqual(
    todas.map((c) => c.id),
    [colecao.id],
    'não cria outra coleção para o mesmo arquivo',
  );

  passo('irmão .yaml equivalente é agrupado na árvore e reutiliza a coleção já vinculada');
  const estoqueObj = JSON.parse(new TextDecoder().decode(await vscode.workspace.fs.readFile(estoque))) as {
    swagger: string;
    info: { title: string; version: string };
    paths: Record<string, unknown>;
  };
  const estoqueYaml = vscode.Uri.joinPath(pasta, 'estoque.swagger.yaml');
  const yamlTexto = [
    `swagger: "${estoqueObj.swagger}"`,
    'info:',
    `  title: "${estoqueObj.info.title}"`,
    `  version: "${estoqueObj.info.version}"`,
    'paths:',
    ...Object.keys(estoqueObj.paths).map((p) => `  "${p}":\n    get: {}`),
    '',
  ].join('\n');
  await vscode.workspace.fs.writeFile(estoqueYaml, codificar(yamlTexto));
  try {
    await vscode.commands.executeCommand('resqui.refreshDocs');
    const detectadosComPar = api.detectados();
    assert.ok(detectadosComPar.includes(estoque.toString()), 'estoque.swagger.json continua como representante');
    assert.ok(!detectadosComPar.includes(estoqueYaml.toString()), 'irmão equivalente não duplica na árvore');

    await vscode.commands.executeCommand('resqui.openDocument', estoqueYaml);
    const todasAposYaml = (await daApi<Colecao[]>('GET', '/api/collections')).dados.filter(
      (c) => c.source?.key === estoque.toString() || c.source?.key === estoqueYaml.toString(),
    );
    assert.deepEqual(
      todasAposYaml.map((c) => c.id),
      [colecao.id],
      'abrir o irmão .yaml não cria segunda coleção',
    );
  } finally {
    await vscode.workspace.fs.delete(estoqueYaml);
    await vscode.commands.executeCommand('resqui.refreshDocs');
  }

  passo('editar o arquivo no disco muda a coleção, com os mesmos ids');
  const antes = await arvore(colecao.id);
  const idLista = antes.get('Lista os produtos');
  assert.ok(idLista, 'requisição com o nome do summary');
  await escrever(estoque, '"summary": "Lista os produtos"', '"summary": "Lista todos os produtos"');
  await esperarAte('coleção acompanhou o arquivo', async () => (await arvore(colecao.id)).get('Lista todos os produtos') === idLista);
  const depois = await arvore(colecao.id);
  assert.deepEqual([...depois.values()].sort(), [...antes.values()].sort(), 'mesmos ids de pastas e requisições');
  if (falso) {
    await esperarAte('collection-changed chegou à interface', async () =>
      (await duble())!.app.comandos.some((c) => c.type === 'collection-changed' && c.id === colecao.id),
    );
    // Sincronização de fundo: vai com as contagens, para a interface dizer
    // que a coleção acompanhou o arquivo.
    const mudou = (await duble())!.app.comandos.filter((c) => c.type === 'collection-changed' && c.id === colecao.id);
    assert.deepEqual(mudou.at(-1)?.changes, { added: 0, updated: 1, removed: 0 }, 'changes do collection-changed de fundo');
  }

  passo('alterar uma requisição da coleção sincronizada: 403');
  const recusa = await daApi<{ error?: string }>('PUT', `/api/requests/${idLista}`, { name: 'Outro nome' });
  assert.equal(recusa.status, 403);
  assert.ok(typeof recusa.dados?.error === 'string' && recusa.dados.error !== '', 'mensagem do servidor');
  assert.equal((await arvore(colecao.id)).get('Lista todos os produtos'), idLista, 'nada mudou');

  passo('documento inválido no disco: a faixa da interface avisa e a coleção fica na última versão válida');
  const valido = new TextDecoder().decode(await vscode.workspace.fs.readFile(estoque));
  await vscode.workspace.fs.writeFile(estoque, codificar('{"swagger": "2.0", "paths": '));
  await esperarAte('aviso na faixa da interface', () => api.estadoDaInterface().aviso.includes('estoque.swagger.json'));
  assert.equal((await arvore(colecao.id)).get('Lista todos os produtos'), idLista);
  await vscode.workspace.fs.writeFile(estoque, codificar(valido));
  await esperarAte('faixa limpa quando o arquivo volta a valer', () => api.estadoDaInterface().aviso === '');

  if (falso) {
    passo('passos de fluxo que ficaram órfãos vão para a faixa da interface');
    const idRemove = (await arvore(colecao.id)).get('Remove um produto');
    assert.ok(idRemove);
    const i = api.instancia()!;
    const fluxo = await fetch(`${i.url}/__teste/fluxo`, {
      method: 'POST',
      body: JSON.stringify({ collectionId: colecao.id, requestId: idRemove, name: 'Limpeza do estoque' }),
    });
    assert.equal(fluxo.status, 201);
    const semDelete = JSON.parse(valido) as { paths: Record<string, Record<string, unknown>> };
    delete semDelete.paths['/produtos/{id}'].delete;
    await vscode.workspace.fs.writeFile(estoque, codificar(JSON.stringify(semDelete, null, 2)));
    await esperarAte('aviso dos passos órfãos', () => api.estadoDaInterface().aviso.includes('Limpeza do estoque'));
    await vscode.workspace.fs.writeFile(estoque, codificar(valido));
    await esperarAte('faixa limpa depois da sincronização seguinte', () => api.estadoDaInterface().aviso === '');
  }

  passo('renomear o arquivo leva a mesma coleção junto');
  const renomeado = vscode.Uri.joinPath(pasta, 'estoque-renomeado.swagger.json');
  const renomear = new vscode.WorkspaceEdit();
  renomear.renameFile(estoque, renomeado);
  assert.ok(await vscode.workspace.applyEdit(renomear));
  await esperarAte('coleção com a chave nova', async () => (await daChave(renomeado.toString()))?.id === colecao.id);
  assert.equal((await daChave(renomeado.toString()))?.source?.path, 'estoque-renomeado.swagger.json');
  assert.equal(await daChave(estoque.toString()), undefined, 'nada preso à chave antiga');
  assert.ok(acompanhado(renomeado) && !acompanhado(estoque));

  passo('servidor parado: mudar o arquivo não sobe o processo, e a subida seguinte ressincroniza');
  const idBusca = (await arvore(colecao.id)).get('Busca um produto');
  assert.ok(idBusca);
  await api.esperarVinculadas();
  await api.parar();
  await escrever(renomeado, '"summary": "Busca um produto"', '"summary": "Busca um produto pelo id"');
  await new Promise((r) => setTimeout(r, 1500));
  await api.esperarVinculadas();
  assert.equal(api.instancia(), undefined, 'o vigia do arquivo não sobe o servidor');
  await vscode.commands.executeCommand('resqui.restart');
  assert.ok(api.instancia(), 'servidor de pé de novo');
  await esperarAte('ressincronizou na subida', async () => (await arvore(colecao.id)).get('Busca um produto pelo id') === idBusca);

  passo('desvincular pela API: a extensão para de acompanhar e não recria');
  const validoRenomeado = new TextDecoder().decode(await vscode.workspace.fs.readFile(renomeado));
  if (falso) {
    // Uma faixa de aviso no ar, para ver que ela sai na hora em que a
    // interface avisa do desvínculo, sem nenhuma mudança no arquivo.
    await vscode.workspace.fs.writeFile(renomeado, codificar('{"swagger": "2.0", "paths": '));
    await esperarAte('aviso na faixa antes de desvincular', () => api.estadoDaInterface().aviso.includes('estoque-renomeado.swagger.json'));
    await api.esperarVinculadas();
  }
  const desvinculada = await daApi<Colecao>('DELETE', `/api/collections/${colecao.id}/source`);
  assert.equal(desvinculada.status, 200);
  assert.equal(desvinculada.dados.source, undefined);
  if (falso) {
    passo('a interface avisa do desvínculo (collections-changed): a extensão solta o arquivo e limpa a faixa');
    const mandadosAntes = (await duble())!.app.avisosMandados;
    assert.equal((await fetch(`${api.instancia()!.url}/__teste/avisar`, { method: 'POST' })).status, 204);
    await esperarAte('a interface mandou o collections-changed', async () => (await duble())!.app.avisosMandados > mandadosAntes);
    await esperarAte('a extensão soltou o arquivo sem mudança nele', () => !acompanhado(renomeado));
    await esperarAte('faixa limpa', () => api.estadoDaInterface().aviso === '');
    await vscode.workspace.fs.writeFile(renomeado, codificar(validoRenomeado));
  }
  await escrever(renomeado, '"summary": "Remove um produto"', '"summary": "Remove um produto do estoque"');
  await esperarAte('a extensão soltou o arquivo desvinculado', () => !acompanhado(renomeado));
  await api.esperarVinculadas();
  assert.equal(await daChave(renomeado.toString()), undefined, 'nenhuma coleção nova');
  assert.equal((await arvore(colecao.id)).has('Remove um produto do estoque'), false, 'a coleção comum não acompanha mais o arquivo');

  passo('o comando cria de novo; apagar a coleção pela API e a extensão não a recria');
  await vscode.commands.executeCommand('resqui.openDocument', renomeado);
  const nova = await daChave(renomeado.toString());
  assert.ok(nova && nova.id !== colecao.id, 'o comando, que a pessoa pede, cria outra coleção');
  assert.ok(acompanhado(renomeado));
  if (falso) {
    // A aba da interface já estava aberta: o pedido vai por mensagem.
    await esperarAte('open-collection e collection-changed chegaram à interface', async () => {
      const comandos = (await duble())!.app.comandos.filter((c) => c.id === nova.id);
      return comandos.some((c) => c.type === 'open-collection') && comandos.some((c) => c.type === 'collection-changed');
    });
    // O comando, que a pessoa pediu, não leva contagens: o aviso de que a
    // coleção acompanhou o arquivo é das sincronizações de fundo.
    const doComando = (await duble())!.app.comandos.filter((c) => c.type === 'collection-changed' && c.id === nova.id);
    assert.ok(doComando.every((c) => c.changes === undefined), 'collection-changed do comando sem changes');
  }
  assert.equal((await daApi('DELETE', `/api/collections/${nova.id}`)).status, 204);
  await escrever(renomeado, '"summary": "Remove um produto do estoque"', '"summary": "Remove um produto de vez"');
  await esperarAte('a extensão soltou o arquivo da coleção apagada', () => !acompanhado(renomeado));
  await api.esperarVinculadas();
  assert.equal(await daChave(renomeado.toString()), undefined, 'a coleção apagada não voltou');

  passo('arquivo que não é documento de API: o comando recusa (notificação) e não vincula nada');
  const naoApi = vscode.Uri.joinPath(pasta, 'openapi-config.json');
  await vscode.commands.executeCommand('resqui.openDocument', naoApi);
  assert.ok(!acompanhado(naoApi), 'nada acompanhado');
  assert.equal(await daChave(naoApi.toString()), undefined, 'nenhuma coleção criada');

  passo('link simbólico para /dev/null no lugar do documento: recusado antes de ler, nada é mandado');
  // Um link para dispositivo tem tamanho 0 no stat (que segue o link), e o
  // teto de 32 MiB não o pegaria: com /dev/zero a leitura não acabaria. O
  // /dev/null mostra a mesma recusa sem esse risco.
  const link = vscode.Uri.joinPath(pasta, 'link.swagger.json');
  await symlink('/dev/null', link.fsPath);
  await vscode.commands.executeCommand('resqui.openDocument', link);
  assert.ok(!acompanhado(link), 'nada acompanhado');
  assert.equal(await daChave(link.toString()), undefined, 'nenhuma coleção criada');
  if (falso) {
    const pedidos = (await duble())!.pedidosDeSincronizacao.filter((p) => p.key === link.toString());
    assert.deepEqual(pedidos, [], 'o conteúdo do link nem foi mandado ao servidor');
  }

  passo('documento fora das pastas do workspace: o comando recusa e não vincula nada');
  // Ao lado da pasta do workspace, no diretório temporário do teste (o
  // script apaga tudo no fim). A subida seguinte do servidor não voltaria a
  // acompanhá-lo, então ele nunca vira coleção sincronizada.
  const fora = vscode.Uri.joinPath(pasta, '..', 'fora-do-workspace.swagger.json');
  await vscode.workspace.fs.writeFile(fora, await vscode.workspace.fs.readFile(renomeado));
  await vscode.commands.executeCommand('resqui.openDocument', fora);
  assert.ok(!acompanhado(fora), 'nada acompanhado');
  assert.equal(await daChave(fora.toString()), undefined, 'nenhuma coleção criada');

  passo('CodeLens expõe "Test in Resqui" nas operações de um OpenAPI aberto');
  const docLens = await vscode.workspace.openTextDocument(renomeado);
  await vscode.window.showTextDocument(docLens);
  const lenses = (await vscode.commands.executeCommand<vscode.CodeLens[]>(
    'vscode.executeCodeLensProvider',
    renomeado,
  )) ?? [];
  assert.ok(
    lenses.some((l) => l.command?.command === 'resqui.testOperation'),
    `esperava ao menos um CodeLens resqui.testOperation, obtido ${lenses.length}`,
  );
}
