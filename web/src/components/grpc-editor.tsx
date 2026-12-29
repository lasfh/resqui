import { useEffect, useMemo, useRef, useState } from 'react'
import { Braces, FileCode2, Loader2, RefreshCw, Sparkles, X } from 'lucide-react'
import { toast } from 'sonner'
import { CodeEditor } from '@/components/code-editor'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { reportError } from '@/hooks/workspace/feedback'
import { useTextos } from '@/i18n'
import { api } from '@/lib/api'
import { apiGRPC } from '@/lib/api-grpc'
import { prettyJson } from '@/lib/format'
import { paraExecucao } from '@/lib/request-model'
import type {
  GRPCBody,
  GRPCMethodInfo,
  GRPCServiceInfo,
  GRPCStreamType,
  RequestModel,
} from '@/lib/types'

function tipoDoMetodo(m: GRPCMethodInfo | undefined): GRPCStreamType {
  if (!m) return 'unary'
  if (m.clientStreaming && m.serverStreaming) return 'bidi_streaming'
  if (m.clientStreaming) return 'client_streaming'
  if (m.serverStreaming) return 'server_streaming'
  return 'unary'
}

interface GRPCEditorProps {
  draft: RequestModel
  collectionId: string
  environmentId?: string
  onChange: (grpc: GRPCBody) => void
  onStreamTypeChange?: (streamType: GRPCStreamType) => void
}

/**
 * Editor de chamadas gRPC: reflexão de servidor (v1/v1alpha), upload de
 * arquivos .proto compilados no backend, seleção de serviço/método com
 * fallback manual e payload JSON com variáveis `{{...}}`.
 */
