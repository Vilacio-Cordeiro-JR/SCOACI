package webbuild

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"testing/fstest"
)

func TestMontarResolveIncludesETransporte(t *testing.T) {
	src := fstest.MapFS{
		"Index.html": {Data: []byte("<html><head>\n<script>const USUARIOS_LOGIN = <?!= (typeof usuariosLogin !== 'undefined' && usuariosLogin) ? usuariosLogin : '[]' ?>;</script>\n<?!= include('Style'); ?>\n</head><body><?!= include('View'); ?></body></html>")},
		"Style.html": {Data: []byte("<style>.a{}</style>\n")},
		"View.html":  {Data: []byte("<section><?!= include('Parte'); ?></section>")},
		"Parte.html": {Data: []byte("<p>oi</p>")},
	}
	tr := filepath.Join(t.TempDir(), "t.html")
	if err := os.WriteFile(tr, []byte("<script>/*TRANSPORTE*/</script>"), 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := Montar(src, "Index.html", Opcoes{Transporte: tr})
	if err != nil {
		t.Fatal(err)
	}
	s := string(out)
	for _, esperado := range []string{"<style>.a{}</style>", "<section><p>oi</p></section>", "const USUARIOS_LOGIN = [];", "<script>/*TRANSPORTE*/</script>", `rel="manifest"`} {
		if !strings.Contains(s, esperado) {
			t.Errorf("faltou %q em:\n%s", esperado, s)
		}
	}
	if strings.Contains(s, "<?") {
		t.Error("sobrou scriptlet")
	}
}

func TestIncludeInexistenteFalha(t *testing.T) {
	src := fstest.MapFS{"Index.html": {Data: []byte("<head></head><?!= include('Nada'); ?>")}}
	if _, err := Montar(src, "Index.html", Opcoes{}); err == nil {
		t.Fatal("esperava erro de include inexistente")
	}
}

func TestScriptletDesconhecidoFalha(t *testing.T) {
	src := fstest.MapFS{"Index.html": {Data: []byte("<head></head><?= algoDoGas ?>")}}
	if _, err := Montar(src, "Index.html", Opcoes{}); err == nil {
		t.Fatal("esperava erro: scriptlet GAS não pode ir para produção")
	}
}

// Garante que o front REAL do projeto monta sem sobras de GAS, e que a página PÚBLICA não leva as telas internas.
func TestFrontRealDoProjeto(t *testing.T) {
	raiz := filepath.Join("..", "..", "web")
	x := func(n string) string { return filepath.Join(raiz, "transporte", n) }
	src := os.DirFS(filepath.Join(raiz, "src"))
	app, err := Montar(src, "Index.html", Opcoes{Transporte: x("ScriptTransporte.html"), FimBody: []string{x("ScriptSessao.html")}})
	if err != nil {
		t.Fatal(err)
	}
	pub, err := Montar(src, "Index.html", Opcoes{Transporte: x("ScriptTransporte.html"), FimBody: []string{x("ScriptPortao.html")}, SemViews: true})
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{`id="telaLogin"`, `id="modalPadrao"`, `id="view-dashboard"`, `id="view-os"`, "window.google.script.run = construtor", "const Auth", "location.replace('/')"} {
		if !strings.Contains(string(app), id) {
			t.Errorf("app.html sem %s", id)
		}
	}
	for _, proibido := range []string{`id="view-dashboard"`, `id="view-usuarios"`, `id="view-os"`, `id="view-perdidos"`} {
		if strings.Contains(string(pub), proibido) {
			t.Errorf("SEGURANÇA: página pública contém tela interna %s", proibido)
		}
	}
	if !strings.Contains(string(pub), `id="portaoSeguranca"`) || !strings.Contains(string(pub), `id="telaLogin"`) {
		t.Error("página pública sem captcha ou sem login")
	}
	if strings.Index(string(pub), `id="portaoSeguranca"`) < strings.Index(string(pub), "const Auth") {
		t.Error("o script do portão precisa vir depois do ScriptCore (usa o Auth)")
	}
}

var reID = regexp.MustCompile(`\bid="([^"$]+)"`)

// PARIDADE VISUAL ESTRUTURAL: a página protegida tem TODOS os elementos (ids) do front original do GAS.
func TestAppTemTodosOsElementosDoGAS(t *testing.T) {
	raiz := filepath.Join("..", "..", "web")
	src := os.DirFS(filepath.Join(raiz, "src"))
	original, err := Montar(src, "Index.html", Opcoes{})
	if err != nil {
		t.Fatal(err)
	}
	app, err := Montar(src, "Index.html", Opcoes{Transporte: filepath.Join(raiz, "transporte", "ScriptTransporte.html"),
		FimBody: []string{filepath.Join(raiz, "transporte", "ScriptSessao.html")}})
	if err != nil {
		t.Fatal(err)
	}
	ids := map[string]bool{}
	for _, m := range reID.FindAllStringSubmatch(string(app), -1) {
		ids[m[1]] = true
	}
	total := 0
	for _, m := range reID.FindAllStringSubmatch(string(original), -1) {
		total++
		if !ids[m[1]] {
			t.Errorf("elemento do GAS ausente na versão nova: #%s", m[1])
		}
	}
	if total < 100 {
		t.Fatalf("poucos elementos no original (%d): teste mal configurado", total)
	}
}
