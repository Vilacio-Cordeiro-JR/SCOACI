// Package web embute a página pública compilada (web/dist, gerada por cmd/buildweb) no binário.
// Assim o servidor é um único arquivo: roda igual na Vercel, no Cloud Run ou localmente.
package web

import "embed"

//go:embed all:dist
var Dist embed.FS

// TT: módulo Tabela de Temporalidade. tt/origem é sincronizado do repositório da tabela
// (scripts/sincronizar-temporalidade.sh); tt/ponte é a adaptação ao SCOACI (tema, sessão).
// Só é servido com sessão válida, em /app/temporalidade/.
//
//go:embed tt/origem tt/ponte
var TT embed.FS
