// Package assets carrega o frontend compilado embutido no binário.
package assets

import (
	"embed"
	"io/fs"
)

// O diretório dist é preenchido por `npm run build` em web/. O .gitkeep
// existe apenas para que este embed compile antes do primeiro build.
//
//go:embed all:dist
var embedded embed.FS

// Dist devolve o sistema de arquivos do frontend compilado.
// O segundo retorno é falso quando o binário foi compilado sem um build do
// frontend — nesse caso apenas a API é servida e o Vite cuida da interface.
func Dist() (fs.FS, bool) {
	sub, err := fs.Sub(embedded, "dist")
	if err != nil {
		return nil, false
	}
	if _, err := fs.Stat(sub, "index.html"); err != nil {
		return nil, false
	}
	return sub, true
}
