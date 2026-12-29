package service

import "github.com/lasfh/resqui/internal/domain/i18n"

// ErrServiceLimit é devolvido ao criar o serviço que passaria do teto da
// coleção (MaxServicesPerCollection).
var ErrServiceLimit = i18n.Errorf("a coleção já tem o máximo de %d serviços", MaxServicesPerCollection)

// ErrServiceConflict é devolvido quando o nome ou o prefixo já é de outro
// serviço da coleção: o nome vai no X-Resqui-Mock e o prefixo decide quem
// atende, e nenhum dos dois pode ter dois donos.
var ErrServiceConflict = i18n.New("o nome ou o prefixo já é de outro serviço da coleção")
