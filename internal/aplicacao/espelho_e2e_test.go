package aplicacao_test

import (
	"context"
	"database/sql"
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

func TestAuditMostraQuaisProcessosForamSubidos(t *testing.T) {
	a := novoAmbiente(t)
	c := a.cliente()
	c.entrar("Administrador", "1234")
	e := c.api("pendencias.cadastrar", map[string]any{"tipo": "rearquivo", "processos": []map[string]any{
		{"numeroProcesso": "101", "anoProcesso": 2024}, {"numeroProcesso": "202", "anoProcesso": 2025}}})
	if !e.OK {
		t.Fatalf("cadastrar lote: %+v", e)
	}
	e = c.api("pendencias.cadastrar", map[string]any{"tipo": "rearquivo", "processos": []map[string]any{{"numeroProcesso": "101", "anoProcesso": 2024}}})
	if !e.OK {
		t.Fatalf("cadastrar repetido: %+v", e)
	}
	var detalhes string
	var procs []byte
	err := a.app.DB.QueryRow(`SELECT detalhes, array_to_string(processos, ' | ') FROM auditoria WHERE acao = 'PENDENTE_CADASTRO' AND detalhes LIKE 'Cadastrou 2 pedido%' ORDER BY id LIMIT 1`).Scan(&detalhes, &procs)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(detalhes, "2 pedido(s)") || string(procs) != "101/2024 · novo | 202/2025 · novo" {
		t.Fatalf("AUDIT: detalhes=%q processos=%q", detalhes, procs)
	}
	_ = a.app.DB.QueryRow(`SELECT array_to_string(processos, ' | ') FROM auditoria WHERE acao = 'PENDENTE_CADASTRO' ORDER BY id DESC LIMIT 1`).Scan(&procs)
	if string(procs) != "101/2024 · repetido" {
		t.Fatalf("repetido: %q", procs)
	}
}

func TestCadastroUnitarioComCaixa(t *testing.T) {
	a := novoAmbiente(t)
	c := a.cliente()
	c.entrar("Administrador", "1234")
	if e := c.api("pendencias.cadastrar", map[string]any{"tipo": "rearquivo", "processos": []map[string]any{
		{"numeroProcesso": "4321", "anoProcesso": "2024", "caixa": "0"}}}); !e.OK {
		t.Fatalf("unitário com caixa 0: %+v", e)
	}
	var cx sql.NullInt64
	if err := a.app.DB.QueryRow(`SELECT p.caixa FROM pendencias p JOIN processos x ON x.id = p.processo_id WHERE x.numero = 4321`).Scan(&cx); err != nil || !cx.Valid || cx.Int64 != 0 {
		t.Fatalf("caixa 0 deve ser gravada: %v %v", cx, err)
	}
	if e := c.api("pendencias.cadastrar", map[string]any{"tipo": "rearquivo", "processos": []map[string]any{
		{"numeroProcesso": "4322", "anoProcesso": "2024", "caixa": "999999"}}}); e.OK || !strings.Contains(e.Message, "Caixa inválida") {
		t.Fatalf("caixa fora da faixa deve ser recusada com mensagem clara: %+v", e)
	}
}
