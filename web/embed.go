// Package web embute a página pública compilada (web/dist, gerada por cmd/buildweb) no binário.
// Assim o servidor é um único arquivo: roda igual na Vercel, no Cloud Run ou localmente.
package web

import "embed"

//go:embed all:dist
var Dist embed.FS
