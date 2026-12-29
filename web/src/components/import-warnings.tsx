import { useState } from 'react'
import { AlertTriangle, ChevronRight } from 'lucide-react'
import { CopyButton } from '@/components/copy-button'
import { useTextos } from '@/i18n'
import {
  agruparAvisos,
  avisosComoTexto,
  type AvisosDoArquivo,
  type GrupoDeAvisos,
} from '@/lib/api-portable'
import { cn } from '@/lib/utils'

interface ImportWarningsProps {
  /** Os avisos de cada arquivo; arquivo sem aviso não aparece. */
  porArquivo: AvisosDoArquivo[]
  className?: string
}

/** Grupo com até tantos avisos já nasce aberto; maior, nasce recolhido. */
const ABERTO_ATE = 3

/**
 * Os avisos de uma importação ou exportação: o que o arquivo tinha e o resqui
 * não representa, ou o que mudou de forma no caminho.
 *
 * Ficam dentro do diálogo, e não num toast: são a lista do que conferir depois
 * — um script que não veio, uma autenticação que ficou de fora —, e um toast
 * some antes de alguém terminar de ler. Agrupados por arquivo e por assunto,
 * porque uma coleção grande repete o mesmo aviso em dezenas de itens; o botão
 * copia tudo como texto, com o código de cada aviso, para colar num chamado.
 */
export function ImportWarnings({ porArquivo, className }: ImportWarningsProps) {
  // Os rótulos dos grupos e o texto copiado saem no idioma de cada desenho.
  const t = useTextos()
  const comAviso = porArquivo.filter((a) => a.avisos.length > 0)
  if (comAviso.length === 0) return null
  const total = comAviso.reduce((n, a) => n + a.avisos.length, 0)
  const variosArquivos = comAviso.length > 1

  return (
    <section
      aria-label={t.comum.termos.avisos}
      className={cn('border-status-warn/40 bg-status-warn/5 rounded-lg border', className)}
    >
      <div className="flex items-center gap-2 border-b px-3 py-2">
        <AlertTriangle className="text-status-warn size-4 shrink-0" aria-hidden />
        <p className="flex-1 text-xs font-medium">{t.transferencia.avisos.cabecalho(total)}</p>
        <CopyButton text={avisosComoTexto(comAviso)} label={t.transferencia.avisos.copiar} />
      </div>

      <div className="divide-y">
        {comAviso.map(({ arquivo, avisos }, i) => {
          const grupos = juntarPorAssunto(agruparAvisos(avisos))
          return (
            // Dois arquivos podem ter o mesmo nome: a posição desempata.
            <div key={`${i}-${arquivo}`} className="px-3 py-2">
              {variosArquivos && (
                <p className="mb-1 truncate font-mono text-[11px] font-medium" title={arquivo}>
                  {arquivo}
                </p>
              )}
              {grupos.length === 1 ? (
                // Um assunto só: o cabeçalho recolhível não separaria nada.
                <Avisos avisos={grupos[0].avisos} />
              ) : (
                <ul className="grid gap-1">
                  {grupos.map((grupo) => (
                    <Grupo key={grupo.rotulo} grupo={grupo} />
                  ))}
                </ul>
              )}
            </div>
          )
        })}
      </div>
    </section>
  )
}

type Assunto = Pick<GrupoDeAvisos, 'rotulo' | 'avisos'>

/**
 * Junta os grupos que têm o mesmo rótulo: o código distingue `export.mocks` de
 * `export.flows`, mas na tela os dois dizem "Exportação".
 */
function juntarPorAssunto(grupos: readonly GrupoDeAvisos[]): Assunto[] {
  const assuntos = new Map<string, Assunto>()
  for (const { rotulo, avisos } of grupos) {
    const assunto = assuntos.get(rotulo)
    if (assunto) assunto.avisos = [...assunto.avisos, ...avisos]
    else assuntos.set(rotulo, { rotulo, avisos })
  }
  return [...assuntos.values()]
}

function Avisos({ avisos, className }: { avisos: Assunto['avisos']; className?: string }) {
  return (
    <ul className={cn('text-muted-foreground grid gap-1 text-xs', className)}>
      {avisos.map((aviso, i) => (
        <li key={i} className="break-words">
          {/* A frase do servidor costuma já citar o item: aí o caminho seria repetição. */}
          {aviso.path && !aviso.message.includes(aviso.path) && (
            <span className="text-foreground font-mono text-[11px]">{aviso.path}: </span>
          )}
          {aviso.message}
        </li>
      ))}
    </ul>
  )
}

function Grupo({ grupo }: { grupo: Assunto }) {
  const [aberto, setAberto] = useState(grupo.avisos.length <= ABERTO_ATE)
  return (
    <li>
      <button
        type="button"
        onClick={() => setAberto((a) => !a)}
        aria-expanded={aberto}
        className="hover:bg-muted/60 focus-visible:ring-ring/40 flex w-full items-center gap-1.5 rounded px-1 py-0.5 text-left text-xs outline-none focus-visible:ring-2"
      >
        <ChevronRight
          className={cn('size-3 shrink-0 transition-transform', aberto && 'rotate-90')}
          aria-hidden
        />
        <span className="font-medium">{grupo.rotulo}</span>
        <span className="bg-muted-foreground/15 ml-auto rounded px-1 font-mono text-[10px] tabular-nums">
          {grupo.avisos.length}
        </span>
      </button>
      {aberto && <Avisos avisos={grupo.avisos} className="mt-0.5 mb-1 pl-5" />}
    </li>
  )
}
