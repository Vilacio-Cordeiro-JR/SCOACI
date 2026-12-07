package webpush_test

import (
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"scoaci/internal/platform/webpush"
)

var b64 = base64.RawURLEncoding

func dec(t *testing.T, s string) []byte {
	t.Helper()
	b, err := b64.DecodeString(s)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// Vetor de teste do RFC 8291, Apêndice A: prova que a derivação de chaves segue a norma.
func TestVetorRFC8291(t *testing.T) {
	uaPriv, err := ecdh.P256().NewPrivateKey(dec(t, "q1dXpw3UpT5VOmu_cf_v6ih07Aems3njxI-JWgLcM94"))
	if err != nil {
		t.Fatal(err)
	}
	if b64.EncodeToString(uaPriv.PublicKey().Bytes()) != "BCVxsr7N_eNgVRqvHtD0zTZsEc6-VV-JvLexhqUzORcxaOzi6-AYWXvTBHm4bjyPjs7Vd8pZGH6SRpkNtoIAiw4" {
		t.Fatal("chave pública do vetor")
	}
	corpo := dec(t, "DGv6ra1nlYgDCS1FRnbzlwAAEABBBP4z9KsN6nGRTbVYI_c7VJSPQTBtkgcy27mlmlMoZIIgDll6e3vCYLocInmYWAmS6TlzAC8wEqKK6PBru3jl7A_yl95bQpu6cVPTpK4Mqgkf1CXztLVBSt2Ks3oZwbuwXPXLWyouBWLVWGNWQexSgSxsj_Qulcy4a-fN")
	claro, err := webpush.Decifrar(uaPriv, dec(t, "BTBZMqHH6r4Tts7J_aSIgg"), corpo)
	if err != nil || string(claro) != "When I grow up, I want to be a watermelon" {
		t.Fatalf("vetor RFC: %q %v", claro, err)
	}
}

func navegador(t *testing.T) (*ecdh.PrivateKey, []byte, webpush.Inscricao) {
	uaPriv, _ := ecdh.P256().GenerateKey(rand.Reader)
	auth := make([]byte, 16)
	rand.Read(auth)
	return uaPriv, auth, webpush.Inscricao{P256dh: b64.EncodeToString(uaPriv.PublicKey().Bytes()), Auth: b64.EncodeToString(auth)}
}

func TestEnvioCifradoEAssinado(t *testing.T) {
	semente := make([]byte, 32)
	rand.Read(semente)
	r, err := webpush.NovoRemetente(semente, "")
	if err != nil {
		t.Fatal(err)
	}
	uaPriv, auth, ins := navegador(t)
	var recebido []byte
	var cab http.Header
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		recebido, _ = io.ReadAll(req.Body)
		cab = req.Header.Clone()
		w.WriteHeader(http.StatusCreated)
	}))
	defer srv.Close()
	r.Cliente = srv.Client()
	ins.Endpoint = srv.URL + "/fcm/send/abc"
	// o endpoint de teste não é de um serviço conhecido: valida que é recusado, depois testa o envio direto.
	if webpush.ValidarEndpoint(ins.Endpoint) == nil {
		t.Fatal("endpoint desconhecido deveria ser recusado")
	}
	res := webpush.EnviarSemValidar(r, context.Background(), ins, []byte(`{"titulo":"Olá"}`), time.Hour, true)
	if res.Err != nil {
		t.Fatal(res.Err)
	}
	claro, err := webpush.Decifrar(uaPriv, auth, recebido)
	if err != nil || string(claro) != `{"titulo":"Olá"}` {
		t.Fatalf("decifrar: %q %v", claro, err)
	}
	if cab.Get("Content-Encoding") != "aes128gcm" || cab.Get("Urgency") != "high" || cab.Get("TTL") != "3600" {
		t.Fatalf("cabeçalhos: %v", cab)
	}
	a := cab.Get("Authorization")
	jwt := strings.TrimSuffix(strings.TrimPrefix(strings.Split(a, ", k=")[0], "vapid t="), ",")
	if !strings.HasSuffix(a, "k="+r.ChavePublica()) || !webpush.VerificarVAPID(jwt, r.ChavePublica()) {
		t.Fatalf("VAPID inválido: %s", a)
	}
}

func TestExpirada(t *testing.T) {
	semente := make([]byte, 32)
	rand.Read(semente)
	r, _ := webpush.NovoRemetente(semente, "")
	_, _, ins := navegador(t)
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusGone) }))
	defer srv.Close()
	r.Cliente = srv.Client()
	ins.Endpoint = srv.URL + "/x"
	if res := webpush.EnviarSemValidar(r, context.Background(), ins, []byte("{}"), time.Hour, false); !res.Expirada {
		t.Fatal("410 deve marcar expirada")
	}
}

func TestValidacoes(t *testing.T) {
	for _, ok := range []string{"https://fcm.googleapis.com/fcm/send/x", "https://updates.push.services.mozilla.com/wpush/v2/x", "https://web.push.apple.com/x", "https://wns2-par02p.notify.windows.com/w/?token=x"} {
		if err := webpush.ValidarEndpoint(ok); err != nil {
			t.Errorf("%s: %v", ok, err)
		}
	}
	for _, ruim := range []string{"http://fcm.googleapis.com/x", "https://evil.com/x", "https://fcm.googleapis.com.evil.com/x", "https://x@fcm.googleapis.com/", "https://fcm.googleapis.com:8443/x", "https://169.254.169.254/"} {
		if webpush.ValidarEndpoint(ruim) == nil {
			t.Errorf("%s deveria ser recusado", ruim)
		}
	}
	_, _, ins := navegador(t)
	if webpush.ValidarChaves(ins.P256dh, ins.Auth) != nil || webpush.ValidarChaves("abc", ins.Auth) == nil || webpush.ValidarChaves(ins.P256dh, "abc") == nil {
		t.Fatal("validação de chaves")
	}
}
