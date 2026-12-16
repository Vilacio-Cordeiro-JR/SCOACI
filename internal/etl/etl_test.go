package etl_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"testing"
	"time"

	"scoaci/internal/etl"
	"scoaci/internal/model/acesso"
	"scoaci/internal/model/ordens"
	"scoaci/internal/model/pendencias"
	"scoaci/internal/model/perdidos"
	"scoaci/internal/testsupport"
)

func TestDecodificarFormatoREST(t *testing.T) {
	d := etl.Decodificar(map[string]any{
		"nome":  map[string]any{"stringValue": "Ana"},
		"n":     map[string]any{"integerValue": "42"},
		"ok":    map[string]any{"booleanValue": true},
		"ts":    map[string]any{"timestampValue": "2025-01-02T03:04:05.123Z"},
		"lista": map[string]any{"arrayValue": map[string]any{"values": []any{map[string]any{"stringValue": "a"}}}},
		"nada":  map[string]any{"nullValue": nil},
	})
	if d["nome"] != "Ana" || d["n"] != float64(42) || d["ok"] != true || d["nada"] != nil || len(d["lista"].([]any)) != 1 {
		t.Fatalf("%+v", d)
	}
	if ts := d["ts"].(time.Time); ts.Year() != 2025 {
		t.Fatal(ts)
	}
}

func TestCargaCompletaDoGAS(t *testing.T) {
	ctx := context.Background()
	db := testsupport.Banco(t)
	h := sha256.Sum256([]byte("abc:senha9"))
	t0 := time.Date(2025, 5, 1, 12, 0, 0, 0, time.UTC)
	fonte := etl.Fonte{
		"cargos":    {{"nome": "Digitalizador", "peso": 2.0}},
		"usuarios":  {{"_id": "ana", "nome": "Ana", "cargo": "Digitalizador", "hash": hex.EncodeToString(h[:]), "salt": "abc"}, {"_id": "adm", "nome": "Chefe", "cargo": "Administrador", "hash": "x", "salt": ""}},
		"processos": {{"numero": "0123", "ano": 2024.0, "caixa": "45"}},
		"pendencias": {
			{"_id": "p1", "tipo": "rearquivo", "status": "pendente", "numero": "123", "ano": 2024.0, "pedidoVezes": 3.0, "registradoPor": "Ana", "ts": t0},
			{"_id": "p2", "tipo": "desarquivo", "status": "concluido", "numero": "9", "ano": 2023.0, "ts": t0, "atendidoPor": "Ana"},
			{"_id": "p3", "tipo": "lixo", "status": "pendente", "numero": "1", "ano": 2023.0},
		},
		"perdidos": {{"_id": "PX1", "numero": "777", "ano": 2025.0, "caixaOrigem": 100.0, "raio": 1.0, "status": "Encontrado", "planoVersao": 2.0,
			"plano":            `{"1":[[99,"-1"],[101,"+1"]],"2":[[10,"permutação dos dígitos"]],"3":[],"4":[[555,"personalizada (Ana)","manual"]]}`,
			"requisitadoVezes": 2.0, "registradoPor": "Ana", "ts": t0, "encerradoEm": t0.Add(time.Hour), "caixaEncontrada": 101.0}},
		"logs": {
			{"perdidoId": "PX1", "caixa": 99.0, "resultado": "Não encontrado", "etapa": 1.0, "operador": "Bia", "ts": t0.Add(10 * time.Minute)},
			{"perdidoId": "PX1", "caixa": 101.0, "resultado": "Encontrado", "etapa": 1.0, "operador": "Bia", "ts": t0.Add(20 * time.Minute)},
		},
		"ordens_servico": {{"_id": "OS_1", "codigo": "005-010525-305", "sequencial": 5.0, "classeServico": "Limpeza", "descricao": "Sala 2", "prioridadeValor": 3.0,
			"status": "Concluída", "solicitanteNome": "Ana", "solicitanteCargo": "Operador", "destinos": `["Supervisor"]`, "criadoEm": t0, "concluidoEm": t0.Add(time.Hour),
			"historico": `[{"ts":"2025-05-01T12:00:00.000Z","usuario":"Ana","acao":"Abertura","de":"","para":"Pendente","obs":"Prioridade 3 (Alta)"}]`}},
		"os_recorrentes": {{"nome": "Ronda", "classeServico": "Vistoria", "descricao": "Diária", "prioridadeValor": 2.0, "horarios": `["08:00"]`, "dias": `[1,2,3]`, "ativo": true, "criadoPor": "Chefe"}},
	}
	rel, err := etl.Carregar(ctx, db, fonte, true)
	if err != nil {
		t.Fatal(err)
	}
	if rel.Destino["usuarios"] != 2 || rel.Destino["pendencias"] != 2 || rel.Destino["perdido_buscas"] != 1 || rel.Destino["perdido_verificacoes"] != 2 || rel.Destino["ordens_servico"] != 1 {
		t.Fatalf("contagens: %+v avisos=%v", rel.Destino, rel.Avisos)
	}
	if len(rel.Avisos) == 0 {
		t.Fatal("a pendência inválida deveria gerar aviso")
	}
	// senha legada continua funcionando e é convertida
	if u, err := acesso.Autenticar(ctx, db, "Ana", "senha9", "10.0.0.1"); err != nil || u.Cargo != "Digitalizador" {
		t.Fatalf("login migrado: %+v %v", u, err)
	}
	if u, _ := acesso.UsuarioPorNome(ctx, db, "Chefe"); u == nil || !u.Admin {
		t.Fatal("Administrador (legado) vira ADM")
	}
	fila, _ := pendencias.Fila(ctx, db, pendencias.Rearquivo)
	if len(fila) != 1 || fila[0].PedidoVezes != 3 || fila[0].Caixa != nil {
		t.Fatalf("fila: %+v", fila)
	}
	l, _ := perdidos.Listar(ctx, db)
	d, _ := perdidos.CarregarDetalhe(ctx, db, l[0].ID)
	if d.Status != perdidos.Encontrado || *d.CaixaEncontrada != 101 || len(d.Historico) != 2 || d.TotalPlano != 4 || !d.Plano[4][0].Manual {
		t.Fatalf("perdido migrado: %+v hist=%d", d.Busca, len(d.Historico))
	}
	adm, _ := acesso.UsuarioPorNome(ctx, db, "Chefe")
	os, _ := ordens.Listar(ctx, db, testsupport.Sessao(adm))
	if len(os) != 1 || os[0].Status != ordens.Concluida || len(os[0].Historico) != 1 || os[0].Destinos[0] != "Supervisor" {
		t.Fatalf("OS migrada: %+v", os)
	}
	// a próxima OS continua a numeração do GAS
	cod, _, err := ordens.Abrir(ctx, db, ordens.Autor{Nome: "Chefe", Cargo: "ADM"}, ordens.Dados{Classe: "x", Descricao: "y"}, nil)
	if err != nil || cod[:4] != "006-" {
		t.Fatalf("sequência: %s %v", cod, err)
	}
	// carga repetível (ensaio): rodar de novo com substituir dá o mesmo resultado
	if rel2, err := etl.Carregar(ctx, db, fonte, true); err != nil || rel2.Destino["perdido_buscas"] != 1 {
		t.Fatalf("recarga: %v", err)
	}
}
