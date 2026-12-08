package caixas_test

import (
	"context"
	"testing"

	"scoaci/internal/model/caixas"
	"scoaci/internal/model/erros"
	"scoaci/internal/testsupport"
)

func TestSetoresECaixas(t *testing.T) {
	db := testsupport.Banco(t)
	ctx := context.Background()

	id, err := caixas.SalvarSetor(ctx, db, 0, "Arquivo Geral", "SPTA", "", 0)
	if err != nil || id == 0 {
		t.Fatal(id, err)
	}
	if _, err := caixas.SalvarSetor(ctx, db, 0, "arquivo geral", "", "", 0); erros.Como(err) == nil || erros.Como(err).Codigo != erros.Duplicado {
		t.Fatalf("setor duplicado (sem diferenciar maiúsculas): %v", err)
	}
	criadas, noSetor, err := caixas.CriarFaixa(ctx, db, 12590, 12610, id)
	if err != nil || criadas != 10 || noSetor != 21 {
		t.Fatalf("faixa: criadas=%d noSetor=%d err=%v", criadas, noSetor, err)
	}
	l, total, err := caixas.Listar(ctx, db, caixas.Filtro{SetorID: id})
	if err != nil || total != 21 || l[0].Numero != 12590 || l[0].Setor != "Arquivo Geral" {
		t.Fatalf("listar por setor: total=%d %+v %v", total, l, err)
	}
	if _, total, _ := caixas.Listar(ctx, db, caixas.Filtro{Busca: "1260"}); total != 11 {
		t.Fatalf("busca por início do número: %d", total)
	}
	s, _ := caixas.Setores(ctx, db)
	if len(s) != 1 || s[0].Total != 21 {
		t.Fatalf("setores: %+v", s)
	}
	// caixa maior que a maior cadastrada: permitido
	if err := caixas.Salvar(ctx, db, caixas.Dados{Numero: 200000, Assunto: "Contratos"}, true); err != nil {
		t.Fatal(err)
	}
	if err := caixas.Salvar(ctx, db, caixas.Dados{Numero: 200000}, true); erros.Como(err).Codigo != erros.Duplicado {
		t.Fatal("caixa duplicada")
	}
	if _, n, err := caixas.ExcluirSetor(ctx, db, id); err != nil || n != 21 {
		t.Fatalf("excluir setor: %d %v", n, err)
	}
	if _, total, _ := caixas.Listar(ctx, db, caixas.Filtro{SetorID: -1, Busca: "1259"}); total != 11 { // 1259 + 12590..12599
		t.Fatalf("caixas sem setor após excluir o setor: %d", total)
	}
}

func TestProcessoNaCaixaPerdaESugestoes(t *testing.T) {
	db := testsupport.Banco(t)
	ctx := context.Background()
	ant, err := caixas.AdicionarProcesso(ctx, db, 1234, 98765, 2020)
	if err != nil || ant != nil {
		t.Fatal(ant, err)
	}
	if ant, _ := caixas.AdicionarProcesso(ctx, db, 1235, 98765, 2020); ant == nil || *ant != 1234 {
		t.Fatal("deveria mover da 1234")
	}
	if _, err := caixas.AdicionarProcesso(ctx, db, 777777, 1, 2020); erros.Como(err) == nil {
		t.Fatal("caixa não cadastrada")
	}
	if err := caixas.MarcarPerdida(ctx, db, 1235, true, "Ana"); err != nil {
		t.Fatal(err)
	}
	if err := caixas.MarcarPerdida(ctx, db, 1235, true, "Ana"); erros.Como(err).Codigo != erros.RegraNegocio {
		t.Fatal("perder duas vezes")
	}
	d, err := caixas.Ler(ctx, db, 1235)
	if err != nil || !d.Perdida || d.PerdidaPor != "Ana" || len(d.Lista) != 1 || d.Processos != 1 {
		t.Fatalf("detalhe: %+v %v", d, err)
	}
	pops := map[int]int{}
	for _, g := range d.Sugestoes {
		pops[g.Pop] = len(g.Caixas)
	}
	if pops[1] == 0 || pops[2] == 0 || pops[3] == 0 || pops[4] == 0 {
		t.Fatalf("sugestões de busca por POP: %v", pops)
	}
	if err := caixas.MarcarPerdida(ctx, db, 1235, false, "Ana"); err != nil {
		t.Fatal(err)
	}
	if d, _ := caixas.Ler(ctx, db, 1235); d.Perdida || len(d.Sugestoes) != 0 {
		t.Fatal("achada não tem sugestões")
	}
	n, err := caixas.Excluir(ctx, db, 1235)
	if err != nil || n != 1 {
		t.Fatalf("excluir com processo: %d %v", n, err)
	}
	if _, err := caixas.Ler(ctx, db, 1235); erros.Como(err).Codigo != erros.NaoEncontrado {
		t.Fatal("caixa deveria ter sumido")
	}
}