export function GRPCEditor({
  draft,
  collectionId,
  environmentId,
  onChange,
  onStreamTypeChange,
}: GRPCEditorProps) {
  const t = useTextos().requisicao.grpc
  const grpc = useMemo<GRPCBody>(() => draft.body.grpc ?? {}, [draft.body.grpc])
  const protoFileIds = useMemo(() => grpc.protoFileIds ?? [], [grpc.protoFileIds])
  const fileInputRef = useRef<HTMLInputElement>(null)

  const [services, setServices] = useState<GRPCServiceInfo[]>([])
  const [source, setSource] = useState<'reflection' | 'proto' | null>(null)
  const [loading, setLoading] = useState(false)
  const [uploading, setUploading] = useState(false)
  const [fileNames, setFileNames] = useState<Record<string, string>>({})

  // Carrega nomes dos arquivos .proto já vinculados a uma requisição salva.
  useEffect(() => {
    const pendentes = protoFileIds.filter((id) => !(id in fileNames))
    if (pendentes.length === 0) return
    let vivo = true
    void Promise.all(
      pendentes.map(async (id) => {
        try {
          const meta = await api.files.get(id)
          return [id, meta.name] as const
        } catch {
          return [id, id] as const
        }
      }),
    ).then((pares) => {
      if (!vivo) return
      setFileNames((atual) => ({ ...atual, ...Object.fromEntries(pares) }))
    })
    return () => {
      vivo = false
    }
  }, [protoFileIds, fileNames])

  const servicoAtual = useMemo(
    () => services.find((s) => s.name === grpc.service),
    [services, grpc.service],
  )
  const metodoAtual = useMemo(
    () => servicoAtual?.methods.find((m) => m.name === grpc.method),
    [servicoAtual, grpc.method],
  )
  const streamType = tipoDoMetodo(metodoAtual)

  useEffect(() => {
    onStreamTypeChange?.(streamType)
  }, [streamType, onStreamTypeChange])

  const refletir = async (overrideGRPC?: GRPCBody) => {
    setLoading(true)
    try {
      const grpcEfetivo = overrideGRPC ?? grpc
      const reqExec = paraExecucao({
        ...draft,
        body: { ...draft.body, mode: 'grpc', grpc: grpcEfetivo },
      })
      const res = await apiGRPC.reflect({
        request: reqExec,
        collectionId,
        environmentId,
      })
      setServices(res.services ?? [])
      setSource(res.source)
      if ((res.services?.length ?? 0) > 0 && !grpcEfetivo.service) {
        const primeiro = res.services[0]
        const primeiroMetodo = primeiro.methods[0]
        if (primeiroMetodo) {
          const payloadAtual = (grpcEfetivo.payload ?? '').trim()
          const proximoPayload =
            !payloadAtual || payloadAtual === '{}'
              ? primeiroMetodo.samplePayload || '{}'
              : grpcEfetivo.payload
          onChange({
            ...grpcEfetivo,
            service: primeiro.name,
            method: primeiroMetodo.name,
            payload: proximoPayload,
          })
          onStreamTypeChange?.(tipoDoMetodo(primeiroMetodo))
        }
      }
    } catch (err) {
      reportError(err, t.erroRefletir)
    } finally {
      setLoading(false)
    }
  }

  const enviarProtos = async (files: FileList | null) => {
    if (!files || files.length === 0) return
    setUploading(true)
    try {
      const novosIds: string[] = []
      const novosNomes: Record<string, string> = {}
      for (const file of Array.from(files)) {
        const meta = await api.files.upload(file)
        novosIds.push(meta.id)
        novosNomes[meta.id] = meta.name
      }
      setFileNames((atual) => ({ ...atual, ...novosNomes }))
      const merged = [...new Set([...protoFileIds, ...novosIds])]
      const proximoGRPC: GRPCBody = { ...grpc, protoFileIds: merged }
      onChange(proximoGRPC)
      await refletir(proximoGRPC)
    } catch (err) {
      reportError(err, t.erroEnviarProto)
    } finally {
      setUploading(false)
      if (fileInputRef.current) fileInputRef.current.value = ''
    }
  }

  const removerProto = async (id: string) => {
    const restantes = protoFileIds.filter((item) => item !== id)
    const proximoGRPC: GRPCBody = {
      ...grpc,
      protoFileIds: restantes.length > 0 ? restantes : undefined,
    }
    onChange(proximoGRPC)
    if (restantes.length > 0) {
      await refletir(proximoGRPC)
    } else {
      setServices([])
      setSource(null)
    }
  }

  const escolherServico = (nome: string) => {
    const svc = services.find((s) => s.name === nome)
    const primeiroMetodo = svc?.methods[0]
    onChange({
      ...grpc,
      service: nome,
      method: primeiroMetodo?.name ?? '',
      ...(primeiroMetodo && (!(grpc.payload ?? '').trim() || grpc.payload?.trim() === '{}')
        ? { payload: primeiroMetodo.samplePayload || '{}' }
        : {}),
    })
    onStreamTypeChange?.(tipoDoMetodo(primeiroMetodo))
  }

  const escolherMetodo = (nome: string) => {
    const met = servicoAtual?.methods.find((m) => m.name === nome)
    const payloadAtual = (grpc.payload ?? '').trim()
    onChange({
      ...grpc,
      method: nome,
      ...(!payloadAtual || payloadAtual === '{}'
        ? { payload: met?.samplePayload || '{}' }
        : {}),
    })
    onStreamTypeChange?.(tipoDoMetodo(met))
  }

  const gerarExemplo = () => {
    if (!metodoAtual?.samplePayload) return
    onChange({ ...grpc, payload: prettyJson(metodoAtual.samplePayload) })
  }

  const formatar = () => {
    if (!grpc.payload) return
    const formatado = prettyJson(grpc.payload)
    if (formatado === grpc.payload) return
    onChange({ ...grpc, payload: formatado })
  }

  return (
    <div className="flex h-full min-h-0 flex-col gap-3">
      <div className="flex flex-wrap items-center gap-2">
        <Button
          variant="outline"
          size="xs"
          onClick={() => void refletir()}
          disabled={loading || uploading}
        >
          {loading ? <Loader2 className="animate-spin" /> : <RefreshCw />}
          {loading ? t.refletindo : t.refletir}
        </Button>

        <input
          ref={fileInputRef}
          type="file"
          multiple
          accept=".proto"
          className="hidden"
          onChange={(e) => void enviarProtos(e.target.files)}
        />
        <Button
          variant="outline"
          size="xs"
          onClick={() => fileInputRef.current?.click()}
          disabled={uploading || loading}
        >
          {uploading ? <Loader2 className="animate-spin" /> : <FileCode2 />}
          {t.adicionarProto}
        </Button>

        {source && (
          <Badge variant="outline" className="text-[10px] font-normal">
            {source === 'proto' ? t.fonteProto : t.fonteReflection}
          </Badge>
        )}

        <div className="ml-auto flex items-center gap-1.5">
          <Button
            variant="ghost"
            size="xs"
            onClick={gerarExemplo}
            disabled={!metodoAtual?.samplePayload}
          >
            <Sparkles className="size-3.5" />
            {t.gerarExemplo}
          </Button>
          <Button
            variant="ghost"
            size="xs"
            onClick={() => {
              if (!grpc.payload) return
              try {
                JSON.parse(grpc.payload)
                formatar()
              } catch {
                toast.error(t.payloadPlaceholder)
              }
            }}
            disabled={!grpc.payload?.trim()}
          >
            <Braces className="size-3.5" />
          </Button>
        </div>
      </div>

      {protoFileIds.length > 0 && (
        <div className="flex flex-wrap items-center gap-1.5">
          {protoFileIds.map((id) => {
            const nome = fileNames[id] ?? id
            return (
              <Badge key={id} variant="secondary" className="gap-1 font-mono text-[10px]">
                <FileCode2 className="size-3" />
                <span>{nome}</span>
                <button
                  type="button"
                  onClick={() => void removerProto(id)}
                  aria-label={t.removerProto(nome)}
                  className="hover:text-destructive rounded-sm outline-none"
                >
                  <X className="size-3" />
                </button>
              </Badge>
            )
          })}
        </div>
      )}

      {services.length > 0 ? (
        <div className="grid grid-cols-1 gap-2 sm:grid-cols-2">
          <div className="flex flex-col gap-1">
            <label className="text-muted-foreground text-xs">{t.servico}</label>
            <Select value={grpc.service ?? ''} onValueChange={escolherServico}>
              <SelectTrigger className="font-mono text-xs">
                <SelectValue placeholder={t.servicoPlaceholder} />
              </SelectTrigger>
              <SelectContent>
                {services.map((s) => (
                  <SelectItem key={s.name} value={s.name} className="font-mono text-xs">
                    {s.name}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </div>
          <div className="flex flex-col gap-1">
            <label className="text-muted-foreground text-xs">{t.metodo}</label>
            <Select value={grpc.method ?? ''} onValueChange={escolherMetodo}>
              <SelectTrigger className="font-mono text-xs">
                <SelectValue placeholder={t.metodoPlaceholder} />
              </SelectTrigger>
              <SelectContent>
                {(servicoAtual?.methods ?? []).map((m) => {
                  const tipo = tipoDoMetodo(m)
                  return (
                    <SelectItem key={m.name} value={m.name} className="font-mono text-xs">
                      <span className="flex items-center gap-2">
                        <span>{m.name}</span>
                        <Badge variant="outline" className="text-[10px] font-normal">
                          {t.tipos[tipo]}
                        </Badge>
                      </span>
                    </SelectItem>
                  )
                })}
              </SelectContent>
            </Select>
          </div>
        </div>
      ) : (
        <div className="flex flex-col gap-2">
          <div className="grid grid-cols-1 gap-2 sm:grid-cols-2">
            <div className="flex flex-col gap-1">
              <label className="text-muted-foreground text-xs">{t.servico}</label>
              <Input
                value={grpc.service ?? ''}
                onChange={(e) => onChange({ ...grpc, service: e.target.value })}
                placeholder={t.servicoPlaceholder}
                className="font-mono text-xs"
                spellCheck={false}
              />
            </div>
            <div className="flex flex-col gap-1">
              <label className="text-muted-foreground text-xs">{t.metodo}</label>
              <Input
                value={grpc.method ?? ''}
                onChange={(e) => onChange({ ...grpc, method: e.target.value })}
                placeholder={t.metodoPlaceholder}
                className="font-mono text-xs"
                spellCheck={false}
              />
            </div>
          </div>
          <p className="text-muted-foreground text-xs">{t.semServicos}</p>
        </div>
      )}

      {(streamType === 'client_streaming' || streamType === 'bidi_streaming') && (
        <p className="text-muted-foreground text-xs">{t.dicaStreaming}</p>
      )}

      <CodeEditor
        value={grpc.payload ?? ''}
        onChange={(payload) => onChange({ ...grpc, payload })}
        language="json"
        placeholder={t.payloadPlaceholder}
        suggestVars
        lineNumbers
        className="min-h-[12rem] flex-1"
      />
    </div>
  )
}
