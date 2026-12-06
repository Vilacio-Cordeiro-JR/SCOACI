// Package paginas embute as páginas montadas pelo cmd/buildweb que só podem sair com sessão (telas internas).
// A página pública (captcha + login) fica em web/dist e é servida pelo Firebase Hosting.
package paginas

import (
	"embed"
	"errors"
)

//go:embed gerado
var arquivos embed.FS

// App devolve o HTML das telas internas (gerado/app.html).
func App() ([]byte, error) {
	b, err := arquivos.ReadFile("gerado/app.html")
	if err != nil {
		return nil, errors.New("gerado/app.html ausente: rode go run ./cmd/buildweb")
	}
	return b, nil
}
