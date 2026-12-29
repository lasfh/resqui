import type { CodeEditorError } from '@/components/code-editor-janela'
import { useTextos, type Textos } from '@/i18n'

interface ListaDeErrosProps {
  /** O id da lista, para o campo de texto apontá-la como descrição. */
  id: string
  erros: readonly CodeEditorError[]
  /** Leva o cursor ao lugar do erro. */
  onIr: (erro: CodeEditorError) => void
}

/** "linha 12, coluna 5" — por extenso, porque é o que um leitor de tela vai dizer. */
function onde(t: Textos, erro: CodeEditorError): string {
  return erro.column ? t.editor.erros.linhaEColuna(erro.line, erro.column) : t.editor.erros.linha(erro.line)
}

/**
 * Os erros do texto, por escrito, embaixo do editor.
 *
 * A marca na linha é só visual: fica numa camada que leitores de tela não
 * veem, e a mensagem como dica da calha não existe para quem não usa mouse.
 * Esta lista é a versão que todo mundo alcança — cada erro é um botão, que
 * leva o cursor ao lugar apontado.
 *
 * Um resumo sai numa região viva à parte. O contêiner dela existe mesmo sem
 * erro nenhum, porque um leitor de tela só anuncia a mudança de uma região que
 * já estava na página quando o texto chegou.
 */
export function ListaDeErros({ id, erros, onIr }: ListaDeErrosProps) {
  const t = useTextos()
  const resumo =
    erros.length === 0
      ? ''
      : erros.length === 1
        ? t.editor.erros.resumoDeUm(onde(t, erros[0]), erros[0].message)
        : t.editor.erros.resumoDeVarios(erros.length, onde(t, erros[0]), erros[0].message)

  return (
    <>
      <div role="status" className="sr-only">
        {resumo}
      </div>
      {erros.length > 0 && (
        <ul
          id={id}
          aria-label={t.editor.erros.rotuloDaLista}
          className="bg-destructive/5 max-h-28 shrink-0 overflow-y-auto border-t text-xs"
        >
          {erros.map((erro, i) => (
            <li key={i} className="border-b last:border-b-0">
              <button
                type="button"
                onClick={() => onIr(erro)}
                title={t.editor.erros.irParaOErro}
                className="hover:bg-destructive/10 focus-visible:bg-destructive/10 flex w-full items-baseline gap-2 px-3 py-1 text-left outline-none"
              >
                <span
                  aria-hidden
                  className="text-destructive shrink-0 font-mono font-medium tabular-nums"
                >
                  {erro.column ? `${erro.line}:${erro.column}` : erro.line}
                </span>
                <span className="sr-only">{onde(t, erro)}:</span>
                <span className="min-w-0 break-words">{erro.message}</span>
              </button>
            </li>
          ))}
        </ul>
      )}
    </>
  )
}
