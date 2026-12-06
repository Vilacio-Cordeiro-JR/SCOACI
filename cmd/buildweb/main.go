// Comando buildweb: monta o front a partir dos arquivos originais do Apps Script (ver internal/webbuild).
//
//	go run ./cmd/buildweb
package main

import (
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"

	"scoaci/internal/webbuild"
)

func main() {
	src := flag.String("src", "web/src", "pasta com os arquivos originais do front (GAS)")
	extras := flag.String("extras", "web/transporte", "scripts do novo back-end (transporte, portão, sessão, PWA)")
	public := flag.String("public", "web/public", "arquivos estáticos copiados como estão")
	dist := flag.String("dist", "web/dist", "saída pública")
	app := flag.String("app", "internal/view/paginas/gerado/app.html", "saída protegida (embutida no binário)")
	flag.Parse()

	x := func(n string) string { return filepath.Join(*extras, n) }
	publica, err := webbuild.Montar(os.DirFS(*src), "Index.html", webbuild.Opcoes{Transporte: x("ScriptTransporte.html"),
		FimBody: []string{x("ScriptPortao.html"), x("ScriptPWA.html")}, SemViews: true})
	if err != nil {
		log.Fatalf("buildweb (pública): %v", err)
	}
	protegida, err := webbuild.Montar(os.DirFS(*src), "Index.html", webbuild.Opcoes{Transporte: x("ScriptTransporte.html"),
		FimBody: []string{x("ScriptSessao.html"), x("ScriptPWA.html")}})
	if err != nil {
		log.Fatalf("buildweb (app): %v", err)
	}
	if err := os.RemoveAll(*dist); err != nil {
		log.Fatal(err)
	}
	for _, d := range []string{*dist, filepath.Dir(*app)} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			log.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(*dist, "index.html"), publica, 0o644); err != nil {
		log.Fatal(err)
	}
	if err := os.WriteFile(*app, protegida, 0o644); err != nil {
		log.Fatal(err)
	}
	n, err := webbuild.CopiarPasta(*public, *dist)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Printf("buildweb: %s/index.html (%d KB, pública) + %s (%d KB, protegida) + %d estático(s)\n",
		*dist, len(publica)/1024, *app, len(protegida)/1024, n)
}
