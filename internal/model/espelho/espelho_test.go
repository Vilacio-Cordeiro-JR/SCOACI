package espelho_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"scoaci/internal/model/espelho"
	"scoaci/internal/testsupport"
)

type planilhaFalsa struct {
	mu     sync.Mutex
	lotes  []espelho.Lote
	falhar bool
}

func (p *planilhaFalsa) servidor(t *testing.T) *httptest.Server {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		var l espelho.Lote
		if err := json.Unmarshal(b, &l); err != nil {
			t.Errorf("lote inválido: %v", err)
		}
		p.mu.Lock()
		defer p.mu.Unlock()
		if p.falhar {
			_, _ = w.Write([]byte(`{"ok":false,"erro":"planilha indisponível"}`))
			return
		}
		p.lotes = append(p.lotes, l)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	t.Cleanup(srv.Close)
	return srv
}

func pendentes(t *testing.T, db *sql.DB) int {
	t.Helper()
	n, err := espelho.Pendentes(context.Background(), db)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func TestFilaSoGravaComEspelhoAtivoESemSegredos(t *testing.T) {
	db := testsupport.Banco(t)
	ctx := context.Background()
	if _, err := db.ExecContext(ctx, `INSERT INTO processos (numero, ano) VALUES (1, 2020)`); err != nil {
		t.Fatal(err)
	}
	if pendentes(t, db) != 0 {
		t.Fatal("espelho desligado não pode acumular fila")
	}
	if err := espelho.Ativar(ctx, db, true); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO processos (numero, ano, caixa) VALUES (2, 2021, 10)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO usuarios (nome, cargo_id, senha_hash) SELECT 'Fulano', id, 'SEGREDO-HASH' FROM cargos WHERE nome = 'ADM'`); err != nil {
		t.Fatal(err)
	}
	// presença muda a toda hora: não entra na fila
	if _, err := db.ExecContext(ctx, `UPDATE usuarios SET presenca_status = 'online', ultimo_ativo_em = now() WHERE nome = 'Fulano'`); err != nil {
		t.Fatal(err)
	}
	var n int
	_ = db.QueryRowContext(ctx, `SELECT count(*) FROM espelho_fila WHERE tabela = 'usuarios'`).Scan(&n)
	if n != 1 {
		t.Fatalf("usuarios na fila = %d, esperado 1 (só a inserção)", n)
	}
	var vazou bool
	_ = db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM espelho_fila WHERE dados::text LIKE '%SEGREDO-HASH%' OR dados ? 'senha_hash')`).Scan(&vazou)
	if vazou {
		t.Fatal("hash de senha não pode entrar na fila do espelho")
	}
	var pk, op string
	_ = db.QueryRowContext(ctx, `SELECT pk, op FROM espelho_fila WHERE tabela = 'processos'`).Scan(&pk, &op)
	if op != "I" || pk == "" {
		t.Fatalf("processo na fila: op=%q pk=%q", op, pk)
	}
}

func TestDespacharEnviaEsvaziaEMantemSeFalhar(t *testing.T) {
	db := testsupport.Banco(t)
	ctx := context.Background()
	p := &planilhaFalsa{}
	cli := &espelho.Cliente{URL: p.servidor(t).URL, Segredo: strings.Repeat("s", 32)}
	_ = espelho.Ativar(ctx, db, true)
	if _, err := db.ExecContext(ctx, `INSERT INTO processos (numero, ano, caixa) VALUES (7, 2022, 3)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE processos SET caixa = 4 WHERE numero = 7`); err != nil {
		t.Fatal(err)
	}

	p.falhar = true
	if _, err := espelho.Despachar(ctx, db, cli); err == nil || !strings.Contains(err.Error(), "planilha indisponível") {
		t.Fatalf("falha da planilha deve voltar como erro: %v", err)
	}
	if pendentes(t, db) == 0 {
		t.Fatal("fila não pode ser apagada se o envio falhou")
	}

	p.falhar = false
	n, err := espelho.Despachar(ctx, db, cli)
	if err != nil || n == 0 {
		t.Fatalf("despachar: n=%d err=%v", n, err)
	}
	if pendentes(t, db) != 0 {
		t.Fatal("fila deveria estar vazia")
	}
	l := p.lotes[0]
	if l.Segredo != cli.Segredo {
		t.Fatal("segredo não enviado")
	}
	aba := l.Abas["processos"]
	if aba.Planilha != "espelho" || aba.Colunas[0] != "pk" || aba.Colunas[1] != "id" {
		t.Fatalf("cabeçalho inesperado: %+v", aba)
	}
	// inserção + alteração no mesmo lote viram uma inserção com o valor final
	var achou bool
	for _, it := range l.Itens {
		if it.Aba == "processos" {
			achou = true
			if it.Op != "I" || len(it.Valores) != len(aba.Colunas)-1 || it.Valores[3] != float64(4) {
				t.Fatalf("item compactado errado: %+v", it)
			}
		}
	}
	if !achou {
		t.Fatal("processo não enviado")
	}
}

