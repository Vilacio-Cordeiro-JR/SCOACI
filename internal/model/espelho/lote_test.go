package espelho

import "testing"

func TestMontarLoteCompactaETruncate(t *testing.T) {
	regs := []registroFila{
		{1, "processos", "1", "I", []byte(`{"id":1,"numero":10,"ano":2020,"caixa":null,"atualizado_em":"2026-12-06T05:08:22.111114+00:00"}`)},
		{2, "processos", "1", "U", []byte(`{"id":1,"numero":10,"ano":2020,"caixa":7}`)},
		{3, "processos", "2", "I", []byte(`{"id":2,"numero":11,"ano":2020}`)},
		{4, "processos", "", "T", nil},
		{5, "processos", "3", "I", []byte(`{"id":3,"numero":12,"ano":2021}`)},
		{6, "processos", "3", "D", nil},
		{7, "tabela_desconhecida", "1", "I", []byte(`{}`)},
	}
	l, err := montarLote(regs)
	if err != nil {
		t.Fatal(err)
	}
	if len(l.Itens) != 2 || l.Itens[0].Op != "T" || l.Itens[1].Op != "D" || l.Itens[1].PK != "3" {
		t.Fatalf("esperava T + D(3), veio %+v", l.Itens)
	}
	if _, ok := l.Abas["tabela_desconhecida"]; ok {
		t.Fatal("tabela fora da lista não pode ir para a planilha")
	}
}

func TestValorExibido(t *testing.T) {
	if v := valorExibido("2026-12-06T05:08:22.111114+00:00"); v != "06/12/2026 02:08:22" {
		t.Fatalf("data: %v", v)
	}
	if v := valorExibido([]any{"a", "b"}); v != "a, b" {
		t.Fatalf("lista: %v", v)
	}
	if v := valorExibido(nil); v != "" {
		t.Fatalf("nulo: %v", v)
	}
	if v := valorExibido(float64(12)); v != int64(12) {
		t.Fatalf("inteiro: %v", v)
	}
}
