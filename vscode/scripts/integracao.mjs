// Roda o teste de integração dentro de um VS Code de verdade.
//
//   node scripts/integracao.mjs
//
// Variáveis:
//   VSCODE_BIN   executável do VS Code (padrão: o do /Applications no macOS)
//   RESQUI_BIN   binário real do resqui; sem ele, o "resqui de mentira"
//
// Cuidados: perfil, extensões e workspace SEMPRE em diretórios temporários
// (nunca o perfil de quem roda), com nome curto porque o VS Code cria
// soquetes unix dentro do perfil e o caminho deles tem limite de ~100 bytes;
// prazo de 120 s; mata só o processo que iniciou; apaga os temporários; e
// confere que nenhum processo resqui iniciado pelo teste sobreviveu.

import { execFileSync, spawn } from 'node:child_process';
import { chmod, cp, mkdir, mkdtemp, readFile, readdir, rm, writeFile } from 'node:fs/promises';
import { existsSync } from 'node:fs';
import * as os from 'node:os';
import * as path from 'node:path';
import { fileURLToPath, pathToFileURL } from 'node:url';

const RAIZ = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..');
const PRAZO_MS = 120_000;

function vscodePadrao() {
  if (process.platform === 'darwin') {
    const app = '/Applications/Visual Studio Code.app/Contents/MacOS';
    return existsSync(path.join(app, 'Code')) ? path.join(app, 'Code') : path.join(app, 'Electron');
  }
  return process.platform === 'win32' ? 'Code.exe' : 'code';
}

function vivo(pid) {
  try {
    process.kill(pid, 0);
    return true;
  } catch {
    return false;
  }
}

async function arquivosDeLog(dir) {
  if (!existsSync(dir)) return [];
  const entradas = await readdir(dir, { withFileTypes: true, recursive: true });
  return entradas.filter((e) => e.isFile() && e.name.endsWith('.log')).map((e) => path.join(e.parentPath, e.name));
}

const vscodeBin = process.env.VSCODE_BIN || vscodePadrao();
const testes = path.join(RAIZ, 'out', 'test', 'integracao', 'index.js');
if (!existsSync(testes)) {
  console.error('integração: compile antes (npm run compile)');
  process.exit(1);
}

const base = await mkdtemp(path.join(os.tmpdir(), 'rqv-'));
const perfil = path.join(base, 'u');
const extensoes = path.join(base, 'x');
const pasta = path.join(base, 'w');
const registro = path.join(base, 'registro.jsonl');
let codigo = 1;

