package llm

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// provedor falso: responde conforme a função; guarda os corpos recebidos.
type falso struct {
	srv     *httptest.Server
	mu      sync.Mutex
	pedidos []map[string]any
}

func novoFalso(t *testing.T, resp func(modelo string, n int) (int, string)) *falso {
	f := &falso{}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var c map[string]any
		_ = json.NewDecoder(r.Body).Decode(&c)
		f.mu.Lock()
		f.pedidos = append(f.pedidos, c)
		n := len(f.pedidos)
		f.mu.Unlock()
		st, corpo := resp(c["model"].(string), n)
		w.WriteHeader(st)
		_, _ = w.Write([]byte(corpo))
	}))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *falso) total() int { f.mu.Lock(); defer f.mu.Unlock(); return len(f.pedidos) }

func ok(txt string) string {
	b, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"message": map[string]string{"content": txt}}},
		"usage": map[string]int{"total_tokens": 42}})
	return string(b)
}

const erroDia = `{"error":{"code":429,"status":"RESOURCE_EXHAUSTED","details":[{"violations":[{"quotaId":"GenerateRequestsPerDayPerProjectPerModel-FreeTier"}]}]}}`
const erroMinuto = `{"error":{"code":429,"status":"RESOURCE_EXHAUSTED","details":[{"violations":[{"quotaId":"GenerateRequestsPerMinutePerProjectPerModel-FreeTier"}]},{"retryDelay":"12s"}]}}`

func cadeia(gem, groq *falso) (*Cadeia, *Cota) {
	cota := NovaCota(LimitesGemini)
	return &Cadeia{Provedores: []*Cliente{
		{Nome: "gemini", URL: gem.srv.URL, Chave: "g", Modelo: "gemini-3.8-flash", Reserva: "gemini-3.5-flash-lite",
			Raciocinio: "off", RaciocinioMinimo: "low", Cota: cota},
		{Nome: "groq", URL: groq.srv.URL, Chave: "q", Modelo: "openai/gpt-oss-20b"},
	}}, cota
}

var msgs = []Mensagem{{Role: "user", Content: "oi"}}

func TestGeminiPrincipal(t *testing.T) {
	gem := novoFalso(t, func(m string, _ int) (int, string) { return 200, ok("do " + m) })
	groq := novoFalso(t, func(string, int) (int, string) { return 200, ok("da groq") })
	c, _ := cadeia(gem, groq)
	txt, modelo, err := c.Completar(context.Background(), msgs, false)
	if err != nil || txt != "do gemini-3.8-flash" || modelo != "gemini-3.8-flash" || groq.total() != 0 {
		t.Fatalf("%q %q %v groq=%d", txt, modelo, err, groq.total())
	}
	if gem.pedidos[0]["reasoning_effort"] != "low" {
		t.Fatalf("Gemini 3 não aceita desligar o raciocínio; mínimo low: %v", gem.pedidos[0]["reasoning_effort"])
	}
}

// 429 diário: o modelo fica esgotado até a virada e os próximos pedidos nem chamam o Google por ele.
func TestCotaDiariaPulaSemEsperar(t *testing.T) {
	gem := novoFalso(t, func(m string, _ int) (int, string) { return 429, erroDia })
	groq := novoFalso(t, func(string, int) (int, string) { return 200, ok("da groq") })
	c, cota := cadeia(gem, groq)
	inicio := time.Now()
	txt, modelo, err := c.Completar(context.Background(), msgs, false)
	if err != nil || txt != "da groq" || modelo != "openai/gpt-oss-20b" {
		t.Fatalf("reserva: %q %q %v", txt, modelo, err)
	}
	if gem.total() != 2 { // flash e flash-lite, um pedido cada
		t.Fatalf("pedidos ao Gemini: %d", gem.total())
	}
	if _, _, err := c.Completar(context.Background(), msgs, false); err != nil || gem.total() != 2 {
		t.Fatalf("modelo esgotado não pode ser chamado de novo hoje: %d %v", gem.total(), err)
	}
	if time.Since(inicio) > 2*time.Second {
		t.Fatal("a cadeia não pode esperar")
	}
	// Virou o dia no Pacífico: a conta zera sozinha.
	cota.Agora = func() time.Time { return time.Now().Add(25 * time.Hour) }
	if cota.Livre("gemini-3.8-flash") != "" {
		t.Fatal("cota deveria renovar no dia seguinte")
	}
}

