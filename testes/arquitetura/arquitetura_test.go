// Package arquitetura verifica, por análise estática, as regras do MVC e da migração.
// Falha o build se alguém colocar SQL em controller, HTTP em model, ou alterar o front original do GAS.
package arquitetura

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

const raiz = "../.."

type arquivo struct {
	caminho string
	pacote  string // ex.: internal/model/perdidos
	imports []string
	ast     *ast.File
}

func arquivosGo(t *testing.T) []arquivo {
	t.Helper()
	var out []arquivo
	fset := token.NewFileSet()
	err := filepath.WalkDir(filepath.Join(raiz, "internal"), func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") {
			return err
		}
		f, err := parser.ParseFile(fset, p, nil, 0)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(raiz, filepath.Dir(p))
		a := arquivo{caminho: p, pacote: filepath.ToSlash(rel), ast: f}
		for _, im := range f.Imports {
			a.imports = append(a.imports, strings.Trim(im.Path.Value, `"`))
		}
		out = append(out, a)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// Regras de dependência entre camadas (MVC).
func TestCamadasMVC(t *testing.T) {
	proibidos := map[string][]string{
		"internal/model/":     {"scoaci/internal/controller", "scoaci/internal/view", "scoaci/internal/rpc", "scoaci/internal/platform/httpx", "scoaci/internal/aplicacao", "scoaci/internal/webapp"},
		"internal/view":       {"scoaci/internal/controller", "scoaci/internal/rpc", "scoaci/internal/platform/database", "database/sql", "scoaci/internal/aplicacao"},
		"internal/controller": {"scoaci/internal/platform/database", "scoaci/internal/aplicacao"},
		"internal/platform/":  {"scoaci/internal/controller", "scoaci/internal/view", "scoaci/internal/rpc", "scoaci/internal/aplicacao"},
		"internal/rpc":        {"scoaci/internal/controller", "scoaci/internal/view", "scoaci/internal/platform/database"},
	}
	for _, a := range arquivosGo(t) {
		for prefixo, lista := range proibidos {
			if !strings.HasPrefix(a.pacote+"/", prefixo) && a.pacote != strings.TrimSuffix(prefixo, "/") {
				continue
			}
			for _, im := range a.imports {
				for _, p := range lista {
					if im == p || strings.HasPrefix(im, p+"/") {
						t.Errorf("%s (%s) não pode importar %s", a.caminho, prefixo, im)
					}
				}
			}
		}
		// plataforma e rpc só conhecem do model o pacote de erros
		if strings.HasPrefix(a.pacote, "internal/platform") || a.pacote == "internal/rpc" {
			for _, im := range a.imports {
				if strings.HasPrefix(im, "scoaci/internal/model/") && im != "scoaci/internal/model/erros" {
					t.Errorf("%s não pode depender do domínio (%s)", a.caminho, im)
				}
			}
		}
	}
}

var reSQL = regexp.MustCompile(`(?i)\b(SELECT\s+.+\s+FROM|INSERT\s+INTO|UPDATE\s+\w+\s+SET|DELETE\s+FROM)\b`)

// Controller não fala com o banco: sem SQL e sem chamadas Query/Exec.
func TestControllerSemSQL(t *testing.T) {
	for _, a := range arquivosGo(t) {
		if a.pacote != "internal/controller" {
			continue
		}
		ast.Inspect(a.ast, func(n ast.Node) bool {
			switch x := n.(type) {
			case *ast.BasicLit:
				if x.Kind == token.STRING && reSQL.MatchString(x.Value) {
					t.Errorf("%s: SQL no controller: %.60s", a.caminho, x.Value)
				}
			case *ast.SelectorExpr:
				switch x.Sel.Name {
				case "QueryContext", "ExecContext", "QueryRowContext", "BeginTx", "Begin", "Prepare", "PrepareContext":
					t.Errorf("%s: acesso direto ao banco no controller (%s)", a.caminho, x.Sel.Name)
				}
			}
			return true
		})
	}
}

// View é pura: nada de SQL.
func TestViewSemSQL(t *testing.T) {
	for _, a := range arquivosGo(t) {
		if !strings.HasPrefix(a.pacote, "internal/view") {
			continue
		}
		ast.Inspect(a.ast, func(n ast.Node) bool {
			if x, ok := n.(*ast.BasicLit); ok && x.Kind == token.STRING && reSQL.MatchString(x.Value) {
				t.Errorf("%s: SQL na view", a.caminho)
			}
			return true
		})
	}
}

// Todo model de domínio tem testes.
func TestModelsTemTestes(t *testing.T) {
	for _, dom := range []string{"acesso", "pendencias", "perdidos", "ordens", "notificacoes", "whatsapp", "seguranca"} {
		achou, _ := filepath.Glob(filepath.Join(raiz, "internal/model", dom, "*_test.go"))
		if len(achou) == 0 {
			t.Errorf("model %s sem testes", dom)
		}
	}
}

// Consultas sempre parametrizadas: nada de montar SQL concatenando valores (fmt.Sprintf/+ em string com SQL).
func TestSemSQLConcatenado(t *testing.T) {
	for _, a := range arquivosGo(t) {
		if !strings.HasPrefix(a.pacote, "internal/model") {
			continue
		}
		ast.Inspect(a.ast, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok || (sel.Sel.Name != "QueryContext" && sel.Sel.Name != "ExecContext" && sel.Sel.Name != "QueryRowContext") || len(call.Args) < 2 {
				return true
			}
			if c, ok := call.Args[1].(*ast.CallExpr); ok {
				if s, ok := c.Fun.(*ast.SelectorExpr); ok && s.Sel.Name == "Sprintf" {
					t.Errorf("%s: SQL montado com Sprintf", a.caminho)
				}
			}
			return true
		})
	}
}

// O front original do Apps Script (web/src) não pode ser alterado: aparência e funcionamento idênticos.
func TestFrontOriginalIntocado(t *testing.T) {
	f, err := os.Open("testdata/gas_front.sha256")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	n := 0
	for sc.Scan() {
		campos := strings.Fields(sc.Text())
		b, err := os.ReadFile(filepath.Join(raiz, "web/src", campos[1]))
		if err != nil {
			t.Errorf("arquivo do front original ausente: %s", campos[1])
			continue
		}
		s := sha256.Sum256(b)
		if hex.EncodeToString(s[:]) != campos[0] {
			t.Errorf("web/src/%s foi alterado: mudanças no front devem ir para web/transporte (injeção) ou ser aprovadas e o manifesto atualizado", campos[1])
		}
		n++
	}
	if n < 15 {
		t.Fatalf("manifesto incompleto: %d arquivos", n)
	}
}

// main.go só compõe: a lógica fica em internal/.
func TestMainSoCompoe(t *testing.T) {
	b, _ := os.ReadFile(filepath.Join(raiz, "cmd/server/main.go"))
	if reSQL.Match(b) || strings.Contains(string(b), "RegistrarRota(") {
		t.Fatal("cmd/server/main.go deve apenas montar a aplicação (internal/aplicacao)")
	}
}
