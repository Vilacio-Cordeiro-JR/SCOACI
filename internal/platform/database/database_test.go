package database_test

import (
	"context"
	"strings"
	"testing"

	"scoaci/internal/model/erros"
	"scoaci/internal/platform/database"
	"scoaci/internal/testsupport"
)

func TestMigracaoAplicaSchemaCompleto(t *testing.T) {
	db := testsupport.Banco(t)
	var tabelas, caixas, cargos int
	if err := db.QueryRow(`SELECT count(*) FROM pg_tables WHERE schemaname='scoaci'`).Scan(&tabelas); err != nil {
		t.Fatal(err)
	}
	_ = db.QueryRow(`SELECT count(*) FROM caixas`).Scan(&caixas)
	_ = db.QueryRow(`SELECT count(*) FROM cargos`).Scan(&cargos)
	if tabelas < 20 || caixas != 12501 || cargos != 3 {
		t.Fatalf("schema incompleto: tabelas=%d caixas=%d cargos=%d", tabelas, caixas, cargos)
	}
	// reaplicar é seguro (idempotente)
	if err := database.AplicarMigracoes(context.Background(), db); err != nil {
		t.Fatal(err)
	}
}

func TestErroUnicidadeDetectavelSemDependerDoDriver(t *testing.T) {
	db := testsupport.Banco(t)
	_, err := db.Exec(`INSERT INTO cargos (nome, peso) VALUES ('ADM', 1)`)
	if !erros.ViolouUnicidade(err, "") {
		t.Fatalf("esperava 23505, veio %v", err)
	}
}

func TestInstrucoesUpRespeitaBlocos(t *testing.T) {
	sql := "-- +goose Up\nCREATE TABLE a (x int); -- comentário\n-- +goose StatementBegin\nCREATE FUNCTION f() RETURNS int AS $$ SELECT 1; $$ LANGUAGE sql;\n-- +goose StatementEnd\n-- +goose Down\nDROP TABLE a;"
	got := database.InstrucoesUp(sql)
	if len(got) != 2 || !strings.HasPrefix(got[1], "CREATE FUNCTION") {
		t.Fatalf("instruções: %q", got)
	}
}
