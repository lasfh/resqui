package shared

import "github.com/lasfh/resqui/internal/domain/i18n"

// ErrNotFound é devolvido quando a entidade pedida não existe.
var ErrNotFound = i18n.New("não encontrado")

// ErrCycle é devolvido ao tentar mover uma pasta para dentro dela mesma.
var ErrCycle = i18n.New("movimento criaria um ciclo na árvore")

// MaxFileBytes limita o arquivo aceito para envio (32 MiB). O corpo é montado
// na memória para poder informar Content-Length e mostrar o que foi enviado,
// então o limite é o que impede uma requisição de derrubar o processo.
const MaxFileBytes = 32 << 20

// ErrFileTooLarge é devolvido quando o arquivo passa de MaxFileBytes.
var ErrFileTooLarge = i18n.Errorf("o arquivo passa de %d MiB", MaxFileBytes>>20)

// ErrSourceConflict é a recusa de uma sincronização cujas chaves — a do
// arquivo e a que ele tinha antes de ser renomeado — já são de duas coleções
// diferentes: juntar as duas apagaria uma delas sem ninguém pedir.
var ErrSourceConflict = i18n.New("o arquivo e o nome anterior dele estão sincronizados com duas coleções diferentes")

// ErrSourceOperationUnreadable é a recusa de uma sincronização que apagaria
// uma requisição só porque a operação dela, que continua no documento, não se
// deixa ler nele (ver SyncInput.Unreadable). A coleção fica na última versão
// válida.
var ErrSourceOperationUnreadable = i18n.New("o documento traz uma operação sincronizada que não se lê")

// ErrSourceNotLinked é a recusa de uma sincronização que só atualiza
// (SyncInput.OnlyExisting) quando nenhuma coleção tem a chave do arquivo nem
// a anterior: a coleção foi apagada ou desvinculada, e quem sincroniza por
// conta própria não pode recriá-la.
var ErrSourceNotLinked = i18n.New("nenhuma coleção está sincronizada com este arquivo")
