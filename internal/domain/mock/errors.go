package mock

import "github.com/lasfh/resqui/internal/domain/i18n"

// ErrMockConflict indica que outro mock da mesma coleção já usa o nome pedido,
// que precisa ser único para seleção determinística via X-Resqui-Mock.
var ErrMockConflict = i18n.New("já existe um mock com esse nome nesta coleção")
