// Package migrations embute os arquivos SQL do goose no binário: o deploy não depende de arquivos soltos.
package migrations

import "embed"

//go:embed *.sql
var FS embed.FS
