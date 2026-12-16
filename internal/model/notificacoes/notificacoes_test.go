package notificacoes_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"scoaci/internal/model/acesso"
	"scoaci/internal/model/notificacoes"
	"scoaci/internal/testsupport"
)

var ctx = context.Background()

func TestVisibilidade(t *testing.T) {
	op := &acesso.Sessao{Nome: "Ana", Cargo: "Operador"}
	if notificacoes.Visivel("Ana", nil, op) {
		t.Fatal("autor não se notifica")
	}
	if !notificacoes.Visivel("Bia", nil, op) || notificacoes.Visivel("Bia", []string{"Supervisor"}, op) {
		t.Fatal("destinos")
	}
	if !notificacoes.Visivel("Bia", []string{"Supervisor"}, &acesso.Sessao{Nome: "X", Admin: true}) {
		t.Fatal("ADM vê tudo")
	}
}

func TestSinoENtfySemDadosSensiveis(t *testing.T) {
	db := testsupport.Banco(t)
	ana := testsupport.CriarUsuario(t, db, "Ana", "Operador", "Senha-Teste-1")
	testsupport.CriarUsuario(t, db, "Bia", "Operador", "Senha-Teste-1")
	var mu sync.Mutex
	var recebidos []map[string]any
	ntfySrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		var m map[string]any
		_ = json.Unmarshal(b, &m)
		mu.Lock()
		recebidos = append(recebidos, m)
		mu.Unlock()
	}))
	defer ntfySrv.Close()
	ntfy := &notificacoes.Ntfy{Servidor: ntfySrv.URL}
	info, err := notificacoes.ConfigurarPush(ctx, db, ana.ID, true, ntfySrv.URL)
	if err != nil || !info.Ativo || !strings.HasPrefix(info.Topico, "scoaci-") || len(info.Topico) < 30 {
		t.Fatalf("tópico secreto: %+v %v", info, err)
	}
	svc := &notificacoes.Servico{DB: db, Enviadores: []notificacoes.Enviador{ntfy}}
	svc.Notificar(ctx, notificacoes.Evento{Tipo: "lista_rearquivo", Titulo: "Nova lista de rearquivo", Corpo: "3 processo(s) registrado(s) por Bia", Autor: "Bia", Prioridade: 3})
	svc.Notificar(ctx, notificacoes.Evento{Tipo: "x", Titulo: "Minha ação", Autor: "Ana"})
	s := testsupport.Sessao(ana)
	p, _ := notificacoes.Pendentes(ctx, db, s)
	if len(p) != 1 || p[0].Titulo != "Nova lista de rearquivo" {
		t.Fatalf("sino: %+v", p)
	}
	mu.Lock()
	if len(recebidos) != 1 || recebidos[0]["topic"] != info.Topico {
		t.Fatalf("ntfy: %+v", recebidos)
	}
	mu.Unlock()
	if err := notificacoes.MarcarLidas(ctx, db, ana.ID, false, []string{"NT_" + itoa(p[0].ID), "lixo';DROP"}); err != nil {
		t.Fatal(err)
	}
	if p, _ := notificacoes.Pendentes(ctx, db, s); len(p) != 0 {
		t.Fatal("marcada como lida")
	}
	if err := notificacoes.TestarPush(ctx, db, ntfy, ana.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := notificacoes.ConfigurarPush(ctx, db, ana.ID, false, ""); err != nil {
		t.Fatal(err)
	}
	if notificacoes.TestarPush(ctx, db, ntfy, ana.ID) == nil {
		t.Fatal("teste sem push ativo")
	}
}

func itoa(n int64) string { b, _ := json.Marshal(n); return string(b) }
