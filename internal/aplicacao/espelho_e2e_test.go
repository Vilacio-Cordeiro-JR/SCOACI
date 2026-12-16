package aplicacao_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"scoaci/internal/aplicacao"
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
		{"numeroProcesso": "4322", "anoProcesso": "2024", "caixa": "999999"}}}); e.OK || !strings.Contains(e.Message, "999999 não está cadastrada") {
		t.Fatalf("caixa fora da faixa deve ser recusada com mensagem clara: %+v", e)
	}
}

func TestCaixasPermissoes(t *testing.T) {
	a := novoAmbiente(t)
	api := aplicacao.Rotas(a.app)
	soAdm := map[string]bool{"caixas.setores": false, "caixas.listar": false, "caixas.detalhe": false, "caixas.adicionarProcesso": false,
		"caixas.setorSalvar": true, "caixas.setorExcluir": true, "caixas.salvar": true, "caixas.excluir": true,
		"caixas.faixa": true, "caixas.perder": true, "caixas.achar": true}
	for rota, adm := range soAdm {
		if api.SoAdmin(rota) != adm {
			t.Errorf("%s: SoAdmin=%v, esperado %v", rota, api.SoAdmin(rota), adm)
		}
	}
	c := a.cliente()
	c.entrar("Administrador", "1234")
	if e := c.api("caixas.setorSalvar", map[string]any{"nome": "Arquivo Morto"}); !e.OK {
		t.Fatalf("criar setor: %+v", e)
	}
	if e := c.api("caixas.adicionarProcesso", map[string]any{"caixa": "12", "processo": "4455 21"}); !e.OK || !strings.Contains(e.Message, "4455/2021") {
		t.Fatalf("processo na caixa: %+v", e)
	}
	if e := c.api("caixas.perder", map[string]any{"numero": 12}); !e.OK {
		t.Fatalf("perder: %+v", e)
	}
	e := c.api("caixas.detalhe", map[string]any{"numero": "12"})
	var d map[string]any
	_ = json.Unmarshal(e.Data, &d)
	if !e.OK || d["perdida"] != true || len(d["sugestoes"].([]any)) == 0 || len(d["lista"].([]any)) != 1 {
		t.Fatalf("detalhe da caixa perdida: %+v", e)
	}
}

func TestComentariosNaOSAvisamQuemAbriu(t *testing.T) {
	a := novoAmbiente(t)
	adm := a.cliente()
	adm.entrar("Administrador", "1234")
	if e := adm.api("usuarios.salvar", map[string]any{"nome": "Ana", "cargo": "Operador", "senha": "Ana-Senha-123"}); !e.OK {
		t.Fatalf("criar Ana: %+v", e)
	}
	if e := adm.api("usuarios.salvar", map[string]any{"nome": "Beto", "cargo": "Operador", "senha": "Beto-Senha-123"}); !e.OK {
		t.Fatalf("criar Beto: %+v", e)
	}
	ana := a.cliente()
	ana.entrar("Ana", "Ana-Senha-123")
	l := dados[[]map[string]any](t, ana.api("os.criar", map[string]any{"classeServico": "Higienização", "descricao": "Caixas 1-10", "prioridade": "2"}))
	id := l[0]["id"]

	// ADM comenta: Ana (quem abriu) recebe aviso pessoal; Beto não
	e := adm.api("os.comentar", map[string]any{"id": id, "texto": "Separei as caixas, pode buscar."})
	if !e.OK {
		t.Fatalf("comentar: %+v", e)
	}
	notifs := func(c *cliente) []map[string]any {
		s := dados[map[string]any](t, c.api("notificacoes.sincronizar", map[string]any{}))
		out, _ := s["pendentes"].([]any)
		var r []map[string]any
		for _, x := range out {
			if m, ok := x.(map[string]any); ok && m["tipo"] == "os_comentario" {
				r = append(r, m)
			}
		}
		return r
	}
	if n := notifs(ana); len(n) != 1 || !strings.Contains(n[0]["corpo"].(string), "Separei as caixas") {
		t.Fatalf("Ana deveria receber o aviso do comentário: %+v", n)
	}
	beto := a.cliente()
	beto.entrar("Beto", "Beto-Senha-123")
	if n := notifs(beto); len(n) != 0 {
		t.Fatalf("Beto não abriu a OS e não deve ser avisado: %+v", n)
	}
	// Ana responde: ela mesma não se avisa; ADM não recebe aviso pessoal de outra pessoa
	if e := ana.api("os.comentar", map[string]any{"id": id, "texto": "Obrigada!"}); !e.OK {
		t.Fatalf("resposta: %+v", e)
	}
	if n := notifs(adm); len(n) != 0 {
		t.Fatalf("aviso pessoal não vai para o ADM: %+v", n)
	}
	k := dados[[]map[string]any](t, beto.api("os.comentarios", map[string]any{"id": id}))
	if len(k) != 2 || k[0]["usuario"] != "Administrador" || k[1]["texto"] != "Obrigada!" {
		t.Fatalf("lista de comentários: %+v", k)
	}
	if e := ana.api("os.comentar", map[string]any{"id": id, "texto": "   "}); e.OK {
		t.Fatal("comentário vazio deve ser recusado")
	}
	lista := dados[[]map[string]any](t, ana.api("os.listar", map[string]any{}))
	if lista[0]["comentarios"] != float64(2) {
		t.Fatalf("contador de comentários na lista: %v", lista[0]["comentarios"])
	}
}
