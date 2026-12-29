import { useState } from 'react'
import { FilePlus2, Pencil, SquareTerminal, Trash2 } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { useWorkspace } from '@/hooks/use-workspace'
import { formatarBytes, useTextos } from '@/i18n'
import {
  arquivoInicial,
  arquivosEmOrdem,
  bytesDosArquivos,
  problemaDoCaminho,
  type ProblemaDoCaminho,
} from '@/lib/servicos'
import { MAX_SERVICE_BYTES, MAX_SERVICE_FILES, type ServiceFile } from '@/lib/servicos-types'
import type { ServiceTab } from '@/lib/tabs'
import { cn } from '@/lib/utils'

/** O que está sendo escrito na lista: o caminho de um arquivo novo, ou o novo caminho de um que existe. */
type Edicao = { tipo: 'novo'; valor: string } | { tipo: 'renomear'; de: string; valor: string }

/**
 * Lista plana dos arquivos do serviço: caminhos com `/` em ordem, sem árvore.
 * Criar, renomear, apagar e marcar executável alteram o rascunho da aba até
 * salvar. Os caminhos são validados pela regra do servidor (`problemaDoCaminho`).
 */
export function ServiceFiles({ tab }: { tab: ServiceTab }) {
  const ws = useWorkspace()
  const t = useTextos()
  const a = t.servicos.arquivos
  const files = tab.draft.files ?? []
  const emOrdem = arquivosEmOrdem(files)
  const [edicao, setEdicao] = useState<Edicao | null>(null)
  const total = bytesDosArquivos(files)

  const mudarArquivos = (muda: (atuais: ServiceFile[]) => Partial<typeof tab.draft>) =>
    ws.updateServiceDraft(tab.id, (draft) => muda(draft.files ?? []))

  const problema: ProblemaDoCaminho | null = edicao
    ? problemaDoCaminho(
        edicao.valor.trim(),
        files.map((f) => f.path).filter((p) => edicao.tipo === 'novo' || p !== edicao.de),
      )
    : null

  const confirmar = () => {
    if (!edicao || problema) return
    const caminho = edicao.valor.trim()
    if (edicao.tipo === 'novo') {
      mudarArquivos((atuais) => ({ files: [...atuais, { path: caminho, content: '' }] }))
      ws.setServiceTab(tab.id, { arquivo: caminho })
    } else if (caminho !== edicao.de) {
      const de = edicao.de
      mudarArquivos((atuais) => ({
        files: atuais.map((f) => (f.path === de ? { ...f, path: caminho } : f)),
      }))
      // O Dockerfile renomeado continua sendo o Dockerfile do serviço.
      if (tab.draft.mode === 'dockerfile' && (tab.draft.dockerfile || 'Dockerfile') === de) {
        ws.updateServiceDraft(tab.id, { dockerfile: caminho })
      }
      if (tab.arquivo === de) ws.setServiceTab(tab.id, { arquivo: caminho })
    }
    setEdicao(null)
  }

  const apagar = (caminho: string) => {
    const restantes = files.filter((f) => f.path !== caminho)
    mudarArquivos((atuais) => ({ files: atuais.filter((f) => f.path !== caminho) }))
    if (tab.arquivo === caminho) ws.setServiceTab(tab.id, { arquivo: arquivoInicial({ ...tab.draft, files: restantes }) })
  }

  const alternarExecutavel = (caminho: string) =>
    mudarArquivos((atuais) => ({
      files: atuais.map((f) => (f.path === caminho ? { ...f, executable: !f.executable || undefined } : f)),
    }))

  const campo = (rotulo: string) =>
    edicao && (
      <div className="flex flex-col gap-1 px-1 py-1">
        <Input
          autoFocus
          value={edicao.valor}
          onChange={(e) => setEdicao({ ...edicao, valor: e.target.value })}
          onKeyDown={(e) => {
            if (e.key === 'Enter') {
              e.preventDefault()
              confirmar()
            } else if (e.key === 'Escape') {
              e.preventDefault()
              setEdicao(null)
            }
          }}
          // Sair do campo vazio desiste; com um caminho que serve, confirma; com
          // um que não serve, o campo fica, com o motivo à vista.
          onBlur={() => {
            if (edicao.valor.trim() === '') setEdicao(null)
            else if (!problema) confirmar()
          }}
          placeholder={a.placeholderCaminho}
          aria-label={rotulo}
          aria-invalid={problema !== null && edicao.valor !== '' ? true : undefined}
          spellCheck={false}
          className="h-7 font-mono text-xs"
        />
        {problema && edicao.valor !== '' && <p className="text-destructive text-[11px]">{a.problemas[problema]}</p>}
      </div>
    )

  return (
    <div className="flex h-full min-h-0 flex-col">
      <div className="flex items-center justify-between gap-1 border-b px-2 py-1.5">
        <span className="text-xs font-semibold">{a.titulo}</span>
        <Button
          variant="ghost"
          size="icon-xs"
          onClick={() => setEdicao({ tipo: 'novo', valor: '' })}
          disabled={files.length >= MAX_SERVICE_FILES}
          aria-label={a.novo}
          title={files.length >= MAX_SERVICE_FILES ? a.muitos(MAX_SERVICE_FILES) : a.novo}
        >
          <FilePlus2 className="size-3.5" />
        </Button>
      </div>

      <div className="min-h-0 flex-1 overflow-y-auto p-1">
        {edicao?.tipo === 'novo' && campo(a.nomeDoNovo)}
        {emOrdem.length === 0 && edicao?.tipo !== 'novo' ? (
          <p className="text-muted-foreground px-2 py-4 text-center text-xs">{a.vazia}</p>
        ) : (
          <ul className="flex flex-col">
            {emOrdem.map((f) =>
              edicao?.tipo === 'renomear' && edicao.de === f.path ? (
                <li key={f.path}>{campo(a.renomearPara)}</li>
              ) : (
                <li
                  key={f.path}
                  className={cn(
                    'group hover:bg-accent/60 flex items-center gap-0.5 rounded-md pr-0.5 text-xs',
                    tab.arquivo === f.path && 'bg-accent text-accent-foreground',
                  )}
                >
                  <button
                    type="button"
                    onClick={() => ws.setServiceTab(tab.id, { arquivo: f.path })}
                    aria-current={tab.arquivo === f.path || undefined}
                    title={f.path}
                    className="focus-visible:ring-ring/50 min-w-0 flex-1 truncate rounded-sm px-2 py-1 text-left font-mono outline-none focus-visible:ring-2"
                  >
                    {f.path}
                  </button>
                  <Button
                    variant="ghost"
                    size="icon-xs"
                    aria-pressed={!!f.executable}
                    aria-label={f.executable ? a.desmarcarExecutavel(f.path) : a.marcarExecutavel(f.path)}
                    title={a.executavelDica}
                    onClick={() => alternarExecutavel(f.path)}
                    className={cn(
                      'size-6',
                      f.executable
                        ? 'text-primary'
                        : 'text-muted-foreground opacity-0 group-hover:opacity-100 focus-visible:opacity-100',
                    )}
                  >
                    <SquareTerminal className="size-3" />
                  </Button>
                  <Button
                    variant="ghost"
                    size="icon-xs"
                    aria-label={a.renomear(f.path)}
                    title={a.renomear(f.path)}
                    onClick={() => setEdicao({ tipo: 'renomear', de: f.path, valor: f.path })}
                    className="text-muted-foreground size-6 opacity-0 group-hover:opacity-100 focus-visible:opacity-100"
                  >
                    <Pencil className="size-3" />
                  </Button>
                  <Button
                    variant="ghost"
                    size="icon-xs"
                    aria-label={a.apagar(f.path)}
                    title={a.apagar(f.path)}
                    onClick={() => apagar(f.path)}
                    className="text-muted-foreground hover:text-destructive size-6 opacity-0 group-hover:opacity-100 focus-visible:opacity-100"
                  >
                    <Trash2 className="size-3" />
                  </Button>
                </li>
              ),
            )}
          </ul>
        )}
      </div>

      {/* O total só interessa a quem se aproxima do limite. */}
      {total > MAX_SERVICE_BYTES / 2 && (
        <p
          className={cn(
            'border-t px-2 py-1 text-[11px] tabular-nums',
            total > MAX_SERVICE_BYTES ? 'text-destructive' : 'text-muted-foreground',
          )}
          title={total > MAX_SERVICE_BYTES ? a.totalGrande : undefined}
        >
          {a.total(formatarBytes(total), formatarBytes(MAX_SERVICE_BYTES))}
        </p>
      )}
    </div>
  )
}