func TestAuditoriaVaiParaPlanilhaDeAuditoria(t *testing.T) {
	db := testsupport.Banco(t)
	ctx := context.Background()
	p := &planilhaFalsa{}
	cli := &espelho.Cliente{URL: p.servidor(t).URL, Segredo: strings.Repeat("s", 32)}
	_ = espelho.Ativar(ctx, db, true)
	if _, err := db.ExecContext(ctx, `INSERT INTO auditoria (usuario, acao, detalhes) VALUES ('Ana', 'LOGIN', 'entrou')`); err != nil {
		t.Fatal(err)
	}
	if _, err := espelho.Despachar(ctx, db, cli); err != nil {
		t.Fatal(err)
	}
	aba := p.lotes[0].Abas["auditoria"]
	if aba.Planilha != "auditoria" || aba.Rotulos[2] != "Data/Hora" {
		t.Fatalf("auditoria deve ir para a planilha própria com rótulos amigáveis: %+v", aba)
	}
	v := p.lotes[0].Itens[0].Valores
	if v[2] != "Ana" || v[3] != "LOGIN" || !strings.Contains(v[1].(string), "/") {
		t.Fatalf("linha de auditoria: %v", v)
	}
}

func TestEspelhoReversoRespeitaRegras(t *testing.T) {
	db := testsupport.Banco(t)
	ctx := context.Background()
	_ = espelho.Ativar(ctx, db, true)

	// inserção incompleta
	if _, err := espelho.AplicarInsercao(ctx, db, "processos", map[string]string{"numero": "55"}, "ana@x.com"); err == nil || !strings.Contains(err.Error(), "ano") {
		t.Fatalf("faltou exigir o ano: %v", err)
	}
	// inserção válida (colunas calculadas em branco são ignoradas)
	r, err := espelho.AplicarInsercao(ctx, db, "processos", map[string]string{"numero": "55", "ano": "2024", "caixa": "12", "id": "", "atualizado_em": ""}, "ana@x.com")
	if err != nil || r.PK == "" {
		t.Fatalf("inserir: %+v %v", r, err)
	}
	// edição permitida
	r2, err := espelho.AplicarEdicao(ctx, db, "processos", r.PK, map[string]string{"caixa": "13"}, "ana@x.com")
	if err != nil || r2.Valores[3] != int64(13) {
		t.Fatalf("editar caixa: %+v %v", r2, err)
	}
	// coluna protegida
	if _, err := espelho.AplicarEdicao(ctx, db, "processos", r.PK, map[string]string{"numero": "56"}, "x"); err == nil {
		t.Fatal("número do processo não pode ser alterado pela planilha")
	}
	// aba somente leitura
	if _, err := espelho.AplicarEdicao(ctx, db, "usuarios", "1", map[string]string{"nome": "Hacker"}, "x"); err == nil {
		t.Fatal("usuarios é somente leitura")
	}
	if _, err := espelho.AplicarEdicao(ctx, db, "pendencias", "1", map[string]string{"status": "concluido"}, "x"); err == nil {
		t.Fatal("pendencias é somente leitura (fluxo do site)")
	}
	// valor inválido vira mensagem amigável, sem SQL
	_, err = espelho.AplicarEdicao(ctx, db, "processos", r.PK, map[string]string{"caixa": "99999"}, "x")
	if err == nil || strings.Contains(err.Error(), "SQLSTATE") {
		t.Fatalf("caixa fora do intervalo deve ser recusada com mensagem amigável: %v", err)
	}
	// injeção pelo nome da coluna não passa da lista
	if _, err := espelho.AplicarEdicao(ctx, db, "processos", r.PK, map[string]string{`caixa" = 1; DROP TABLE processos; --`: "1"}, "x"); err == nil {
		t.Fatal("coluna fora da lista deve ser recusada")
	}
	var aud int
	_ = db.QueryRowContext(ctx, `SELECT count(*) FROM auditoria WHERE usuario = 'Planilha (ana@x.com)' AND acao LIKE 'PLANILHA_%'`).Scan(&aud)
	if aud != 2 {
		t.Fatalf("auditoria das alterações pela planilha = %d, esperado 2", aud)
	}
}

func TestEntradaDePedidoPelaPlanilha(t *testing.T) {
	db := testsupport.Banco(t)
	ctx := context.Background()
	r, err := espelho.RegistrarPedido(ctx, db, "Rearquivo", "123", "2023", "45", "ana@x.com")
	if err != nil || r.Novos != 1 {
		t.Fatalf("pedido: %+v %v", r, err)
	}
	var origem, quem string
	if err := db.QueryRowContext(ctx, `SELECT origem, usuario FROM pendencia_pedidos`).Scan(&origem, &quem); err != nil {
		t.Fatal(err)
	}
	if origem != "planilha" || quem != "Planilha (ana@x.com)" {
		t.Fatalf("origem=%q usuario=%q", origem, quem)
	}
	if _, err := espelho.RegistrarPedido(ctx, db, "outro", "1", "2020", "", "x"); err == nil {
		t.Fatal("tipo inválido")
	}
}

func TestRessincronizarCopiaTudoSemSegredos(t *testing.T) {
	db := testsupport.Banco(t)
	ctx := context.Background()
	if _, err := db.ExecContext(ctx, `INSERT INTO usuarios (nome, cargo_id, senha_hash) SELECT 'Beto', id, 'HASH-X' FROM cargos WHERE nome = 'ADM'`); err != nil {
		t.Fatal(err)
	}
	if err := espelho.Ressincronizar(ctx, db); err != nil {
		t.Fatal(err)
	}
	var ts, caixas int
	var vazou bool
	_ = db.QueryRowContext(ctx, `SELECT count(*) FILTER (WHERE op = 'T'), count(*) FILTER (WHERE tabela = 'caixas'),
		bool_or(dados::text LIKE '%HASH-X%') FROM espelho_fila`).Scan(&ts, &caixas, &vazou)
	if ts != len(espelho.Tabelas) || caixas < 12501 || vazou {
		t.Fatalf("ressincronizar: T=%d caixas=%d vazou=%v", ts, caixas, vazou)
	}
}
