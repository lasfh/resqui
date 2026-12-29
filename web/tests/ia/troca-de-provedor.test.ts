// Troca de provedor da aba IA: envio serializado das escolhas e mensagem de
// "Testar conexão" em provedores locais sem modelo informado.
import assert from 'node:assert/strict'
import { test } from 'node:test'
import { textosDe } from '../../src/i18n/index.ts'
import { filaDeEscolha, textoDaConexaoOk } from '../../src/lib/ia-config.ts'

/** Uma promessa que o teste resolve ou rejeita quando quiser. */
function adiada() {
  let resolver!: () => void
  let rejeitar!: (e: unknown) => void
  const promessa = new Promise<void>((ok, erro) => {
    resolver = ok
    rejeitar = erro
  })
  return { promessa, resolver, rejeitar }
}

const pausa = () => new Promise((r) => setTimeout(r, 0))

test('uma escolha de cada vez: as do meio caem e a última vai depois da que está em andamento', async () => {
  const mandadas: string[] = []
  const pendentes = new Map<string, ReturnType<typeof adiada>>()
  const aplicadas: string[] = []
  const fila = filaDeEscolha<string>(async (p, aindaVale) => {
    mandadas.push(p)
    const d = adiada()
    pendentes.set(p, d)
    await d.promessa
    if (aindaVale()) aplicadas.push(p)
  })
  const fim = fila.pedir('openai')
  assert.equal(fila.ocupada(), true)
  void fila.pedir('lmstudio')
  void fila.pedir('ollama')
  await pausa()
  assert.deepEqual(mandadas, ['openai'], 'nada vai em paralelo: dois PUT podem ser atendidos fora de ordem')
  pendentes.get('openai')!.resolver()
  await pausa()
  assert.deepEqual(mandadas, ['openai', 'ollama'], 'a do meio cai; a última vai')
  pendentes.get('ollama')!.resolver()
  await fim
  assert.deepEqual(aplicadas, ['ollama'], 'só a que ainda vale mexe na tela')
  assert.equal(fila.ocupada(), false)
})

test('voltar ao primeiro no meio da troca também vai: o servidor fica com o último clique', async () => {
  const mandadas: string[] = []
  let primeira = adiada()
  const fila = filaDeEscolha<string>(async (p) => {
    mandadas.push(p)
    if (mandadas.length === 1) await primeira.promessa
  })
  const fim = fila.pedir('openai')
  void fila.pedir('anthropic')
  primeira.resolver()
  await fim
  assert.deepEqual(mandadas, ['openai', 'anthropic'])
})

test('um erro numa escolha não para a fila', async () => {
  const mandadas: string[] = []
  const primeira = adiada()
  const fila = filaDeEscolha<string>(async (p) => {
    mandadas.push(p)
    if (p === 'openai') {
      await primeira.promessa
    }
  })
  const fim = fila.pedir('openai')
  void fila.pedir('ollama')
  primeira.rejeitar(new Error('servidor fora'))
  await fim
  assert.deepEqual(mandadas, ['openai', 'ollama'])
  assert.equal(fila.ocupada(), false)
  // Livre de novo: a próxima vai na hora.
  await fila.pedir('lmstudio')
  assert.deepEqual(mandadas, ['openai', 'ollama', 'lmstudio'])
})

test('"Testar conexão" num local sem modelo escolhido não diz que conferiu o modelo', () => {
  for (const idioma of ['pt-BR', 'en', 'es'] as const) {
    const t = textosDe(idioma)
    const l = t.ia.aba
    assert.equal(textoDaConexaoOk(t, 'anthropic', 'claude-opus-5-5'), l.conexaoOk)
    assert.equal(textoDaConexaoOk(t, 'ollama', 'qwen3:0.6b'), l.conexaoOk)
    const sem = textoDaConexaoOk(t, 'lmstudio', '')
    assert.equal(sem, l.conexaoOkLocalSemModelo)
    assert.notEqual(sem, l.conexaoOk, idioma)
  }
})
