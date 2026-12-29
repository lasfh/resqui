import { Plus, Trash2 } from 'lucide-react'
import { FilePicker } from '@/components/file-picker'
import { Button } from '@/components/ui/button'
import { VarInput } from '@/components/var-input'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { Switch } from '@/components/ui/switch'
import { useTextos } from '@/i18n'
import type { BodyField, FieldType } from '@/lib/types'
import { cn } from '@/lib/utils'

interface BodyFieldsEditorProps {
  items: BodyField[]
  onChange: (items: BodyField[]) => void
  /**
   * Libera campos de arquivo. Só o multipart os carrega: um formulário
   * urlencoded não tem como levar um arquivo.
   */
  allowFiles?: boolean
  emptyHint?: string
}

/** Tabela dos campos de um corpo de formulário, de texto ou de arquivo. */
export function BodyFieldsEditor({
  items,
  onChange,
  allowFiles = false,
  emptyHint,
}: BodyFieldsEditorProps) {
  const t = useTextos()
  const tabela = t.requisicao.tabela
  const update = (index: number, patch: Partial<BodyField>) =>
    onChange(items.map((item, i) => (i === index ? { ...item, ...patch } : item)))
  const remove = (index: number) => onChange(items.filter((_, i) => i !== index))
  const add = () => onChange([...items, { key: '', value: '', type: 'text', enabled: true }])

  // Trocar de tipo descarta o que era do tipo anterior, para não enviar em
  // silêncio um valor que a linha não mostra mais.
  const setType = (index: number, type: FieldType) =>
    update(index, { type, value: '', fileId: undefined })

  const colunas = allowFiles
    ? 'grid-cols-[auto_1fr_auto_1.6fr_auto]'
    : 'grid-cols-[auto_1fr_1.4fr_auto]'

  return (
    <div className="flex flex-col gap-2">
      {items.length === 0 && emptyHint && (
        <p className="text-muted-foreground px-1 text-xs">{emptyHint}</p>
      )}

      {items.length > 0 && (
        <div className="overflow-hidden rounded-lg border">
          <div
            className={cn(
              'text-muted-foreground bg-muted/50 grid items-center gap-2 border-b px-2 py-1.5 text-xs font-medium',
              colunas,
            )}
          >
            <span className="w-9" />
            <span>{tabela.campo}</span>
            {allowFiles && <span className="w-28">{t.comum.campos.tipo}</span>}
            <span>{t.comum.campos.valor}</span>
            <span className="w-7" />
          </div>

          {items.map((item, index) => {
            const isFile = item.type === 'file'
            return (
              <div
                key={index}
                className={cn(
                  'grid items-center gap-2 border-b px-2 py-1.5 last:border-b-0',
                  colunas,
                )}
              >
                <div className="flex w-9 justify-center">
                  <Switch
                    checked={item.enabled}
                    onCheckedChange={(enabled) => update(index, { enabled })}
                    aria-label={item.enabled ? tabela.desativarLinha : tabela.ativarLinha}
                  />
                </div>

                <VarInput
                  value={item.key}
                  onChange={(key) => update(index, { key })}
                  placeholder={tabela.campo}
                  aria-label={tabela.campo}
                  className={cn(
                    'h-8 border-0 font-mono text-xs shadow-none focus-visible:ring-1',
                    !item.enabled && 'opacity-50',
                  )}
                />

                {allowFiles && (
                  <Select
                    value={item.type ?? 'text'}
                    onValueChange={(v) => setType(index, v as FieldType)}
                  >
                    <SelectTrigger size="sm" className="w-28" aria-label={tabela.tipoDoCampo}>
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      <SelectItem value="text">{tabela.texto}</SelectItem>
                      <SelectItem value="file">{t.comum.campos.arquivo}</SelectItem>
                    </SelectContent>
                  </Select>
                )}

                <div className={cn('min-w-0', !item.enabled && 'opacity-50')}>
                  {isFile ? (
                    <FilePicker
                      fileId={item.fileId}
                      onChange={(fileId) => update(index, { fileId })}
                    />
                  ) : (
                    <VarInput
                      value={item.value ?? ''}
                      onChange={(value) => update(index, { value })}
                      placeholder={t.comum.campos.valor}
                      aria-label={t.comum.campos.valor}
                      className="h-8 border-0 font-mono text-xs shadow-none focus-visible:ring-1"
                    />
                  )}
                </div>

                <Button
                  variant="ghost"
                  size="icon-xs"
                  onClick={() => remove(index)}
                  aria-label={tabela.removerLinha}
                  title={tabela.removerLinha}
                  className="text-muted-foreground hover:text-destructive"
                >
                  <Trash2 />
                </Button>
              </div>
            )
          })}
        </div>
      )}

      <Button variant="outline" size="sm" onClick={add} className="self-start">
        <Plus /> {t.comum.acoes.adicionar}
      </Button>
    </div>
  )
}
