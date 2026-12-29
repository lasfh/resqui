import { useState } from 'react'
import { Pencil } from 'lucide-react'
import { Markdown } from '@/components/markdown'
import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Textarea } from '@/components/ui/textarea'
import { useTextos } from '@/i18n'

interface DescriptionDialogProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  title: string
  hint?: string
  value: string
  onSave: (description: string) => void
  /**
   * Só leitura: sem o botão de editar. É a descrição de uma coleção
   * sincronizada com um arquivo, que vem dele e só muda mudando o arquivo.
   */
  somenteLeitura?: boolean
}

/**
 * Mostra a descrição de uma coleção ou pasta, e deixa editá-la.
 *
 * Nasce em leitura porque é assim que a descrição costuma ser usada — ela vem
 * escrita de quem publicou a coleção, e quem abre quer ler o que os endpoints
 * esperam, não redigir. Em leitura o Markdown é renderizado, que é como ele foi
 * escrito para ser lido; editar mostra o texto-fonte, com a marcação à vista.
 */
export function DescriptionDialog({ open, onOpenChange, ...props }: DescriptionDialogProps) {
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      {/* A `key` remonta o formulário a cada abertura, para que ele nunca
          mostre o texto de outra pasta nem uma edição abandonada. */}
      {open && <DescriptionForm key={props.title} onOpenChange={onOpenChange} {...props} />}
    </Dialog>
  )
}

function DescriptionForm({
  onOpenChange,
  title,
  hint,
  value,
  onSave,
  somenteLeitura = false,
}: Omit<DescriptionDialogProps, 'open'>) {
  const t = useTextos()
  const [editing, setEditing] = useState(!somenteLeitura && value.trim() === '')
  const [draft, setDraft] = useState(value)

  const submit = () => {
    onSave(draft.trim())
    onOpenChange(false)
  }

  return (
    <DialogContent className="flex max-h-[85vh] flex-col sm:max-w-2xl">
      <DialogHeader>
        <DialogTitle>{title}</DialogTitle>
        {hint && <DialogDescription>{hint}</DialogDescription>}
      </DialogHeader>

      {editing ? (
        <Textarea
          autoFocus
          aria-label={t.nucleo.descricao.campo}
          value={draft}
          onChange={(e) => setDraft(e.target.value)}
          placeholder={t.nucleo.descricao.exemplo}
          className="min-h-[40vh] flex-1 font-mono text-xs leading-relaxed"
        />
      ) : (
        <div className="min-h-0 flex-1 overflow-y-auto pr-1">
          <Markdown source={value} />
        </div>
      )}

      <DialogFooter>
        {editing ? (
          <>
            <Button variant="outline" onClick={() => onOpenChange(false)}>
              {t.comum.acoes.cancelar}
            </Button>
            <Button onClick={submit}>{t.comum.acoes.salvar}</Button>
          </>
        ) : (
          <>
            {!somenteLeitura && (
              <Button variant="outline" onClick={() => setEditing(true)}>
                <Pencil /> {t.comum.acoes.editar}
              </Button>
            )}
            <Button variant="outline" onClick={() => onOpenChange(false)}>
              {t.comum.acoes.fechar}
            </Button>
          </>
        )}
      </DialogFooter>
    </DialogContent>
  )
}
