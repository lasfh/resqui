import { useState } from 'react'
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

interface PromptDialogProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  title: string
  description?: string
  label: string
  initialValue?: string
  confirmLabel?: string
  onConfirm: (value: string) => void
}

/** Diálogo simples de texto, usado para criar e renomear coleções e pastas. */
export function PromptDialog({ open, onOpenChange, ...props }: PromptDialogProps) {
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      {/* A `key` remonta o formulário a cada abertura, para que ele nunca
          mostre o valor digitado da vez anterior. */}
      {open && <PromptForm key={props.initialValue ?? ''} onOpenChange={onOpenChange} {...props} />}
    </Dialog>
  )
}

function PromptForm({
  onOpenChange,
  title,
  description,
  label,
  initialValue = '',
  confirmLabel,
  onConfirm,
}: Omit<PromptDialogProps, 'open'>) {
  const t = useTextos()
  const [value, setValue] = useState(initialValue)

  const submit = () => {
    const trimmed = value.trim()
    if (!trimmed) return
    onConfirm(trimmed)
    onOpenChange(false)
  }

  return (
    <DialogContent className="sm:max-w-md">
      <DialogHeader>
        <DialogTitle>{title}</DialogTitle>
        {description && <DialogDescription>{description}</DialogDescription>}
      </DialogHeader>
      <div className="grid gap-2">
        <Label htmlFor="prompt-input">{label}</Label>
        <Input
          id="prompt-input"
          autoFocus
          value={value}
          onChange={(e) => setValue(e.target.value)}
          onKeyDown={(e) => {
            if (e.key === 'Enter') {
              e.preventDefault()
              submit()
            }
          }}
        />
      </div>
      <DialogFooter>
        <Button variant="outline" onClick={() => onOpenChange(false)}>
          {t.comum.acoes.cancelar}
        </Button>
        <Button onClick={submit} disabled={!value.trim()}>
          {confirmLabel ?? t.comum.acoes.salvar}
        </Button>
      </DialogFooter>
    </DialogContent>
  )
}
