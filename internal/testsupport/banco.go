// Package testsupport oferece um PostgreSQL real e isolado para os testes de integração.
// Usa SCOACI_TEST_PG (padrão: socket /tmp, porta 5499, usuário postgres). Sem banco disponível, o teste é pulado,
// a não ser com SCOACI_TEST_EXIGIR_PG=1 (CI): aí a falta do banco reprova o teste, em vez de passar em silêncio.
package testsupport

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"os"
	"testing"

	"scoaci/internal/platform/database"
	_ "scoaci/internal/testsupport/pgmini"
)

func dsnBase() string {
	if v := os.Getenv("SCOACI_TEST_PG"); v != "" {
		return v
	}
	return "host=/tmp port=5499 user=postgres"
}

// Banco cria um banco novo (migrado) só para este teste e o remove ao final.
func Banco(t testing.TB) *sql.DB {
	t.Helper()
	ctx := context.Background()
	adm, err := sql.Open("pgmini", dsnBase()+" dbname=postgres")
	if err == nil {
		err = adm.PingContext(ctx)
	}
	if err != nil {
		if os.Getenv("SCOACI_TEST_EXIGIR_PG") == "1" {
			t.Fatal("PostgreSQL de teste indisponível (SCOACI_TEST_EXIGIR_PG=1): ", err)
		}
		t.Skip("PostgreSQL de teste indisponível: ", err)
	}
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	nome := "scoaci_t_" + hex.EncodeToString(b)
	if _, err := adm.ExecContext(ctx, "CREATE DATABASE "+nome); err != nil {
		t.Fatal(err)
	}
	db, err := database.Abrir(ctx, "pgmini", dsnBase()+" dbname="+nome+" search_path=scoaci,public", 10)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		db.Close()
		_, _ = adm.ExecContext(ctx, "DROP DATABASE IF EXISTS "+nome+" WITH (FORCE)")
		adm.Close()
	})
	if err := database.AplicarMigracoes(ctx, db); err != nil {
		t.Fatal("migração: ", err)
	}
	return db
}
