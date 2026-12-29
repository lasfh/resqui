import { useState } from 'react'
import { AuthEditor } from '@/components/auth-editor'
import { KeyValueEditor } from '@/components/key-value-editor'
import { Section } from '@/components/settings/section'
import { Textarea } from '@/components/ui/textarea'
import { useWorkspace } from '@/hooks/use-workspace'
import { reportError } from '@/hooks/workspace/feedback'
import { useTextos } from '@/i18n'
import { api } from '@/lib/api'
import { colecaoSomenteLeitura, type Auth, type Collection } from '@/lib/types'

/**
 * Aba "Coleção": descrição, variáveis, headers e autenticação padrão da coleção
 * ativa. Trabalha sobre um rascunho local, e o registro das abas a remonta ao
 * trocar de coleção para o rascunho não sobreviver à troca.
 *
 * Numa coleção sincronizada com um arquivo, descrição e autenticação vêm dele
 * e ficam desligadas (o servidor recusa mudá-las); variáveis e headers são da
 * pessoa e continuam.
 */
export function CollectionSettings() {
  const ws = useWorkspace()
  const t = useTextos()
  const [draft, setDraft] = useState<Collection | null>(ws.activeCollection)

  if (!draft) {
    return <p className="text-muted-foreground py-8 text-center text-sm">{t.configuracoes.nenhumaColecao}</p>
  }
  const somenteLeitura = colecaoSomenteLeitura(ws.activeCollection)
  const doArquivo = somenteLeitura ? t.nucleo.sincronizada.acaoBloqueada : undefined

  const save = async (patch: Partial<Collection>) => {
    setDraft({ ...draft, ...patch })
    try {
      // Só o campo editado: o PUT mescla, e o rascunho desta aba é a coleção
      // de quando ela abriu. Mandá-lo inteiro desfaria o que mudou desde então
      // — os scripts gravados ao sair da aba Scripts, as opções da aba
      // Execução, a variável que um script ou o balão gravou.
      await api.collections.update(draft.id, patch)
      await ws.reloadCollections()
    } catch (err) {
      reportError(err, t.configuracoes.colecao.erroAoSalvar)
    }
  }

  return (
    <div className="flex flex-col gap-6">
      <Section title={t.comum.campos.descricao} hint={doArquivo}>
        <Textarea
          value={draft.description ?? ''}
          disabled={somenteLeitura}
          // Gravada ao sair do campo, e não a cada tecla: é texto corrido, e
          // uma escrita por caractere mandaria a coleção inteira de volta
          // dezenas de vezes enquanto se digita um parágrafo.
          onChange={(e) => setDraft({ ...draft, description: e.target.value })}
          onBlur={(e) => {
            if (e.target.value !== (ws.activeCollection?.description ?? '')) {
              void save({ description: e.target.value })
            }
          }}
          placeholder={t.configuracoes.colecao.descricaoPlaceholder}
          className="min-h-28 font-mono text-xs leading-relaxed"
        />
      </Section>

      <Section title={t.configuracoes.colecao.variaveis} hint={t.configuracoes.colecao.variaveisDica}>
        <KeyValueEditor
          items={draft.variables ?? []}
          onChange={(variables) => void save({ variables })}
          keyPlaceholder={t.comum.campos.nome}
          emptyHint={t.configuracoes.colecao.variaveisVazio}
          // O valor de uma variável pode citar outra — a execução resolve até
          // 19 passadas, como o Postman —, mas o balão de sugestão gravaria uma
          // variável nova no ambiente ativo, e não nesta lista. Por isso não há
          // sugestão aqui; o realce e a prévia continuam mostrando o aninhamento.
          suggestVars={false}
          secretColumn
        />
      </Section>

      <Section title={t.configuracoes.colecao.headers} hint={t.configuracoes.colecao.headersDica}>
        <KeyValueEditor
          items={draft.headers ?? []}
          onChange={(headers) => void save({ headers })}
          keyPlaceholder={t.configuracoes.colecao.header}
          emptyHint={t.configuracoes.colecao.headersVazio}
        />
      </Section>

      <Section title={t.configuracoes.colecao.auth} hint={doArquivo ?? t.configuracoes.colecao.authDica}>
        {/* Numa coleção sincronizada, a configuração da auth é do arquivo e
            fica desligada; o token do OAuth 2.0 é da pessoa e continua ao
            alcance — é aqui que uma requisição que herda a auth o obtém. */}
        <AuthEditor
          auth={draft.auth ?? ({ type: 'none' } as Auth)}
          onChange={(auth) => void save({ auth })}
          allowInherit={false}
          // O OAuth 2.0 da coleção resolve variáveis e guarda o token no
          // contexto dela, como numa execução.
          collectionId={draft.id}
          environmentId={ws.activeEnvironmentId ?? undefined}
          // O diálogo abre por cima do editor da requisição, que pode estar na
          // seção Auth: sem prefixo próprio os dois formulários teriam os
          // mesmos ids.
          idPrefix="colecao-auth"
          somenteLeitura={somenteLeitura}
        />
      </Section>
    </div>
  )
}
