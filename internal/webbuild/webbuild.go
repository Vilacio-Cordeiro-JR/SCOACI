// Comando buildweb: monta o front (web/dist) a partir dos MESMOS arquivos do Apps Script (web/src),
// sem alterar nenhum deles. Faz o que o HtmlService fazia em tempo de execução:
//
//   - <?!= include('X'); ?>      -> conteúdo de web/src/X.html
//   - <?!= ... usuariosLogin ... ?> -> [] (a lista passa a vir do servidor via listarNomesLogin)
//   - injeta o ScriptTransporte (google.script.run -> fetch) logo após <head>, e o manifest do PWA
//   - gera DUAS páginas:
//     web/dist/index.html                       PÚBLICA: captcha + login, SEM as telas internas (Views)
//     internal/view/paginas/gerado/app.html     PROTEGIDA: sistema completo, só sai do servidor com sessão
//   - copia web/public/* (manifest, ícones, service worker, offline.html)
//
// Qualquer scriptlet "<? ... ?>" que sobrar interrompe o build: nada de GAS vaza para produção.
//
//	go run ./cmd/buildweb
package webbuild

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
)

var (
	reInclude   = regexp.MustCompile(`<\?!=\s*include\(\s*'([A-Za-z0-9_]+)'\s*\)\s*;?\s*\?>`)
	reUsuarios  = regexp.MustCompile(`<\?!?=[^\n]*?usuariosLogin[^\n]*?\?>`)
	reScriptlet = regexp.MustCompile(`<\?[\s\S]*?\?>`)
	reHead      = regexp.MustCompile(`(?i)<head[^>]*>`)
	reView      = regexp.MustCompile(`<\?!=\s*include\(\s*'View[A-Za-z0-9_]*'\s*\)\s*;?\s*\?>`)
	// Scripts que só fazem sentido com as telas internas (ficam fora da página pública).
	reScriptApp = regexp.MustCompile(`<\?!=\s*include\(\s*'Script(Presence|Dashboard|Rearquivo|Desarquivo|Perdidos|Caixas|Mapa|Temporalidade|TTCasos|Usuarios|OS|Notificacoes|Manual|Conta)'\s*\)\s*;?\s*\?>`)
)

const cabecalhoPWA = `<title>SCOACI — Sistema de Controle Operacional de Arquivo Corrente e Intermediário</title>
  <meta name="description" content="Sistema de Controle Operacional de Arquivo Corrente e Intermediário — Prefeitura de Bertioga">
  <meta name="apple-mobile-web-app-title" content="SCOACI">
  <link rel="manifest" href="/manifest.webmanifest">
  <meta name="theme-color" content="#0B1730">
  <link rel="icon" type="image/svg+xml" href="/icones/favicon.svg">
  <link rel="icon" type="image/png" sizes="32x32" href="/icones/favicon-32.png">
  <link rel="apple-touch-icon" href="/icones/apple-touch-icon.png">`

// Opcoes de montagem de uma página.
type Opcoes struct {
	Transporte string   // script que substitui o google.script.run (vai no <head>)
	FimBody    []string // scripts injetados antes de </body> (portão, sessão, PWA)
	SemViews   bool     // página pública: remove as telas internas
}

// Montar resolve os includes recursivamente (máx. 5 níveis) e aplica as substituições.
func Montar(src fs.FS, entrada string, o Opcoes) ([]byte, error) {
	base, err := fs.ReadFile(src, entrada)
	if err != nil {
		return nil, err
	}
	if o.SemViews {
		base = reView.ReplaceAll(base, nil)
		base = reScriptApp.ReplaceAll(base, nil)
	}
	out, err := resolver(src, base, 0)
	if err != nil {
		return nil, err
	}
	out = reUsuarios.ReplaceAll(out, []byte("[]"))
	if resto := reScriptlet.Find(out); resto != nil {
		return nil, fmt.Errorf("scriptlet do Apps Script não convertido: %.80s", resto)
	}
	cabeca := cabecalhoPWA
	if o.Transporte != "" {
		t, err := os.ReadFile(o.Transporte)
		if err != nil {
			return nil, fmt.Errorf("transporte: %w", err)
		}
		cabeca += "\n" + string(t)
	}
	loc := reHead.FindIndex(out)
	if loc == nil {
		return nil, errors.New("Index.html sem <head>")
	}
	out = append(out[:loc[1]:loc[1]], append([]byte("\n  "+cabeca), out[loc[1]:]...)...)
	if len(o.FimBody) > 0 {
		var fim []byte
		for _, f := range o.FimBody {
			b, err := os.ReadFile(f)
			if err != nil {
				return nil, err
			}
			fim = append(append(fim, b...), '\n')
		}
		i := bytes.LastIndex(bytes.ToLower(out), []byte("</body>"))
		if i < 0 {
			return nil, errors.New("Index.html sem </body>")
		}
		out = append(out[:i:i], append(fim, out[i:]...)...)
	}
	return out, nil
}

func resolver(src fs.FS, html []byte, nivel int) ([]byte, error) {
	if nivel > 5 {
		return nil, errors.New("includes aninhados demais (ciclo?)")
	}
	var erro error
	out := reInclude.ReplaceAllFunc(html, func(m []byte) []byte {
		nome := string(reInclude.FindSubmatch(m)[1])
		parte, err := fs.ReadFile(src, nome+".html")
		if err != nil {
			erro = errors.Join(erro, fmt.Errorf("include('%s'): %w", nome, err))
			return m
		}
		parte, err = resolver(src, parte, nivel+1)
		if err != nil {
			erro = errors.Join(erro, err)
		}
		return bytes.TrimRight(parte, "\n")
	})
	return out, erro
}

// CopiarPasta copia arquivos estáticos (manifest, ícones, service worker).
func CopiarPasta(de, para string) (int, error) {
	if _, err := os.Stat(de); errors.Is(err, fs.ErrNotExist) {
		return 0, nil
	}
	n := 0
	err := filepath.WalkDir(de, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(de, p)
		alvo := filepath.Join(para, rel)
		if d.IsDir() {
			return os.MkdirAll(alvo, 0o755)
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		n++
		return os.WriteFile(alvo, b, 0o644)
	})
	return n, err
}
