import { useCallback, useEffect, useRef, useState } from 'react'
import { Download, Loader2, RefreshCw, Upload } from 'lucide-react'
import { toast } from 'sonner'
import { KeyValueEditor } from '@/components/key-value-editor'
import { Section } from '@/components/settings/section'
import { Button } from '@/components/ui/button'
import { reportError } from '@/hooks/workspace/feedback'
import { textos, useTextos, type Textos } from '@/i18n'
import { ApiError } from '@/lib/api'
import { agruparAvisos, apiGlobais, type GlobaisImportadas } from '@/lib/api-globals'
import { comoFrase } from '@/lib/format'
import type { KeyValue, MesclaRelato } from '@/lib/types'

/** Quanto esperar depois da última tecla antes de gravar a lista. */
const ATRASO_DA_GRAVACAO = 400

interface GlobalsSettingsProps {
  /**
   * Recebe a lista como o servidor a gravou, depois de cada gravação e de
   * cada importação — é por aqui que o workspace fica sabendo das globais
   * novas (`applyGlobals`) e o realce e o balão passam a enxergá-las.
   */
  onChange?: (variables: KeyValue[]) => void
}

/**
 * Aba "Globais": as variáveis que valem para todas as coleções, com
 * importação e exportação no formato do Postman.
 *
 * É a única aba que não depende da coleção ativa: as globais são do Resqui
 * inteiro. Busca e grava pelo próprio cliente (lib/api-globals.ts), e conta ao
 * workspace o que mudou por `onChange`, sem ler o contexto dele.
 */
export function GlobalsSettings({ onChange }: GlobalsSettingsProps) {
  const t = useTextos()
  const [variaveis, setVariaveis] = useState<KeyValue[] | null>(null)
  // A causa que o servidor deu quando a leitura falha; texto vazio quando não
  // há uma, e null sem falha. O que não deu certo é a tela que diz, no idioma
  // em vigor (guardado aqui, ficaria no de quando a falha aconteceu).
  const [erro, setErro] = useState<string | null>(null)
  const [ocupado, setOcupado] = useState<'importando' | 'exportando' | null>(null)
  const arquivo = useRef<HTMLInputElement>(null)

  // O callback mais recente, sem fazer as gravações dependerem dele: quem
  // monta a aba costuma passar uma função nova a cada desenho.
  const aoMudar = useRef(onChange)
  useEffect(() => {
    aoMudar.current = onChange
  }, [onChange])

  // A gravação espera a pessoa parar de digitar: uma por tecla mandaria a
  // lista inteira dezenas de vezes enquanto se escreve um valor.
  const pendente = useRef<{ timer: ReturnType<typeof setTimeout>; lista: KeyValue[] } | null>(null)

  const gravar = useCallback(async (lista: KeyValue[]) => {
    try {
      const salvas = await apiGlobais.save(lista)
      aoMudar.current?.(salvas.variables ?? [])
    } catch (err) {
      // textos(), e não o `t` do desenho: esta função é criada uma vez só.
      reportError(err, textos().configuracoes.globais.erroAoSalvar)
    }
  }, [])

  /** Grava já o que estiver esperando — antes de importar e ao fechar a aba. */
  const descarregar = useCallback(async () => {
    const p = pendente.current
    if (!p) return
    clearTimeout(p.timer)
    pendente.current = null
    await gravar(p.lista)
  }, [gravar])

  // Trocar o número pede uma nova leitura: é o "Tentar de novo".
  const [tentativa, setTentativa] = useState(0)

  useEffect(() => {
    // A resposta que chegar depois de fechar a aba — ou de pedir outra
    // leitura — não tem mais onde cair.
    let viva = true
    apiGlobais.get().then(
      (globais) => {
        if (!viva) return
        setVariaveis(globais.variables ?? [])
        setErro(null)
        aoMudar.current?.(globais.variables ?? [])
      },
      (err: unknown) => {
        if (viva) {
          setErro(err instanceof ApiError ? err.message : '')
        }
      },
    )
    return () => {
      viva = false
    }
  }, [tentativa])

  // Fechar o diálogo com uma gravação na fila não pode perder a última tecla.
  useEffect(() => () => void descarregar(), [descarregar])

  const editar = (lista: KeyValue[]) => {
    setVariaveis(lista)
    if (pendente.current) clearTimeout(pendente.current.timer)
    pendente.current = {
      lista,
      timer: setTimeout(() => void descarregar(), ATRASO_DA_GRAVACAO),
    }
  }

  const importar = async (file: File) => {
    setOcupado('importando')
    try {
      await descarregar()
      const resultado = await apiGlobais.importar(await file.text())
      setVariaveis(resultado.globals.variables ?? [])
      aoMudar.current?.(resultado.globals.variables ?? [])
      avisarImportacao(resultado, t)
    } catch (err) {
      // A mensagem do servidor diz o que havia de errado com o arquivo — um
      // ambiente no lugar das globais, por exemplo.
      reportError(err, t.configuracoes.globais.erroAoImportar)
    } finally {
      setOcupado(null)
    }
  }

  const exportar = async () => {
    setOcupado('exportando')
    try {
      await descarregar()
      const { nome, conteudo } = await apiGlobais.exportar()
      const url = URL.createObjectURL(new Blob([conteudo], { type: 'application/json' }))
      const a = document.createElement('a')
      a.href = url
      a.download = nome
      a.click()
      URL.revokeObjectURL(url)
    } catch (err) {
      reportError(err, t.configuracoes.globais.erroAoExportar)
    } finally {
      setOcupado(null)
    }
  }

  if (erro !== null) {
    return (
      <div className="flex flex-col items-center gap-3 py-8 text-center">
        <div className="text-sm" role="alert">
          <p>{t.configuracoes.globais.erroAoCarregar}</p>
          {erro && <p className="text-muted-foreground">{comoFrase(erro)}</p>}
        </div>
        <Button
          variant="outline"
          size="sm"
          onClick={() => {
            setErro(null)
            setTentativa((n) => n + 1)
          }}
        >
          <RefreshCw /> {t.comum.acoes.tentarDeNovo}
        </Button>
      </div>
    )
  }

  if (variaveis === null) {
    return (
      <p className="text-muted-foreground flex items-center justify-center gap-2 py-8 text-sm">
        <Loader2 className="size-4 animate-spin" /> {t.configuracoes.globais.carregando}
      </p>
    )
  }

  const temSecreta = variaveis.some((v) => v.secret)

  return (
    <div className="flex flex-col gap-6">
      <Section title={t.configuracoes.globais.titulo} hint={t.configuracoes.globais.dica}>
        <KeyValueEditor
          items={variaveis}
          onChange={editar}
          keyPlaceholder={t.comum.campos.nome}
          emptyHint={t.configuracoes.globais.vazio}
          secretColumn
          // O balão de sugestão grava variáveis novas na coleção ou no
          // ambiente: aqui ele criaria a variável no lugar errado.
          suggestVars={false}
        />
      </Section>

      <Section title="Postman" hint={temSecreta ? t.configuracoes.globais.postmanDicaComSecretas : undefined}>
        <div className="flex flex-wrap gap-2">
          <Button
            variant="outline"
            size="sm"
            onClick={() => arquivo.current?.click()}
            disabled={ocupado !== null}
          >
            {ocupado === 'importando' ? <Loader2 className="animate-spin" /> : <Upload />}
            {t.configuracoes.globais.importarDoPostman}
          </Button>
          <Button
            variant="outline"
            size="sm"
            onClick={() => void exportar()}
            disabled={ocupado !== null}
          >
            {ocupado === 'exportando' ? <Loader2 className="animate-spin" /> : <Download />}
            {t.configuracoes.globais.exportarParaOPostman}
          </Button>
        </div>
        <input
          ref={arquivo}
          type="file"
          accept="application/json,.json"
          className="hidden"
          aria-hidden
          tabIndex={-1}
          onChange={(e) => {
            const escolhido = e.target.files?.[0]
            if (escolhido) void importar(escolhido)
            e.target.value = ''
          }}
        />
      </Section>
    </div>
  )
}

