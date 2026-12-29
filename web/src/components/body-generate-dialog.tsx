import { useEffect, useMemo, useRef, useState } from 'react'
import { AlertTriangle, Loader2, Settings2, Sparkles } from 'lucide-react'
import { toast } from 'sonner'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Label } from '@/components/ui/label'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { Textarea } from '@/components/ui/textarea'
import { useIdioma, useTextos } from '@/i18n'
import { pedirConfiguracoes } from '@/lib/abrir-configuracoes'
import { ErroDaIA, apiIA } from '@/lib/api-ia'
import { mediaTypesDaSpec, schemaDaMidiaFormatado } from '@/lib/gerar-corpo-ia'
import { NOMES_DOS_PROVEDORES } from '@/lib/ia-config'
import { provedorDe, type AIStatus, type BodyGenerationResult } from '@/lib/ia-types'
import type { ResponseContract } from '@/lib/types'

interface BodyGenerateDialogProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  requestId: string
  requestName: string
  contract: ResponseContract
  onApplied: (resultado: BodyGenerationResult) => void
}

/**
 * Diálogo para gerar o rascunho de corpo de uma requisição a partir do schema
 * OpenAPI/Swagger salvo nela, usando o provedor de IA configurado.
 */
export function BodyGenerateDialog({
  open,
  onOpenChange,
  requestId,
  requestName,
  contract,
  onApplied,
}: BodyGenerateDialogProps) {
  const t = useTextos()
  const g = t.requisicao.corpo.gerarIA
  const idioma = useIdioma()
  const mediaTypes = useMemo(() => mediaTypesDaSpec(contract), [contract])

  const [mediaType, setMediaType] = useState(mediaTypes[0] ?? '')
  const [prompt, setPrompt] = useState('')
  const [status, setStatus] = useState<AIStatus | null>(null)
  const [erroStatus, setErroStatus] = useState<string | null>(null)
  const [erro, setErro] = useState<{ mensagem: string; kind: string } | null>(null)
  const [gerando, setGerando] = useState(false)
  const abortRef = useRef<AbortController | null>(null)

  const midiaSelecionada = mediaTypes.includes(mediaType) ? mediaType : (mediaTypes[0] ?? '')
  const schemaPreview = useMemo(
    () => schemaDaMidiaFormatado(contract, midiaSelecionada),
    [contract, midiaSelecionada],
  )

  useEffect(() => {
    if (!open) return
    let ativo = true
    const carregar = () => {
      apiIA
        .get()
        .then((s) => {
          if (!ativo) return
          setStatus(s)
          setErroStatus(null)
        })
        .catch(() => {
          if (!ativo) return
          setErroStatus(g.erroCarregarIA)
        })
    }
    carregar()
    const parar = apiIA.aoMudar(carregar)
    return () => {
      ativo = false
      parar()
    }
  }, [open, g.erroCarregarIA])

  useEffect(() => {
    if (!open && abortRef.current) {
      abortRef.current.abort()
      abortRef.current = null
    }
  }, [open])

  useEffect(() => {
    return () => {
      abortRef.current?.abort()
    }
  }, [])

  const provedor = status ? provedorDe(status) : null
  const semCredencial = Boolean(status && status.credential.source === 'none')
  const semModeloLocal = Boolean(status && status.local && !status.model)
  const precisaConfigurar = semCredencial || semModeloLocal
  const erroDeConfig = erro && (erro.kind === 'no-credential' || erro.kind === 'model' || erro.kind === 'changed')

  const gerar = async () => {
    if (!midiaSelecionada || gerando) return
    abortRef.current?.abort()
    const ctrl = new AbortController()
    abortRef.current = ctrl
    setGerando(true)
    setErro(null)
    try {
      const res = await apiIA.generateBody(
        requestId,
        {
          prompt: prompt.trim() || undefined,
          mediaType: midiaSelecionada,
          language: idioma,
          provider: status ? provedorDe(status) : undefined,
          model: status?.model || undefined,
        },
        ctrl.signal,
      )
      if (ctrl.signal.aborted) return
      onApplied(res)
      if (res.warnings?.length) {
        toast.warning(g.sucessoComAvisos(res.warnings.length), {
          description: res.warnings.slice(0, 3).join('\n'),
          duration: 9000,
        })
      } else {
        toast.success(g.sucesso, {
          description: res.notes || undefined,
        })
      }
      onOpenChange(false)
    } catch (err) {
      if (ctrl.signal.aborted) return
      if (err instanceof ErroDaIA) {
        setErro({ mensagem: err.message, kind: err.kind })
      } else {
        setErro({
          mensagem: err instanceof Error && err.message ? err.message : g.erroGerar,
          kind: '',
        })
      }
    } finally {
      if (abortRef.current === ctrl) abortRef.current = null
      setGerando(false)
    }
  }

  const cancelar = () => {
    abortRef.current?.abort()
    abortRef.current = null
    setGerando(false)
  }

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-lg">
        <DialogHeader>
          <DialogTitle className="flex items-center gap-2">
            <Sparkles className="size-4" aria-hidden />
            {g.titulo}
          </DialogTitle>
          <DialogDescription>{g.descricao(requestName)}</DialogDescription>
        </DialogHeader>

        <div className="flex flex-col gap-3">
          <div className="flex flex-wrap items-center gap-2">
            {provedor && status && (
              <Badge variant="outline" className="font-mono text-[11px] font-normal">
                {g.provedorModelo(NOMES_DOS_PROVEDORES[provedor], status.model)}
              </Badge>
            )}
            {mediaTypes.length === 1 && midiaSelecionada && (
              <Badge variant="secondary" className="font-mono text-[11px] font-normal">
                {midiaSelecionada}
              </Badge>
            )}
          </div>

          {mediaTypes.length > 1 && (
            <div className="flex flex-col gap-1.5">
              <Label htmlFor="body-ai-media-type" className="text-xs">
                {g.tipoDeMidia}
              </Label>
              <Select value={midiaSelecionada} onValueChange={setMediaType} disabled={gerando}>
                <SelectTrigger id="body-ai-media-type" size="sm" className="font-mono text-xs">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  {mediaTypes.map((mt) => (
                    <SelectItem key={mt} value={mt} className="font-mono text-xs">
                      {mt}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>
          )}

          <div className="flex flex-col gap-1.5">
            <Label htmlFor="body-ai-prompt" className="text-xs">
              {g.instrucoes}
            </Label>
            <Textarea
              id="body-ai-prompt"
              value={prompt}
              onChange={(e) => setPrompt(e.target.value)}
              onKeyDown={(e) => {
                if ((e.metaKey || e.ctrlKey) && e.key === 'Enter' && !precisaConfigurar) {
                  e.preventDefault()
                  void gerar()
                }
              }}
              placeholder={g.instrucoesPlaceholder}
              disabled={gerando}
              rows={3}
              className="resize-none text-xs"
            />
          </div>

          {schemaPreview && (
            <details className="rounded-md border px-2.5 py-1.5 text-xs">
              <summary className="text-muted-foreground cursor-pointer select-none">
                {g.verSchema}
              </summary>
              <pre className="bg-muted/40 mt-2 max-h-40 overflow-auto rounded p-2 font-mono text-[11px] whitespace-pre-wrap">
                {schemaPreview}
              </pre>
            </details>
          )}

          {erroStatus && (
            <div className="text-destructive flex items-center gap-2 rounded-md border border-current/20 px-3 py-2 text-xs">
              <AlertTriangle className="size-3.5 shrink-0" aria-hidden />
              <span>{erroStatus}</span>
            </div>
          )}

          {precisaConfigurar && (
            <div className="bg-muted/50 flex flex-wrap items-center justify-between gap-2 rounded-md border px-3 py-2 text-xs">
              <span>{semCredencial ? g.semCredencial : g.semModeloLocal}</span>
              <Button
                variant="outline"
                size="xs"
                onClick={() => pedirConfiguracoes('ai')}
              >
                <Settings2 /> {g.abrirConfigIA}
              </Button>
            </div>
          )}

          {erro && (
            <div className="text-destructive flex flex-col gap-2 rounded-md border border-current/20 px-3 py-2 text-xs">
              <div className="flex items-start gap-2">
                <AlertTriangle className="mt-0.5 size-3.5 shrink-0" aria-hidden />
                <span>{erro.mensagem}</span>
              </div>
              {erroDeConfig && (
                <Button
                  variant="outline"
                  size="xs"
                  className="self-start"
                  onClick={() => pedirConfiguracoes('ai')}
                >
                  <Settings2 /> {g.abrirConfigIA}
                </Button>
              )}
            </div>
          )}
        </div>

        <DialogFooter className="gap-2">
          {gerando ? (
            <Button variant="outline" onClick={cancelar}>
              {g.cancelar}
            </Button>
          ) : (
            <Button variant="ghost" onClick={() => onOpenChange(false)}>
              {g.fechar}
            </Button>
          )}
          <Button
            onClick={() => void gerar()}
            disabled={gerando || precisaConfigurar || !midiaSelecionada}
          >
            {gerando ? <Loader2 className="animate-spin" /> : <Sparkles />}
            {gerando ? g.gerando : g.gerar}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
