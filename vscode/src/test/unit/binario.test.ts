import { test } from 'node:test';
import * as assert from 'node:assert/strict';
import { CAMINHO_DO_APLICATIVO_MAC, ErroDoBinario, escolherBinario, type AmbienteDaBusca } from '../../puro/binario';

// Disco de mentira: só os caminhos listados existem e são executáveis.
function ambiente(existentes: string[], extra: Partial<AmbienteDaBusca> = {}): AmbienteDaBusca {
  const conjunto = new Set(existentes);
  return {
    configurado: '',
    dirDaExtensao: '/ext',
    path: '/usr/local/bin:/usr/bin',
    plataforma: 'darwin',
    home: '/Users/ana',
    executavel: async (c) => conjunto.has(c),
    ...extra,
  };
}

test('escolherBinario segue a ordem: extensão, PATH, aplicativo', async () => {
  const casos: { nome: string; existentes: string[]; esperado: string; origem: string }[] = [
    { nome: 'empacotado vence o PATH', existentes: ['/ext/bin/resqui', '/usr/bin/resqui'], esperado: '/ext/bin/resqui', origem: 'extensao' },
    { nome: 'primeiro do PATH', existentes: ['/usr/bin/resqui', '/usr/local/bin/resqui'], esperado: '/usr/local/bin/resqui', origem: 'path' },
    { nome: 'aplicativo do macOS por último', existentes: [CAMINHO_DO_APLICATIVO_MAC], esperado: CAMINHO_DO_APLICATIVO_MAC, origem: 'aplicativo' },
  ];
  for (const c of casos) {
    const r = await escolherBinario(ambiente(c.existentes));
    assert.equal(r.caminho, c.esperado, c.nome);
    assert.equal(r.origem, c.origem, c.nome);
  }
});

test('escolherBinario usa só a configuração quando ela está preenchida', async () => {
  const r = await escolherBinario(ambiente(['/opt/meu resqui/resqui', '/ext/bin/resqui'], { configurado: '/opt/meu resqui/resqui' }));
  assert.deepEqual(r, { caminho: '/opt/meu resqui/resqui', origem: 'configuracao' });

  const home = await escolherBinario(ambiente(['/Users/ana/bin/resqui'], { configurado: '~/bin/resqui' }));
  assert.equal(home.caminho, '/Users/ana/bin/resqui');

  // Configuração apontando para o nada não cai para o empacotado: o erro aparece.
  await assert.rejects(
    escolherBinario(ambiente(['/ext/bin/resqui'], { configurado: '/nao/existe/resqui' })),
    (e: unknown) => e instanceof ErroDoBinario && e.motivo === 'inexistente',
  );
  await assert.rejects(
    escolherBinario(ambiente(['/ext/bin/resqui'], { configurado: 'bin/resqui' })),
    (e: unknown) => e instanceof ErroDoBinario && e.motivo === 'relativo',
  );
});

test('escolherBinario ignora entradas relativas do PATH', async () => {
  await assert.rejects(
    escolherBinario(ambiente(['bin/resqui', 'resqui'], { path: '.:bin::', plataforma: 'linux' })),
    (e: unknown) => e instanceof ErroDoBinario && e.motivo === 'nenhum',
  );
});

test('escolherBinario no Windows procura resqui.exe', async () => {
  const win = (existentes: string[], extra: Partial<AmbienteDaBusca> = {}) =>
    ambiente(existentes, { plataforma: 'win32', dirDaExtensao: 'C:\\ext', path: 'C:\\Windows;"C:\\Program Files\\Resqui"', ...extra });
  assert.equal((await escolherBinario(win(['C:\\ext\\bin\\resqui.exe']))).caminho, 'C:\\ext\\bin\\resqui.exe');
  assert.equal((await escolherBinario(win(['C:\\Program Files\\Resqui\\resqui.exe']))).caminho, 'C:\\Program Files\\Resqui\\resqui.exe');
  // Configurado sem extensão: completa com .exe, já que o spawn sem shell não completa.
  assert.equal((await escolherBinario(win(['D:\\r\\resqui.exe'], { configurado: 'D:\\r\\resqui' }))).caminho, 'D:\\r\\resqui.exe');
});
