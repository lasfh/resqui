import { useState } from 'react'
import { Eye, EyeOff, Lock, LockOpen, Plus, Trash2 } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { VarInput } from '@/components/var-input'
import { Switch } from '@/components/ui/switch'
import { useTextos } from '@/i18n'
import type { KeyValue } from '@/lib/types'
import { cn } from '@/lib/utils'

interface KeyValueEditorProps {
  items: KeyValue[]
  onChange: (items: KeyValue[]) => void
  /** Rótulo da coluna das chaves; sem ele, "Chave" no idioma em vigor. */
  keyPlaceholder?: string
  /** Rótulo da coluna dos valores; sem ele, "Valor" no idioma em vigor. */
  valuePlaceholder?: string
  /** Texto exibido quando ainda não há nenhuma linha. */
  emptyHint?: string
  /** Oculta o interruptor de habilitar/desabilitar (ex.: variáveis). */
  hideToggle?: boolean
  /**
   * Sugere `{{variáveis}}` nos campos. Desligue onde elas não são resolvidas —
   * na resposta de um mock, por exemplo —, senão a sugestão promete uma
   * substituição que não acontece.
   */
  suggestVars?: boolean
  /**
   * Mostra a coluna "secreta", para listas de variáveis: a linha marcada tem o
   * valor mascarado, com um botão para revelá-lo só nesta tela. Desligado (o
   * padrão), a tabela é a de sempre — headers, query e formulários não têm
   * segredo por linha. Uma linha que já chegue marcada (um ambiente importado
   * do Postman) sai mascarada mesmo sem a coluna: só não dá para desmarcá-la.
   */
  secretColumn?: boolean
}

const CAMPO = 'h-8 border-0 font-mono text-xs shadow-none focus-visible:ring-1'

/** Tabela editável de pares chave/valor, usada em headers, query, form e variáveis. */
export function KeyValueEditor({
  items,
  onChange,
  keyPlaceholder: rotuloDaChave,
  valuePlaceholder: rotuloDoValor,
  emptyHint,
  hideToggle = false,
  suggestVars = true,
  secretColumn = false,
}: KeyValueEditorProps) {
  const t = useTextos()
  const tabela = t.requisicao.tabela
  // O padrão sai do dicionário na hora de desenhar, e não no valor padrão da
  // prop: assim ele acompanha a troca de idioma.
  const keyPlaceholder = rotuloDaChave ?? t.comum.campos.chave
  const valuePlaceholder = rotuloDoValor ?? t.comum.campos.valor
  // Linhas secretas que a pessoa pediu para ver. Fica só aqui, e não no
  // modelo: revelar é coisa desta tela, e reabrir a tela esconde de novo.
  const [reveladas, setReveladas] = useState<ReadonlySet<number>>(new Set())

  const update = (index: number, patch: Partial<KeyValue>) => {
    onChange(items.map((item, i) => (i === index ? { ...item, ...patch } : item)))
  }
  const remove = (index: number) => {
    onChange(items.filter((_, i) => i !== index))
    // As linhas abaixo sobem uma posição: o que estava revelado nelas não pode
    // passar para a vizinha.
    setReveladas(new Set())
  }
  const add = () => onChange([...items, { key: '', value: '', enabled: true }])

  const alternarSegredo = (index: number) => {
    const item = items[index]
    if (item.secret) {
      // Sem a marca, e não `secret: false`: o JSON do modelo só a escreve quando
      // ela vale.
      const { secret: _secret, ...aberto } = item
      onChange(items.map((it, i) => (i === index ? aberto : it)))
    } else {
      update(index, { secret: true })
    }
    setReveladas((r) => {
      const proxima = new Set(r)
      proxima.delete(index)
      return proxima
    })
  }

  const alternarRevelada = (index: number) =>
    setReveladas((r) => {
      const proxima = new Set(r)
      if (proxima.has(index)) proxima.delete(index)
      else proxima.add(index)
      return proxima
    })

  const colunas = secretColumn
    ? 'grid-cols-[auto_1fr_1.4fr_auto_auto]'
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
            <span className={cn('w-9', hideToggle && 'hidden')} />
            <span>{keyPlaceholder}</span>
            <span>{valuePlaceholder}</span>
            {secretColumn && (
              <span className="w-7 text-center" title={tabela.valorSecretoDica}>
                <Lock className="inline size-3" aria-label={tabela.secreta} />
              </span>
            )}
            <span className="w-7" />
          </div>
          {items.map((item, index) => {
            const mascarado = item.secret === true && !reveladas.has(index)
            const nome = item.key.trim() || tabela.linhaN(index + 1)
            return (
              <div
                key={index}
                className={cn(
                  'grid items-center gap-2 border-b px-2 py-1.5 last:border-b-0',
                  colunas,
                )}
              >
                <div className={cn('flex w-9 justify-center', hideToggle && 'hidden')}>
                  <Switch
                    checked={item.enabled}
                    onCheckedChange={(enabled) => update(index, { enabled })}
                    aria-label={item.enabled ? tabela.desativarLinha : tabela.ativarLinha}
                  />
                </div>
                <VarInput
                  suggest={suggestVars}
                  value={item.key}
                  onChange={(key) => update(index, { key })}
                  placeholder={keyPlaceholder}
                  aria-label={keyPlaceholder}
                  className={cn(CAMPO, !item.enabled && 'opacity-50')}
                />
                {item.secret ? (
                  <div className="flex min-w-0 items-center gap-1">
                    <VarInput
                      suggest={suggestVars}
                      type={mascarado ? 'password' : 'text'}
                      autoComplete="off"
                      value={item.value}
                      onChange={(value) => update(index, { value })}
                      placeholder={valuePlaceholder}
                      aria-label={tabela.rotuloSecreto(valuePlaceholder)}
                      className={cn(CAMPO, 'flex-1', !item.enabled && 'opacity-50')}
                    />
                    <Button
                      variant="ghost"
                      size="icon-xs"
                      onClick={() => alternarRevelada(index)}
                      aria-label={
                        mascarado
                          ? tabela.mostrarValorDe(nome)
                          : tabela.esconderValorDe(nome)
                      }
                      aria-pressed={!mascarado}
                      title={mascarado ? t.comum.acoes.mostrarValor : t.comum.acoes.ocultarValor}
                      className="text-muted-foreground shrink-0"
                    >
                      {mascarado ? <Eye /> : <EyeOff />}
                    </Button>
                  </div>
                ) : (
                  <VarInput
                    suggest={suggestVars}
                    value={item.value}
                    onChange={(value) => update(index, { value })}
                    placeholder={valuePlaceholder}
                    aria-label={valuePlaceholder}
                    className={cn(CAMPO, !item.enabled && 'opacity-50')}
                  />
                )}
                {secretColumn && (
                  <Button
                    variant="ghost"
                    size="icon-xs"
                    onClick={() => alternarSegredo(index)}
                    aria-label={
                      item.secret
                        ? tabela.deixarDeSerSecreta(nome)
                        : tabela.marcarComoSecreta(nome)
                    }
                    aria-pressed={item.secret === true}
                    title={
                      item.secret
                        ? tabela.secretaDica
                        : tabela.marcarComoSecretaDica
                    }
                    className={cn(item.secret ? 'text-foreground' : 'text-muted-foreground')}
                  >
                    {item.secret ? <Lock /> : <LockOpen />}
                  </Button>
                )}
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
