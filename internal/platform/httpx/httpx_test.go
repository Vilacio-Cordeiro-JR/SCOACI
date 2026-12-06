package httpx

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"scoaci/internal/model/erros"
)

func TestRecuperarDevolveEnvelope(t *testing.T) {
	h := Encadear(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic("boom") }), ComRequestID, Recuperar)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/x", nil))
	var env Envelope
	if rec.Code != 500 || json.Unmarshal(rec.Body.Bytes(), &env) != nil || env.Code != erros.Interno {
		t.Fatalf("panic deve virar ERRO_INTERNO: %d %s", rec.Code, rec.Body)
	}
	if rec.Header().Get("X-Request-Id") == "" {
		t.Fatal("sem X-Request-Id")
	}
}

func TestDeErroEscondeDetalheInterno(t *testing.T) {
	r := httptest.NewRequest("GET", "/", nil)
	env := DeErro(r, errors.New("senha do banco vazou aqui"))
	if env.Code != erros.Interno || env.Message == "senha do banco vazou aqui" {
		t.Fatalf("detalhe interno não pode chegar ao usuário: %+v", env)
	}
	env = DeErro(r, erros.Novo(erros.Duplicado, "Já existe."))
	if env.Code != erros.Duplicado || env.Message != "Já existe." {
		t.Fatalf("erro de negócio deve passar: %+v", env)
	}
}

func TestTraceDoGoogleViraRequestID(t *testing.T) {
	var visto string
	h := ComRequestID(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { visto = RequestID(r.Context()) }))
	req := httptest.NewRequest("GET", "/", nil)
	req.Header.Set("X-Cloud-Trace-Context", "abc123/1;o=1")
	h.ServeHTTP(httptest.NewRecorder(), req)
	if visto != "abc123" {
		t.Fatalf("request id = %q", visto)
	}
}