/**
 * Conta o que a importação fez, e mostra os avisos agrupados pelo código. Os
 * avisos já vêm traduzidos pelo servidor; daqui é só a moldura.
 */
function avisarImportacao({ globals, avisos, relato }: GlobaisImportadas, t: Textos) {
  const total = globals.variables?.length ?? 0
  toast.success(t.configuracoes.globais.importadas, {
    description: resumirRelato(relato, t) ?? t.configuracoes.globais.totalAgora(total),
  })
  const grupos = agruparAvisos(avisos)
  if (grupos.length === 0) return
  toast.warning(t.configuracoes.globais.importacaoComAvisos, {
    description: grupos
      .map((g) =>
        g.mensagens.length > 1
          ? t.configuracoes.globais.avisoEMais(g.mensagens[0], g.mensagens.length - 1)
          : g.mensagens[0],
      )
      .join(' '),
    duration: 12000,
  })
}

/** "2 novas, 1 alterada" a partir do relato da mescla; null quando ele não veio. */
function resumirRelato(relato: MesclaRelato, t: Textos): string | null {
  const r = t.configuracoes.globais.relato
  const partes: string[] = []
  const contar = (lista: string[] | undefined, frase: (n: number) => string) => {
    const n = lista?.length ?? 0
    if (n > 0) partes.push(frase(n))
  }
  contar(relato.created, r.novas)
  contar(relato.filled, r.preenchidas)
  contar(relato.overwritten, r.alteradas)
  contar(relato.unchanged, r.iguais)
  contar(relato.removed, r.removidas)
  return partes.length ? `${partes.join(', ')}.` : null
}
