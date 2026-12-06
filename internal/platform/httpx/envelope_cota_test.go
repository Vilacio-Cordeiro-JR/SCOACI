package httpx

import (
	"errors"
	"net/http/httptest"
	"testing"
	"time"
)

func TestCotaNeonViraModalUniversal(t *testing.T) {
	r := httptest.NewRequest("POST", "/api/rpc/api", nil)
	env := DeErro(r, errors.New("FATAL: Your account or project has exceeded the compute time quota. Upgrade your plan to increase limits."))
	if env.Code != "COTA_ESGOTADA" || env.OK {
		t.Fatalf("esperava COTA_ESGOTADA, veio %+v", env)
	}
	if env2 := DeErro(r, errors.New("conexão recusada")); env2.Code != "ERRO_INTERNO" {
		t.Fatalf("erro comum não pode virar cota: %+v", env2)
	}
}

func TestCotaEsgotadaResetNoProximoMes(t *testing.T) {
	env := CotaEsgotada(time.Date(2026, 12, 20, 15, 0, 0, 0, time.UTC))
	d := env.Data.(map[string]string)
	if d["resetIso"] != "2027-01-01T00:00:00Z" || d["resetDia"] != "31/12/2026" {
		t.Fatalf("reset errado: %v", d)
	}
}
