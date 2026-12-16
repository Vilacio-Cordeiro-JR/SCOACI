package notificacoes_test

import (
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"

	"scoaci/internal/model/notificacoes"
	"scoaci/internal/platform/webpush"
	"scoaci/internal/testsupport"
)

type rtFunc func(*http.Request) (*http.Response, error)

func (f rtFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

type aparelhoTeste struct {
	priv *ecdh.PrivateKey
	auth []byte
	ins  webpush.Inscricao
}

func novoAparelho(id string) aparelhoTeste {
	p, _ := ecdh.P256().GenerateKey(rand.Reader)
	a := make([]byte, 16)
	rand.Read(a)
	e := base64.RawURLEncoding
	return aparelhoTeste{p, a, webpush.Inscricao{Endpoint: "https://fcm.googleapis.com/fcm/send/" + id, P256dh: e.EncodeToString(p.PublicKey().Bytes()), Auth: e.EncodeToString(a) + "=="}}
}

func TestAvisosNoAparelho(t *testing.T) {
	db := testsupport.Banco(t)
	ana := testsupport.CriarUsuario(t, db, "Ana", "ADM", "Senha-Teste-1")
	bia := testsupport.CriarUsuario(t, db, "Bia", "Operador", "Senha-Teste-1")
	apAna, apBia, apMorto := novoAparelho("ana"), novoAparelho("bia"), novoAparelho("morto")
	var mu sync.Mutex
	chegou := map[string][]byte{}
	wp := &notificacoes.WebPush{Cliente: func(r *webpush.Remetente) {
		r.Cliente = &http.Client{Transport: rtFunc(func(req *http.Request) (*http.Response, error) {
			b, _ := io.ReadAll(req.Body)
			mu.Lock()
			chegou[req.URL.Path] = b
			mu.Unlock()
			st := http.StatusCreated
			if strings.HasSuffix(req.URL.Path, "/morto") {
				st = http.StatusGone
			}
			return &http.Response{StatusCode: st, Body: io.NopCloser(strings.NewReader("")), Header: http.Header{}}, nil
		})}
	}}
	for _, x := range []struct {
		id int64
		a  aparelhoTeste
	}{{ana.ID, apAna}, {bia.ID, apBia}, {bia.ID, apMorto}} {
		if err := notificacoes.InscreverAparelho(ctx, db, x.id, x.a.ins, "Chrome"); err != nil {
			t.Fatal(err)
		}
	}
	if notificacoes.InscreverAparelho(ctx, db, ana.ID, webpush.Inscricao{Endpoint: "https://evil.com/x", P256dh: apAna.ins.P256dh, Auth: apAna.ins.Auth}, "") == nil {
		t.Fatal("endpoint de serviço desconhecido deveria ser recusado")
	}
	svc := &notificacoes.Servico{DB: db, WebPush: wp}
	// Ana (ADM) abre OS para Operador: Bia recebe (2 aparelhos, 1 morto), Ana (autora) não.
	svc.Notificar(ctx, notificacoes.Evento{Tipo: "os_aberta", Titulo: "Nova OS 001", Corpo: "Higienização", Autor: "Ana", Destinos: []string{"Operador"}, Prioridade: 4})
	mu.Lock()
	if _, ok := chegou["/fcm/send/ana"]; ok || len(chegou) != 2 {
		t.Fatalf("entregas: %v", len(chegou))
	}
	claro, err := webpush.Decifrar(apBia.priv, apBia.auth, chegou["/fcm/send/bia"])
	mu.Unlock()
	var m notificacoes.MensagemPush
	if err != nil || json.Unmarshal(claro, &m) != nil || m.Titulo != "Nova OS 001" || m.URL != "/app" {
		t.Fatalf("mensagem: %s %v", claro, err)
	}
	if n, _ := notificacoes.QuantosAparelhos(ctx, db, bia.ID); n != 1 {
		t.Fatalf("aparelho expirado deveria ser apagado: %d", n)
	}
	// O mesmo navegador passa para quem entrou por último.
	if err := notificacoes.InscreverAparelho(ctx, db, ana.ID, apBia.ins, "Chrome"); err != nil {
		t.Fatal(err)
	}
	if n, _ := notificacoes.QuantosAparelhos(ctx, db, bia.ID); n != 0 {
		t.Fatal("inscrição deveria ter passado para Ana")
	}
	if ok, err := svc.TestarAparelhos(ctx, ana.ID); err != nil || ok != 2 {
		t.Fatalf("teste: %d %v", ok, err)
	}
	if _, err := svc.TestarAparelhos(ctx, bia.ID); err == nil {
		t.Fatal("sem aparelho deveria falhar")
	}
	if err := notificacoes.RemoverAparelho(ctx, db, bia.ID, apAna.ins.Endpoint); err != nil {
		t.Fatal(err)
	}
	if n, _ := notificacoes.QuantosAparelhos(ctx, db, ana.ID); n != 2 {
		t.Fatal("não pode remover aparelho de outro usuário")
	}
}
