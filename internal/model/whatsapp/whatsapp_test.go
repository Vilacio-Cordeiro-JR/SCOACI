package whatsapp_test

import (
	"context"
	"strings"
	"testing"

	"scoaci/internal/model/pendencias"
	"scoaci/internal/model/whatsapp"
	"scoaci/internal/testsupport"
)

const payload = `{"event":"messages.upsert","instance":"scoaci","data":{"key":{"id":"ABC123","remoteJid":"5513999990000@s.whatsapp.net","fromMe":false},"message":{"conversation":"status 0777/2025"}}}`

func TestWebhookConsultaSoParaNumeroCadastrado(t *testing.T) {
	ctx := context.Background()
	db := testsupport.Banco(t)
	tipo, inst, m, ok := whatsapp.LerPayload([]byte(payload))
	if !ok || tipo != "messages.upsert" || inst != "scoaci" || m.Remetente != "5513999990000" || m.Texto != "status 0777/2025" {
		t.Fatalf("payload: %s %s %+v", tipo, inst, m)
	}
	if novo, _ := whatsapp.Guardar(ctx, db, tipo, inst, m, []byte(payload)); !novo {
		t.Fatal("primeiro recebimento")
	}
	if novo, _ := whatsapp.Guardar(ctx, db, tipo, inst, m, []byte(payload)); novo {
		t.Fatal("reenvio da Evolution não pode ser processado 2x")
	}
	if r, _ := whatsapp.Responder(ctx, db, m); r != "" {
		t.Fatal("número desconhecido NÃO recebe resposta (LGPD)")
	}
	u := testsupport.CriarUsuario(t, db, "Ana", "Operador", "Senha-Teste-1")
	if err := whatsapp.CadastrarNumero(ctx, db, u.ID, "+55 (13) 99999-0000"); err != nil {
		t.Fatal(err)
	}
	_, _ = pendencias.RegistrarPedidos(ctx, db, pendencias.Desarquivo, "Ana", "lote", []pendencias.Item{{Numero: 777, Ano: 2025}, {Numero: 777, Ano: 2025}})
	r, err := whatsapp.Responder(ctx, db, m)
	if err != nil || !strings.Contains(r, "777/2025") || !strings.Contains(r, "desarquivo (pedido 2x)") {
		t.Fatalf("resposta: %q %v", r, err)
	}
	m.Texto = "oi"
	if r, _ := whatsapp.Responder(ctx, db, m); !strings.Contains(r, "Comandos disponíveis") {
		t.Fatal(r)
	}
}
