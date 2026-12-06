package aplicacao_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"scoaci/internal/model/espelho"
)

func TestEspelhoPlanilhaPontaAPonta(t *testing.T) {
	a := novoAmbiente(t)
	var recebidos atomic.Int64
	planilha := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		var l espelho.Lote
		_ = json.Unmarshal(b, &l)
		recebidos.Add(int64(len(l.Itens)))
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	t.Cleanup(planilha.Close)
	segredo := strings.Repeat("e", 32)
	a.app.Espelho = &espelho.Cliente{URL: planilha.URL, Segredo: segredo}
	if err := espelho.Ativar(context.Background(), a.app.DB, true); err != nil {
		t.Fatal(err)
	}
	c := a.cliente()
	cab := map[string]string{"X-Espelho-Segredo": segredo, "X-Requested-With": ""}

	// sem segredo: recusado
	if r, _ := c.req("POST", "/interno/espelho/editar", map[string]any{"aba": "processos"}, map[string]string{"X-Requested-With": ""}); r.StatusCode != http.StatusUnauthorized {
		t.Fatalf("sem segredo: %d", r.StatusCode)
	}
	// linha nova na aba processos
	_, b := c.req("POST", "/interno/espelho/editar", map[string]any{"aba": "processos", "valores": map[string]string{"numero": "900", "ano": "2025", "caixa": "5"}, "autor": "ana@x.com"}, cab)
	var env envelope
	_ = json.Unmarshal(b, &env)
	if !env.OK {
		t.Fatalf("inserir pela planilha: %s", b)
	}
	// aba somente leitura: erro de negócio legível (HTTP 200 + ok=false)
	_, b = c.req("POST", "/interno/espelho/editar", map[string]any{"aba": "usuarios", "pk": "1", "valores": map[string]string{"nome": "x"}}, cab)
	_ = json.Unmarshal(b, &env)
	if env.OK || !strings.Contains(env.Message, "somente leitura") {
		t.Fatalf("usuarios deveria ser somente leitura: %s", b)
	}
	// aba Entrada: pedido de desarquivo
	_, b = c.req("POST", "/interno/espelho/entrada", map[string]any{"tipo": "desarquivo", "numero": "900", "ano": "2025", "autor": "ana@x.com"}, cab)
	_ = json.Unmarshal(b, &env)
	if !env.OK {
		t.Fatalf("entrada: %s", b)
	}
	// a escrita dispara o envio em segundo plano; a sincronização manual esvazia o resto
	_, b = c.req("POST", "/interno/espelho/sincronizar", nil, cab)
	_ = json.Unmarshal(b, &env)
	if !env.OK {
		t.Fatalf("sincronizar: %s", b)
	}
	prazo := time.Now().Add(5 * time.Second)
	for {
		n, _ := espelho.Pendentes(context.Background(), a.app.DB)
		if n == 0 && recebidos.Load() > 0 {
			break
		}
		if time.Now().After(prazo) {
			t.Fatalf("fila não esvaziou (pendentes=%d recebidos=%d)", n, recebidos.Load())
		}
		time.Sleep(100 * time.Millisecond)
	}
}
