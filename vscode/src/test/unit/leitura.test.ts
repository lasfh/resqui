// Leitura estável da sincronização de fundo: um arquivo lido no meio da
// escrita não vai ao servidor. Usa timers falsos com Adiador, Fila e
// Serializador reais, ligados como em editor/vinculadas.ts.

import { test, type TestContext } from 'node:test';
import * as assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import * as path from 'node:path';
import { Adiador, Fila, Serializador } from '../../puro/agenda';
import { LeitorEstavel, arquivoComum, decidirLeitura, textoDoArquivo, type LeituraParaDecidir } from '../../puro/leitura';
import { RAIZ } from './apoio';

const ESPERA = 500;

test('decidirLeitura: só manda o arquivo parado e sem mudança agendada', () => {
  const base: LeituraParaDecidir = { pendente: false, agoraMs: 10_000, esperaMs: ESPERA, bytesLidos: 100, disco: { mtimeMs: 9_000, tamanho: 100 } };
  const casos: [string, Partial<LeituraParaDecidir>, string][] = [
    ['parado há mais que a espera', {}, 'enviar'],
    ['mudança mais nova agendada', { pendente: true }, 'desistir'],
    ['agendada vence até o arquivo parado', { pendente: true, disco: { mtimeMs: 0, tamanho: 100 } }, 'desistir'],
    ['modificado agora', { disco: { mtimeMs: 10_000, tamanho: 100 } }, 'reagendar'],
    ['modificado há 499 ms', { disco: { mtimeMs: 9_501, tamanho: 100 } }, 'reagendar'],
    ['modificado há exatamente a espera', { disco: { mtimeMs: 9_500, tamanho: 100 } }, 'enviar'],
    // Relógio de outra máquina (disco de rede): no futuro não adia, senão
    // adiaria até o relógio alcançá-lo; mtime zero dá idade enorme.
    ['mtime no futuro', { disco: { mtimeMs: 10_001, tamanho: 100 } }, 'enviar'],
    ['mtime uma hora no futuro', { disco: { mtimeMs: 10_000 + 3_600_000, tamanho: 100 } }, 'enviar'],
    ['mtime zero', { disco: { mtimeMs: 0, tamanho: 100 } }, 'enviar'],
    ['tamanho mudou entre a leitura e o stat', { disco: { mtimeMs: 9_000, tamanho: 140 } }, 'reagendar'],
    ['tamanho diferente com stat novo desde a última adiada', { disco: { mtimeMs: 9_000, tamanho: 140 }, adiado: { mtimeMs: 8_000, tamanho: 120 } }, 'reagendar'],
    // Nada mudou em meio segundo: a diferença é do sistema de arquivos, e
    // esperar não a resolve.
    ['tamanho diferente e o mesmo stat da rodada adiada', { disco: { mtimeMs: 9_000, tamanho: 140 }, adiado: { mtimeMs: 9_000, tamanho: 140 } }, 'enviar'],
  ];
  for (const [nome, extra, esperado] of casos) assert.equal(decidirLeitura({ ...base, ...extra }), esperado, nome);
});

test('arquivoComum: link para arquivo passa; link para dispositivo, pasta e FIFO não (achado trava:t-2)', () => {
  // Os valores do vscode.FileType, conferidos contra a declaração da API.
  const declaracao = readFileSync(path.join(RAIZ, 'node_modules', '@types', 'vscode', 'index.d.ts'), 'utf8');
  const valor = (nome: string) => Number(declaracao.match(new RegExp(`export enum FileType \\{[\\s\\S]*?\\b${nome} = (\\d+)`))?.[1]);
  const [Unknown, File, Directory, SymbolicLink] = ['Unknown', 'File', 'Directory', 'SymbolicLink'].map(valor);
  assert.deepEqual([Unknown, File, Directory, SymbolicLink], [0, 1, 2, 64]);
  assert.equal(arquivoComum(File), true);
  assert.equal(arquivoComum(File | SymbolicLink), true, 'link para arquivo comum');
  // O stat segue o link: /dev/zero vem como SymbolicLink|Unknown, tamanho 0.
  assert.equal(arquivoComum(SymbolicLink | Unknown), false, 'link para dispositivo');
  assert.equal(arquivoComum(Unknown), false, 'dispositivo ou FIFO');
  assert.equal(arquivoComum(Directory), false);
  assert.equal(arquivoComum(Directory | SymbolicLink), false);
  // A leitura do disco confere o tipo logo depois do stat, antes de ler.
  const fonte = readFileSync(path.join(RAIZ, 'src', 'editor', 'arquivo.ts'), 'utf8');
  const leitura = fonte.slice(fonte.indexOf('export async function lerSalvoComTamanho'));
  assert.ok(leitura.indexOf('arquivoComum(info.type)') > 0 && leitura.indexOf('arquivoComum(info.type)') < leitura.indexOf('readFile('), 'tipo conferido antes do readFile');
});