try {
  await mkdir(path.join(perfil, 'User'), { recursive: true });
  await mkdir(extensoes, { recursive: true });
  // Cópia do workspace de fixtures: o teste edita o documento, e o
  // repositório não pode ser tocado.
  await cp(path.join(RAIZ, 'fixtures', 'workspace'), pasta, { recursive: true });

  let binario = process.env.RESQUI_BIN;
  if (!binario) {
    // Executável que roda o dublê com este mesmo Node, num diretório com
    // espaço no nome (o spawn da extensão é sem shell). O registro dos
    // inícios vai embutido: não depende de o ambiente atravessar o VS Code.
    const dir = path.join(base, 'bin com espaço');
    await mkdir(dir);
    binario = path.join(dir, 'resqui');
    const duble = pathToFileURL(path.join(RAIZ, 'fixtures', 'resqui-falso.mjs')).href;
    await writeFile(
      binario,
      `#!${process.execPath}\nprocess.env.RESQUI_FALSO_REGISTRO = ${JSON.stringify(registro)};\nimport(${JSON.stringify(duble)});\n`,
    );
    await chmod(binario, 0o755);
  }

  await writeFile(
    path.join(perfil, 'User', 'settings.json'),
    JSON.stringify(
      {
        'resqui.binaryPath': binario,
        // Ligado de propósito: o aviso fica pendente na tela durante todo o
        // teste, e a varredura não pode ficar presa esperando a resposta dele.
        'resqui.docs.notify': true,
        'workbench.colorTheme': 'Default Dark Modern',
        'workbench.startupEditor': 'none',
        'window.restoreWindows': 'none',
        'security.workspace.trust.enabled': false,
        'telemetry.telemetryLevel': 'off',
        'extensions.autoUpdate': false,
        'extensions.autoCheckUpdates': false,
        'update.mode': 'none',
        'git.enabled': false,
      },
      null,
      2,
    ),
  );

  // Variáveis de um VS Code que esteja rodando este script (terminal
  // integrado) fariam a instância nova conversar com a antiga.
  const ambiente = Object.fromEntries(
    Object.entries(process.env).filter(([k]) => !k.startsWith('VSCODE_') && !k.startsWith('ELECTRON_')),
  );

  const args = [
    `--extensionDevelopmentPath=${RAIZ}`,
    `--extensionTestsPath=${testes}`,
    `--user-data-dir=${perfil}`,
    `--extensions-dir=${extensoes}`,
    '--disable-workspace-trust',
    '--skip-welcome',
    '--skip-release-notes',
    '--disable-updates',
    '--disable-extensions',
    '--new-window',
    pasta,
  ];
  console.log(`integração: ${vscodeBin} (${process.env.RESQUI_BIN ? 'binário real' : 'resqui de mentira'})`);

  const filho = spawn(vscodeBin, args, { env: ambiente, stdio: ['ignore', 'pipe', 'pipe'] });
  // O VS Code despeja muito log próprio; por padrão só passam os passos do
  // teste e os erros dele. INTEGRACAO_VERBOSO=1 mostra tudo.
  const verboso = process.env.INTEGRACAO_VERBOSO === '1';
  const relevante = /\[integração\]|^\s*(Error|AssertionError|TypeError)\b|^\s+at .*[/\\]out[/\\]|^\s*(actual|expected|operator|generatedMessage)\b|exited with code/;
  for (const fluxo of [filho.stdout, filho.stderr]) {
    let resto = '';
    fluxo.setEncoding('utf8');
    fluxo.on('data', (pedaco) => {
      const linhas = (resto + pedaco).split('\n');
      resto = linhas.pop() ?? '';
      for (const linha of linhas) if (verboso || relevante.test(linha)) console.log(linha);
    });
  }
  let estourou = false;
  const relogio = setTimeout(() => {
    estourou = true;
    console.error(`integração: prazo de ${PRAZO_MS / 1000} s esgotado; encerrando o VS Code (pid ${filho.pid})`);
    filho.kill('SIGKILL');
  }, PRAZO_MS);
  codigo = await new Promise((resolve) => {
    filho.on('error', (err) => {
      console.error(`integração: iniciar o VS Code: ${err.message}`);
      resolve(1);
    });
    filho.on('exit', (c) => resolve(c ?? 1));
  });
  clearTimeout(relogio);
  if (estourou) codigo = 1;

  // Manifesto válido: o VS Code registra no log do perfil cada problema que
  // acha nas contribuições (comando sem título, menu com comando inexistente,
  // configuração malformada). Qualquer aviso ou erro citando a extensão falha.
  const problemas = [];
  let citacoes = 0;
  for (const arquivo of await arquivosDeLog(path.join(perfil, 'logs'))) {
    for (const linha of (await readFile(arquivo, 'utf8')).split('\n')) {
      if (!/lasfh\.resqui/i.test(linha)) continue;
      citacoes++;
      if (/\[(warning|error)\]/i.test(linha)) problemas.push(linha.trim());
    }
  }
  console.log(`integração: linhas de log do VS Code sobre a extensão: ${citacoes}; avisos e erros: ${problemas.length}`);
  for (const p of problemas) console.log(`  ${p}`);
  if (problemas.length > 0) codigo = 1;

  // Nenhum processo resqui iniciado pelo teste pode sobreviver ao VS Code.
  // O binário real não escreve o registro de inícios do dublê; quem foi
  // iniciado por este teste é reconhecido pela linha de comando: o -db aponta
  // para dentro do perfil temporário. Sem `ps` (Windows), a conferência fica
  // de fora.
  if (process.env.RESQUI_BIN && process.platform !== 'win32') {
    const doTeste = () =>
      execFileSync('ps', ['-axo', 'pid=,command='], { encoding: 'utf8' })
        .split('\n')
        .filter((l) => l.includes('-managed') && l.includes(base))
        .map((l) => Number.parseInt(l.trim(), 10));
    const fim = Date.now() + 5000;
    while (doTeste().length > 0 && Date.now() < fim) await new Promise((r) => setTimeout(r, 100));
    const sobreviventes = doTeste();
    for (const pid of sobreviventes) process.kill(pid, 'SIGKILL');
    console.log(`integração: processos do resqui real sobreviventes: ${sobreviventes.length}`);
    if (sobreviventes.length > 0) codigo = 1;
  }
  if (!process.env.RESQUI_BIN) {
    const inicios = existsSync(registro)
      ? (await readFile(registro, 'utf8')).trim().split('\n').filter(Boolean).map((l) => JSON.parse(l))
      : [];
    const fim = Date.now() + 5000;
    while (inicios.some((i) => vivo(i.pid)) && Date.now() < fim) await new Promise((r) => setTimeout(r, 100));
    const sobreviventes = inicios.filter((i) => vivo(i.pid));
    for (const s of sobreviventes) process.kill(s.pid, 'SIGKILL');
    console.log(`integração: ${inicios.length} início(s) do resqui; sobreviventes: ${sobreviventes.length}`);
    if (sobreviventes.length > 0) codigo = 1;
    // Um no auto-start da ativação (reaproveitado por resqui.open), outro no
    // reinício, outro na subida depois da parada da sincronização (a mudança no
    // arquivo com o servidor parado não pode ter subido mais nenhum).
    if (codigo === 0 && inicios.length !== 3) {
      console.error(`integração: esperava 3 inícios do resqui, houve ${inicios.length}`);
      codigo = 1;
    }
  }
} finally {
  await rm(base, { recursive: true, force: true, maxRetries: 3 });
}

console.log(codigo === 0 ? 'integração: ok' : `integração: FALHOU (código ${codigo})`);
process.exit(codigo);