func TestPastasEFaixasDoSetor(t *testing.T) {
	db := testsupport.Banco(t)
	ctx := context.Background()

	pasta, err := caixas.SalvarPasta(ctx, db, 0, "Corredores baixos")
	if err != nil || pasta == 0 {
		t.Fatal(pasta, err)
	}
	if _, err := caixas.SalvarPasta(ctx, db, 0, "corredores BAIXOS"); erros.Como(err) == nil || erros.Como(err).Codigo != erros.Duplicado {
		t.Fatalf("pasta duplicada: %v", err)
	}
	if _, err := caixas.SalvarSetor(ctx, db, 0, "Prateleira X", "", "", 9999); erros.Como(err) == nil || erros.Como(err).Codigo != erros.NaoEncontrado {
		t.Fatalf("pasta inexistente: %v", err)
	}
	s7, err := caixas.SalvarSetor(ctx, db, 0, "Prateleira 07", "Arquivo", "", pasta)
	if err != nil {
		t.Fatal(err)
	}
	// faixas: 10..12 e 20 (um buraco entre elas)
	if _, _, err := caixas.CriarFaixa(ctx, db, 10, 12, s7); err != nil {
		t.Fatal(err)
	}
	if _, _, err := caixas.CriarFaixa(ctx, db, 20, 20, s7); err != nil {
		t.Fatal(err)
	}
	l, _ := caixas.Setores(ctx, db)
	if len(l) != 1 || l[0].PastaID == nil || *l[0].PastaID != pasta || l[0].Pasta != "Corredores baixos" {
		t.Fatalf("setor na pasta: %+v", l)
	}
	if f := l[0].Faixas; len(f) != 2 || f[0] != [2]int{10, 12} || f[1] != [2]int{20, 20} {
		t.Fatalf("faixas: %v", f)
	}
	p, _ := caixas.Pastas(ctx, db)
	if len(p) != 1 || p[0].Setores != 1 {
		t.Fatalf("pastas: %+v", p)
	}
	if _, err := caixas.SalvarPasta(ctx, db, pasta, "Corredores altos"); err != nil {
		t.Fatal(err)
	}
	nome, n, err := caixas.ExcluirPasta(ctx, db, pasta)
	if err != nil || nome != "Corredores altos" || n != 1 {
		t.Fatalf("excluir pasta: %q %d %v", nome, n, err)
	}
	l, _ = caixas.Setores(ctx, db)
	if l[0].PastaID != nil || l[0].Total != 4 {
		t.Fatalf("setor deve ficar sem pasta e manter as caixas: %+v", l[0])
	}
}

func TestOrdemPelasCaixas(t *testing.T) {
	db := testsupport.Banco(t)
	ctx := context.Background()
	pb, _ := caixas.SalvarPasta(ctx, db, 0, "B - caixas baixas")
	pa, _ := caixas.SalvarPasta(ctx, db, 0, "A - caixas altas")
	alto, _ := caixas.SalvarSetor(ctx, db, 0, "A prateleira", "", "", pa)
	baixo, _ := caixas.SalvarSetor(ctx, db, 0, "Z prateleira", "", "", pb)
	_, _ = caixas.SalvarSetor(ctx, db, 0, "M vazio", "", "", 0)
	if _, _, err := caixas.CriarFaixa(ctx, db, 500, 510, alto); err != nil {
		t.Fatal(err)
	}
	if _, _, err := caixas.CriarFaixa(ctx, db, 100, 110, baixo); err != nil {
		t.Fatal(err)
	}
	l, _ := caixas.Setores(ctx, db)
	if len(l) != 3 || l[0].Nome != "Z prateleira" || l[1].Nome != "A prateleira" || l[2].Nome != "M vazio" {
		t.Fatalf("setores fora da ordem das caixas: %v %v %v", l[0].Nome, l[1].Nome, l[2].Nome)
	}
	p, _ := caixas.Pastas(ctx, db)
	if len(p) != 2 || p[0].Nome != "B - caixas baixas" {
		t.Fatalf("pastas fora da ordem das caixas: %+v", p)
	}
}