// 429 por minuto: só este pedido vai para a reserva; o modelo não fica marcado.
func TestLimitePorMinuto(t *testing.T) {
	gem := novoFalso(t, func(m string, _ int) (int, string) {
		if m == "gemini-3.8-flash" {
			return 429, erroMinuto
		}
		return 200, ok("do lite")
	})
	groq := novoFalso(t, func(string, int) (int, string) { return 200, ok("da groq") })
	c, cota := cadeia(gem, groq)
	txt, modelo, err := c.Completar(context.Background(), msgs, false)
	if err != nil || modelo != "gemini-3.5-flash-lite" || txt != "do lite" {
		t.Fatalf("%q %q %v", txt, modelo, err)
	}
	if cota.Livre("gemini-3.8-flash") != "" {
		t.Fatal("429 do minuto não esgota o dia")
	}
}

// A conta local freia antes do erro: 5 por minuto no flash.
func TestCotaLocalPorMinuto(t *testing.T) {
	agora := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	c := NovaCota(LimitesGemini)
	c.Agora = func() time.Time { return agora }
	for i := 0; i < 5; i++ {
		if m := c.Livre("gemini-3.8-flash"); m != "" {
			t.Fatalf("pedido %d: %s", i, m)
		}
		c.Registrar("gemini-3.8-flash", 10)
	}
	if m := c.Livre("gemini-3.8-flash"); !strings.Contains(m, "minuto") {
		t.Fatalf("sexto pedido no mesmo minuto: %q", m)
	}
	if c.Livre("gemini-3.5-flash-lite") != "" {
		t.Fatal("cada modelo tem a sua cota")
	}
	agora = agora.Add(61 * time.Second)
	if m := c.Livre("gemini-3.8-flash"); m != "" {
		t.Fatalf("passado o minuto: %s", m)
	}
	for i := 0; i < 20; i++ {
		c.Registrar("gemini-3.8-flash", 1)
		agora = agora.Add(time.Minute)
	}
	if m := c.Livre("gemini-3.8-flash"); !strings.Contains(m, "dia") {
		t.Fatalf("20 por dia no flash: %q", m)
	}
}

// Chave recusada, JSON quebrado ou resposta vazia no Gemini: a Groq assume o mesmo pedido.
func TestErrosDoGeminiVaoParaGroq(t *testing.T) {
	for nome, r := range map[string]func(string, int) (int, string){
		"chave recusada": func(string, int) (int, string) { return 403, `{"error":"x"}` },
		"json quebrado":  func(string, int) (int, string) { return 200, ok("não é json") },
		"resposta vazia": func(string, int) (int, string) { return 200, ok("...") },
		"erro 500":       func(string, int) (int, string) { return 503, `{}` },
	} {
		gem := novoFalso(t, r)
		groq := novoFalso(t, func(string, int) (int, string) { return 200, ok(`{"termos":["x"]}`) })
		c, _ := cadeia(gem, groq)
		txt, modelo, err := c.Completar(context.Background(), msgs, true)
		if err != nil || modelo != "openai/gpt-oss-20b" || txt != `{"termos":["x"]}` {
			t.Errorf("%s: %q %q %v", nome, txt, modelo, err)
		}
	}
}

// JSON entre cercas de código é aceito.
func TestJSONComCercas(t *testing.T) {
	gem := novoFalso(t, func(string, int) (int, string) { return 200, ok("```json\n{\"termos\":[\"a\"]}\n```") })
	groq := novoFalso(t, func(string, int) (int, string) { return 500, `{}` })
	c, _ := cadeia(gem, groq)
	txt, _, err := c.Completar(context.Background(), msgs, true)
	if err != nil || txt != `{"termos":["a"]}` {
		t.Fatalf("%q %v", txt, err)
	}
}

// Todos sem cota: a cadeia devolve 429 (a tela avisa que o limite gratuito acabou).
func TestTodosSemCota(t *testing.T) {
	gem := novoFalso(t, func(string, int) (int, string) { return 429, erroDia })
	groq := novoFalso(t, func(string, int) (int, string) { return 429, `{"error":"rate"}` })
	c, _ := cadeia(gem, groq)
	_, _, err := c.Completar(context.Background(), msgs, false)
	ep, ok := err.(*ErroProvedor)
	if !ok || ep.Status != 429 {
		t.Fatalf("esperava 429: %v", err)
	}
}

// Sem chave do Gemini, a Groq sozinha atende (como antes); sem nenhuma, desligado.
func TestSoGroqOuNada(t *testing.T) {
	groq := novoFalso(t, func(string, int) (int, string) { return 200, ok("da groq") })
	c := &Cadeia{Provedores: []*Cliente{{Nome: "gemini", URL: "http://127.0.0.1:1"}, {Nome: "groq", URL: groq.srv.URL, Chave: "q", Modelo: "m"}}}
	if txt, _, err := c.Completar(context.Background(), msgs, false); err != nil || txt != "da groq" {
		t.Fatalf("%q %v", txt, err)
	}
	if (&Cadeia{Provedores: []*Cliente{{}, {}}}).Ativo() {
		t.Fatal("sem chave = desligado")
	}
}