test('textoDoArquivo conta os bytes do disco, BOM incluído: a leitura com BOM não parece arquivo mudando', () => {
  const comBom = new Uint8Array([0xef, 0xbb, 0xbf, ...new TextEncoder().encode('{"a":"ç"}')]);
  const lido = textoDoArquivo(comBom);
  assert.equal(lido.texto, '{"a":"ç"}');
  assert.equal(lido.bytes, comBom.byteLength);
  assert.equal(decidirLeitura({ pendente: false, agoraMs: 5_000, esperaMs: ESPERA, bytesLidos: lido.bytes, disco: { mtimeMs: 0, tamanho: comBom.byteLength } }), 'enviar');
});

test('LeitorEstavel: tamanho que o sistema de arquivos informa errado não adia para sempre', async () => {
  let pedidos = 0;
  const leitor = new LeitorEstavel(
    { ler: async () => ({ texto: 'abc', bytes: 3 }), estado: async () => ({ mtimeMs: 1_000, tamanho: 4_096 }) },
    { pendente: false, pedir: () => pedidos++ },
    ESPERA,
    () => 60_000,
  );
  assert.equal(await leitor.ler(), undefined, 'a primeira desconfia e reagenda');
  assert.equal(pedidos, 1);
  assert.equal(await leitor.ler(), 'abc', 'o mesmo stat meio segundo depois: vai');
  assert.equal(pedidos, 1);
});

// Disco de mentira, vigia e envio lento ligados como na camada do editor.
// Cada escrita muda o conteúdo e o mtime; avisar=false imita o vigia do macOS
// que agrupa os avisos de uma gravação em fluxo e não entrega os seguintes.
function montar(t: TestContext, msDoEnvio: number) {
  t.mock.timers.enable({ apis: ['setTimeout', 'Date'], now: 0 });
  const disco = { texto: '', mtime: 0 };
  const enviados: string[] = [];
  const fila = new Fila();
  const serializador = new Serializador(() =>
    fila.rodar(async () => {
      const texto = await leitor.ler();
      if (texto === undefined) return;
      enviados.push(texto);
      await new Promise((r) => setTimeout(r, msDoEnvio));
    }),
  );
  const adiador = new Adiador(ESPERA, () => void serializador.pedir());
  const leitor = new LeitorEstavel(
    {
      ler: async () => textoDoArquivo(new TextEncoder().encode(disco.texto)),
      estado: async () => ({ mtimeMs: disco.mtime, tamanho: Buffer.byteLength(disco.texto) }),
    },
    adiador,
    ESPERA,
  );
  const escrever = (texto: string, avisar = true) => {
    disco.texto = texto;
    disco.mtime = Date.now();
    if (avisar) adiador.pedir();
  };
  // Avança o relógio de 1 em 1 ms, deixando as promessas andarem entre um
  // passo e outro (setImmediate não é falsificado).
  const ate = async (ms: number) => {
    while (Date.now() < ms) {
      t.mock.timers.tick(1);
      await new Promise((r) => setImmediate(r));
    }
  };
  return { enviados, escrever, ate, adiador };
}

test('rodada repetida pelo Serializador com mudança agendada não manda o arquivo pela metade (relógio falso)', async (t) => {
  // Envio leva 1,5 s; uma mudança dispara repetição no Serializador enquanto o
  // arquivo é truncado e regravado pela metade.
  const { enviados, escrever, ate } = montar(t, 1_500);
  escrever('v1 completo');
  await ate(1_000); // a rodada do adiador (500 ms) mandou v1, que está em voo
  escrever('v2 completo'); // o adiador dispara em 1500 com o envio em voo: repetição marcada
  await ate(1_902);
  escrever('');
  await ate(1_911);
  escrever('v4 METADE');
  await ate(2_301); // em 2000 o envio termina e a repetição lê o disco
  escrever('v4 completo');
  await ate(6_000);
  assert.deepEqual(enviados, ['v1 completo', 'v4 completo']);
});

test('gravação em fluxo sem os avisos do vigia: espera o arquivo parar (relógio falso)', async (t) => {
  // Só a primeira escrita é avisada; o adiador vence no meio da gravação, e
  // o mtime recente faz a rodada reagendar até o arquivo parar.
  const { enviados, escrever, ate, adiador } = montar(t, 50);
  escrever('parte 1');
  for (let i = 2; i <= 15; i++) {
    await ate(i * 100);
    escrever(`parte ${i}`, false);
  }
  await ate(1_500);
  assert.deepEqual(enviados, [], 'nada vai enquanto o arquivo muda');
  await ate(4_000);
  assert.deepEqual(enviados, ['parte 15']);
  assert.equal(adiador.pendente, false, 'e não fica reagendando depois');
});
