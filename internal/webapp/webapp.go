// Package webapp serve a página pública compilada (web/dist): embutida no binário (Vercel/produção)
// ou lida do disco (WEB_DIR, imagem Docker e desenvolvimento).
package webapp

import (
	"io/fs"
	"net/http"
	"path"
	"strings"

	"scoaci/internal/platform/httpx"
)

// Registrar monta "/" servindo os arquivos de site. Caminhos sem extensão caem no index.html (SPA).
func Registrar(mux *http.ServeMux, site fs.FS) bool {
	if site == nil {
		return false
	}
	if st, err := fs.Stat(site, "index.html"); err != nil || st.IsDir() {
		return false
	}
	arquivos := http.FileServerFS(site)
	mux.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) {
		p := path.Clean("/" + r.URL.Path)
		if strings.HasPrefix(p, "/api/") {
			http.NotFound(w, r)
			return
		}
		if p == "/" || path.Ext(p) == "" {
			w.Header().Set("Cache-Control", "no-cache")
			httpx.CabecalhoHTML(w)
			http.ServeFileFS(w, r, site, "index.html")
			return
		}
		if p == "/sw.js" { // service worker sempre revalidado: novas versões (avisos no aparelho) chegam logo
			w.Header().Set("Cache-Control", "no-cache")
		} else {
			w.Header().Set("Cache-Control", "public, max-age=3600")
		}
		arquivos.ServeHTTP(w, r)
	})
	return true
}
