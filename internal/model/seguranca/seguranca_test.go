package seguranca

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func assinador(t *testing.T) *Assinador {
	a, err := NovoAssinador([]byte(strings.Repeat("k", 32)))
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func TestSegredoCurtoRecusado(t *testing.T) {
	if _, err := NovoAssinador([]byte("curto")); err == nil {
		t.Fatal("segredo curto")
	}
}

func TestPortaoAssinadoExpiraEResisteAAdulteracao(t *testing.T) {
	a := assinador(t)
	agora := time.Now()
	tok, exp := a.EmitirPortao(agora)
	if !a.PortaoValido(tok, agora) || exp.Sub(agora) != ValidadePortao {
		t.Fatal("portão válido")
	}
	if a.PortaoValido(tok, agora.Add(ValidadePortao+time.Second)) {
		t.Fatal("portão expirado aceito")
	}
	adulterado := tok[:len(tok)-2] + "AA"
	if a.PortaoValido(adulterado, agora) || a.PortaoValido("", agora) || a.PortaoValido("x.y", agora) {
		t.Fatal("token adulterado aceito")
	}
	outro, _ := NovoAssinador([]byte(strings.Repeat("z", 32)))
	if outro.PortaoValido(tok, agora) {
		t.Fatal("token de outra chave aceito")
	}
}

func TestCaptchaLocal(t *testing.T) {
	agora := time.Now()
	l := NovoLocal(assinador(t), func() time.Time { return agora })
	id, texto := l.NovoDesafio()
	if len(texto) != 5 || strings.ContainsAny(texto, "0O1IL") {
		t.Fatalf("texto do desafio: %q", texto)
	}
	if l.Verificar(context.Background(), id, "errado", "") == nil {
		t.Fatal("resposta errada aceita")
	}
	if err := l.Verificar(context.Background(), id, " "+strings.ToLower(texto)+" ", ""); err != nil {
		t.Fatal("resposta certa (sem diferenciar maiúsculas/espaços) recusada")
	}
	if l.Verificar(context.Background(), id, texto, "") == nil {
		t.Fatal("REPLAY: o mesmo desafio não pode ser usado duas vezes")
	}
	id2, t2 := l.NovoDesafio()
	agora = agora.Add(ValidadeDesafio + time.Second)
	if l.Verificar(context.Background(), id2, t2, "") == nil {
		t.Fatal("desafio expirado aceito")
	}
}

func TestReCaptcha(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		if r.Form.Get("secret") == "seg" && r.Form.Get("response") == "bom" {
			w.Write([]byte(`{"success":true}`))
			return
		}
		w.Write([]byte(`{"success":false}`))
	}))
	defer srv.Close()
	rc := &ReCaptcha{Segredo: "seg", Endereco: srv.URL}
	if err := rc.Verificar(context.Background(), "", "bom", "1.2.3.4"); err != nil {
		t.Fatal(err)
	}
	if rc.Verificar(context.Background(), "", "ruim", "") == nil || rc.Verificar(context.Background(), "", "", "") == nil {
		t.Fatal("reCAPTCHA inválido aceito")
	}
}
