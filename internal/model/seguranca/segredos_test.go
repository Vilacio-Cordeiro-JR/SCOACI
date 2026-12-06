package seguranca_test

import (
	"bytes"
	"context"
	"testing"

	"scoaci/internal/model/seguranca"
	"scoaci/internal/testsupport"
)

func TestSegredoPersistenteEstavel(t *testing.T) {
	db := testsupport.Banco(t)
	ctx := context.Background()
	a, err := seguranca.SegredoPersistente(ctx, db, "segredo_app")
	if err != nil {
		t.Fatal(err)
	}
	b, err := seguranca.SegredoPersistente(ctx, db, "segredo_app")
	if err != nil {
		t.Fatal(err)
	}
	if len(a) != 32 || !bytes.Equal(a, b) {
		t.Fatalf("segredo deve ter 32 bytes e ser estável entre chamadas (%d bytes)", len(a))
	}
	c, _ := seguranca.SegredoPersistente(ctx, db, "outro")
	if bytes.Equal(a, c) {
		t.Fatal("segredos diferentes não podem coincidir")
	}
}
