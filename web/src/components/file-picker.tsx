import { useEffect, useRef, useState } from 'react'
import { Paperclip, X } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { reportError } from '@/hooks/workspace/feedback'
import { formatarBytes, useTextos } from '@/i18n'
import { api } from '@/lib/api'
import type { UploadedFile } from '@/lib/types'
import { cn } from '@/lib/utils'

/**
 * Escolhe um arquivo e o envia ao servidor, que passa a guardá-lo ao lado do
 * banco. O corpo da requisição fica só com o id — assim a escolha sobrevive a
 * fechar o app, coisa que um File do navegador não faria.
 */
export function FilePicker({
  fileId,
  onChange,
  className,
}: {
  fileId: string | undefined
  onChange: (fileId: string | undefined) => void
  className?: string
}) {
  const t = useTextos()
  const input = useRef<HTMLInputElement>(null)
  const [file, setFile] = useState<UploadedFile | null>(null)
  const [enviando, setEnviando] = useState(false)
  // O id que o servidor não achou. Guardado à parte para não acusar a falta
  // enquanto a busca ainda corre.
  const [perdido, setPerdido] = useState<string | null>(null)

  // Ao abrir uma requisição salva só existe o id: os metadados vêm do servidor.
  useEffect(() => {
    if (!fileId) return
    let vivo = true
    void api.files
      .get(fileId)
      .then((f) => vivo && setFile(f))
      .catch(() => vivo && setPerdido(fileId))
    return () => {
      vivo = false
    }
  }, [fileId])

  const escolher = async (escolhido: File) => {
    setEnviando(true)
    try {
      const enviado = await api.files.upload(escolhido)
      setFile(enviado)
      onChange(enviado.id)
    } catch (err) {
      reportError(err, t.requisicao.arquivo.naoEnviado)
    } finally {
      setEnviando(false)
      // Permite reescolher o mesmo arquivo depois de removê-lo.
      if (input.current) input.current.value = ''
    }
  }

  // Derivado, e não zerado por efeito: enquanto os metadados do id novo não
  // chegam, os do anterior não devem aparecer no lugar.
  const atual = file && file.id === fileId ? file : null
  const faltando = Boolean(fileId) && fileId === perdido && !atual && !enviando

  return (
    // Numa célula estreita o nome (ou o erro) desce para a linha de baixo: na
    // mesma linha do botão ele sumia, e o X ia parar sob a lixeira da linha.
    <div className={cn('flex min-w-0 flex-wrap items-center gap-1.5', className)}>
      <input
        ref={input}
        type="file"
        className="hidden"
        onChange={(e) => {
          const escolhido = e.target.files?.[0]
          if (escolhido) void escolher(escolhido)
        }}
      />
      <Button
        variant="outline"
        size="xs"
        onClick={() => input.current?.click()}
        disabled={enviando}
        // Não cede lugar ao nome do arquivo, mas também não passa da célula.
        className="max-w-full shrink-0"
      >
        <Paperclip />
        <span className="truncate">
          {enviando
            ? t.requisicao.arquivo.enviando
            : atual
              ? t.requisicao.arquivo.trocar
              : t.comum.acoes.escolherArquivo}
        </span>
      </Button>

      {atual && (
        <div className="flex max-w-full min-w-0 items-center gap-1.5">
          <span className="min-w-0 truncate text-xs" title={`${atual.name} — ${atual.contentType}`}>
            {atual.name}
          </span>
          <span className="text-muted-foreground shrink-0 font-mono text-[10px] tabular-nums">
            {formatarBytes(atual.size)}
          </span>
          <Button
            variant="ghost"
            size="icon-xs"
            aria-label={t.requisicao.arquivo.remover}
            title={t.requisicao.arquivo.remover}
            onClick={() => {
              setFile(null)
              onChange(undefined)
            }}
            className="text-muted-foreground hover:text-destructive shrink-0"
          >
            <X className="size-3" />
          </Button>
        </div>
      )}

      {faltando && (
        <span className="text-destructive text-xs">{t.requisicao.arquivo.sumiu}</span>
      )}
    </div>
  )
}
