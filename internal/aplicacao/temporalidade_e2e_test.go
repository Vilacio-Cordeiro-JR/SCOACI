package aplicacao_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	"scoaci/internal/platform/llm"
)

// Provedor falso compatível com a API de chat: devolve JSON no modo pesquisa e texto no chat.
func provedorFalso(t *testing.T, recebidos *[]map[string]any) *httptest.Server {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer chave-de-teste" {
			w.WriteHeader(401)
			return
		}
		var corpo map[string]any
		_ = json.NewDecoder(r.Body).Decode(&corpo)
		*recebidos = append(*recebidos, corpo)
		conteudo := "Use 001.01.01.001."
		if _, ok := corpo["response_format"]; ok {
			conteudo = `{"termos":["empenho"]}`
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]string{"content": conteudo}}}})
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestTemporalidadeSoComSessao(t *testing.T) {
	a := novoAmbiente(t)
	c := a.cliente()
	if resp, _ := c.req("GET", "/app/temporalidade/", nil, nil); resp.StatusCode != http.StatusFound {
		t.Fatalf("página sem sessão deve redirecionar: %d", resp.StatusCode)
	}
	if resp, _ := c.req("GET", "/app/temporalidade/app.js", nil, nil); resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("arquivo sem cookie: %d", resp.StatusCode)
	}
	if resp, _ := c.req("POST", "/app/temporalidade/agente", map[string]any{"modo": "pesquisa", "consulta": "x"}, nil); resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("assistente sem sessão: %d", resp.StatusCode)
	}

	c.entrar("Administrador", "1234")
	resp, b := c.req("GET", "/app/temporalidade/", nil, nil)
	if resp.StatusCode != 200 || !regexp.MustCompile(`src="_scoaci/scoaci\.js\?v=[0-9a-f]{8}"`).Match(b) ||
		!regexp.MustCompile(`src="app\.js\?v=[0-9a-f]{8}"`).Match(b) || !strings.Contains(string(b), "SCOACI · ") {
		t.Fatalf("página com sessão: %d", resp.StatusCode)
	}
	if csp := resp.Header.Get("Content-Security-Policy"); !strings.Contains(csp, "script-src 'self';") || !strings.Contains(csp, "frame-ancestors 'self'") {
		t.Fatalf("CSP da tabela: %q", csp)
	}
	for _, f := range []string{"app.js", "search.js", "plano.js", "style.css", "_scoaci/scoaci.js", "_scoaci/scoaci.css"} {
		if resp, _ := c.req("GET", "/app/temporalidade/"+f, nil, nil); resp.StatusCode != 200 {
			t.Fatalf("%s: %d", f, resp.StatusCode)
		}
	}
	// JSON grande: ETag + revalidação 304 + gzip.
	arvore := "/app/temporalidade/arvore_temporalidade.json"
	if _, b := c.req("GET", "/app/temporalidade/app.js", nil, nil); strings.Contains(string(b), "'data/arvore_temporalidade.json'") {
		arvore = "/app/temporalidade/data/arvore_temporalidade.json"
	}
	resp, b = c.req("GET", arvore, nil, map[string]string{"Accept-Encoding": "gzip"})
	if resp.StatusCode != 200 || resp.Header.Get("Content-Encoding") != "gzip" || resp.Header.Get("ETag") == "" {
		t.Fatalf("árvore: %d enc=%q etag=%q", resp.StatusCode, resp.Header.Get("Content-Encoding"), resp.Header.Get("ETag"))
	}
	if len(b) > 600<<10 {
		t.Fatalf("árvore deveria vir comprimida: %d bytes", len(b))
	}
	if cc := resp.Header.Get("Cache-Control"); cc != "private, no-cache" {
		t.Fatalf("arquivos devem revalidar sempre: %q", cc)
	}
	if r2, _ := c.req("GET", arvore, nil, map[string]string{"If-None-Match": resp.Header.Get("ETag")}); r2.StatusCode != http.StatusNotModified {
		t.Fatalf("revalidação: %d", r2.StatusCode)
	}
	for _, f := range []string{"agent/prompts.json", "ORIGEM.txt", "../embed.go", "_scoaci/../../src/Index.html"} {
		if resp, _ := c.req("GET", "/app/temporalidade/"+f, nil, nil); resp.StatusCode == 200 {
			t.Fatalf("%s não pode ser servido", f)
		}
	}
	// Sem chave: assistente desligado.
	_, b = c.req("GET", "/app/temporalidade/agente", nil, nil)
	if !strings.Contains(string(b), `"ativo":false`) {
		t.Fatalf("estado sem chave: %s", b)
	}
}

func TestTemporalidadeAssistente(t *testing.T) {
	a := novoAmbiente(t)
	var recebidos []map[string]any
	prov := provedorFalso(t, &recebidos)
	a.app.LLM = &llm.Cliente{URL: prov.URL, Chave: "chave-de-teste", Modelo: "modelo-a"}
	a.app.ConfigurarTemporalidade(3)
	c := a.cliente()
	c.entrar("Administrador", "1234")

	_, b := c.req("GET", "/app/temporalidade/agente", nil, nil)
	if !strings.Contains(string(b), `"ativo":true`) {
		t.Fatalf("estado com chave: %s", b)
	}
	if strings.Contains(string(b), "chave-de-teste") {
		t.Fatal("a chave nunca vai ao navegador")
	}

	resp, b := c.req("POST", "/app/temporalidade/agente", map[string]any{"modo": "pesquisa", "consulta": "nota de empenho", "candidatas": []string{"001 | Nota"}}, nil)
	if resp.StatusCode != 200 || !strings.Contains(string(b), `"json":{"termos":["empenho"]}`) {
		t.Fatalf("pesquisa: %d %s", resp.StatusCode, b)
	}
	resp, b = c.req("POST", "/app/temporalidade/agente", map[string]any{"mensagens": []map[string]string{{"role": "user", "content": "onde classifico um contrato?"}}}, nil)
	if resp.StatusCode != 200 || !strings.Contains(string(b), `"texto":"Use 001.01.01.001."`) {
		t.Fatalf("chat: %d %s", resp.StatusCode, b)
	}
	if len(recebidos) != 2 || recebidos[0]["model"] != "modelo-a" {
		t.Fatalf("provedor recebeu: %v", recebidos)
	}

	// CSRF: outra origem ou corpo que não é JSON.
	if resp, _ := c.req("POST", "/app/temporalidade/agente", map[string]any{"modo": "pesquisa", "consulta": "x"}, map[string]string{"Origin": "https://malicioso.example"}); resp.StatusCode != http.StatusForbidden {
		t.Fatalf("outra origem: %d", resp.StatusCode)
	}
	if resp, _ := c.req("POST", "/app/temporalidade/agente", map[string]any{"modo": "pesquisa", "consulta": "x"}, map[string]string{"Content-Type": "text/plain"}); resp.StatusCode != http.StatusForbidden {
		t.Fatalf("corpo text/plain: %d", resp.StatusCode)
	}
	// Pedido inválido não gasta o provedor.
	if resp, _ := c.req("POST", "/app/temporalidade/agente", map[string]any{"modo": "pesquisa", "consulta": " "}, nil); resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("pedido vazio: %d", resp.StatusCode)
	}
	// Limite por usuário (3 por hora; o pedido inválido também conta).
	resp, b = c.req("POST", "/app/temporalidade/agente", map[string]any{"modo": "pesquisa", "consulta": "x"}, nil)
	if resp.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("limite: %d %s", resp.StatusCode, b)
	}
}
