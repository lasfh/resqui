import { useState } from 'react'
import { AlertTriangle, Loader2 } from 'lucide-react'
import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { useTextos } from '@/i18n'
import {
  apiExamples,
  exemploDaResposta,
  MAX_CORPO_DO_EXEMPLO,
  motivoParaNaoSalvar,
  nomeSugerido,
} from '@/lib/api-examples'
import { formatBytes, statusTone, statusToneClass } from '@/lib/format'
import { ehRascunho } from '@/lib/tabs'
import type { RequestModel, ResponseModel } from '@/lib/types'
import { cn } from '@/lib/utils'

interface SaveExampleDialogProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  /**
   * A requisição salva que guarda o exemplo. Um rascunho (`draft:N`) ou nulo
   * ainda não existe no servidor: o diálogo pede para salvar antes.
   */
  requestId: string | null
  /** A resposta a guardar. */
  response: ResponseModel | null
  /**
   * Chamado com a requisição como o servidor a devolveu, já com o exemplo
   * novo: quem abriu o diálogo atualiza a aba (a cópia salva e o rascunho),
   * senão o próximo Salvar mandaria a lista antiga por cima.
   */
  onSaved: (request: RequestModel) => void
}

/**
 * "Salvar como exemplo": guarda a resposta que acabou de chegar junto
 * da requisição, como os examples do Postman — para a documentação, para a
 * exportação e para virar mock.
 */
export function SaveExampleDialog({ open, onOpenChange, response, ...props }: SaveExampleDialogProps) {
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      {open && response && <SaveExampleForm response={response} onOpenChange={onOpenChange} {...props} />}
    </Dialog>
  )
}

function SaveExampleForm({
  onOpenChange,
  requestId,
  response,
  onSaved,
}: Omit<SaveExampleDialogProps, 'open' | 'response'> & { response: ResponseModel }) {
  const t = useTextos()
  const ts = t.resposta.salvarExemplo
  const [nome, setNome] = useState(() => nomeSugerido(response))
  const [salvando, setSalvando] = useState(false)
  const [erro, setErro] = useState<string | null>(null)

  const naoSalva = !requestId || ehRascunho(requestId)
  const motivo = naoSalva ? ts.requisicaoNaoSalva : motivoParaNaoSalvar(response)
  const montado = exemploDaResposta(response, nome)
  const tamanho = response.bodyBase64 ? 0 : new TextEncoder().encode(response.body ?? '').length

  const salvar = async () => {
    if (motivo || !requestId || !nome.trim()) return
    setSalvando(true)
    setErro(null)
    try {
      const request = await apiExamples.create(requestId, montado.example)
      onSaved(request)
      onOpenChange(false)
    } catch (err) {
      setErro(err instanceof Error ? err.message : ts.erroAoSalvar)
    } finally {
      setSalvando(false)
    }
  }

  const notas: string[] = []
  if (montado.semCorpo) notas.push(ts.notaBinario)
  // Um aviso só para o corpo que não vai inteiro: o do limite do exemplo já
  // diz o que fica, mesmo quando a resposta também chegou cortada. Um corpo
  // binário não vai, cortado ou não.
  if (tamanho > MAX_CORPO_DO_EXEMPLO) notas.push(ts.notaTamanho(formatBytes(tamanho)))
  else if (montado.cortado && !montado.semCorpo) notas.push(ts.notaCortada)
  if (Object.keys(response.headers ?? {}).some((h) => h.toLowerCase() === 'set-cookie')) {
    notas.push(ts.notaSetCookie)
  }

  return (
    <DialogContent className="sm:max-w-md">
      <DialogHeader>
        <DialogTitle>{ts.titulo}</DialogTitle>
        <DialogDescription>{ts.descricao}</DialogDescription>
      </DialogHeader>

      <div className="grid gap-3">
        <div className="flex items-center gap-2 text-xs">
          <span className={cn('font-mono font-semibold tabular-nums', statusToneClass[statusTone(response.status)])}>
            {response.status} {response.statusText}
          </span>
          {response.contentType && (
            <span className="text-muted-foreground truncate font-mono">{response.contentType}</span>
          )}
          {!response.bodyBase64 && (
            <span className="text-muted-foreground ml-auto shrink-0 tabular-nums">
              {formatBytes(tamanho)}
            </span>
          )}
        </div>

        <div className="grid gap-2">
          <Label htmlFor="exemplo-nome">{t.comum.campos.nome}</Label>
          <Input
            id="exemplo-nome"
            autoFocus
            value={nome}
            disabled={Boolean(motivo)}
            onChange={(e) => setNome(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === 'Enter') {
                e.preventDefault()
                void salvar()
              }
            }}
          />
        </div>

        {motivo ? (
          <p role="alert" className="text-destructive text-sm">
            {motivo}
          </p>
        ) : (
          notas.map((nota) => (
            <p key={nota} className="text-muted-foreground flex items-start gap-2 text-xs">
              <AlertTriangle className="text-status-warn mt-px size-3.5 shrink-0" aria-hidden />
              {nota}
            </p>
          ))
        )}

        {erro && (
          <p role="alert" className="text-destructive text-sm">
            {erro}
          </p>
        )}
      </div>

      <DialogFooter>
        <Button variant="outline" onClick={() => onOpenChange(false)}>
          {t.comum.acoes.cancelar}
        </Button>
        <Button onClick={() => void salvar()} disabled={Boolean(motivo) || !nome.trim() || salvando}>
          {salvando && <Loader2 className="animate-spin" />}
          {ts.salvar}
        </Button>
      </DialogFooter>
    </DialogContent>
  )
}
