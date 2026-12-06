package config

import (
	"strings"
	"testing"
)

func TestURLCloudSQLViaSocket(t *testing.T) {
	t.Setenv("DATABASE_URL", "")
	t.Setenv("DATABASE_URL_UNPOOLED", "")
	t.Setenv("DB_USER", "scoaci_app")
	t.Setenv("DB_PASS", "s3nh@/x")
	t.Setenv("INSTANCE_CONNECTION_NAME", "proj:southamerica-east1:scoaci")
	c, err := Carregar()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(c.BancoURL, "host=%2Fcloudsql%2Fproj%3Asouthamerica-east1%3Ascoaci") || !strings.Contains(c.BancoURL, "s3nh@%2Fx") {
		t.Fatalf("URL inesperada: %s", c.BancoURL)
	}
}

func TestValidacoes(t *testing.T) {
	t.Setenv("DATABASE_URL", "")
	t.Setenv("DATABASE_URL_UNPOOLED", "")
	t.Setenv("DB_USER", "")
	t.Setenv("AMBIENTE", "marte")
	t.Setenv("DB_MAX_CONEXOES", "99")
	_, err := Carregar()
	if err == nil {
		t.Fatal("esperava erros de validação")
	}
	for _, trecho := range []string{"AMBIENTE", "DATABASE_URL", "DB_MAX_CONEXOES"} {
		if !strings.Contains(err.Error(), trecho) {
			t.Errorf("faltou erro sobre %s: %v", trecho, err)
		}
	}
}
