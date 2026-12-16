package perdidos_test

import (
	"context"
	"database/sql"
	"strings"
	"testing"

	"scoaci/internal/model/erros"
	"scoaci/internal/model/pendencias"
	"scoaci/internal/model/perdidos"
	"scoaci/internal/testsupport"
)

var ctx = context.Background()

func TestFluxoCompletoDeBusca(t *testing.T) {
	db := testsupport.Banco(t)
	cx := 1234
	_, _ = pendencias.RegistrarPedidos(ctx, db, pendencias.Desarquivo, "Ana", "lote", []pendencias.Item{{Numero: 98765, Ano: 2024, Caixa: &cx}})
	fila, _ := pendencias.Fila(ctx, db, pendencias.Desarquivo)

	n, err := perdidos.RegistrarDaFila(ctx, db, fila[0].ID, nil, 1, "Ana")
	if err != nil || n.Caixa != 1234 || n.JaEmPesquisa {
		t.Fatalf("registrar: %+v %v", n, err)
	}
	if f, _ := pendencias.Fila(ctx, db, pendencias.Desarquivo); len(f) != 0 {
		t.Fatal("o pedido sai da fila ao virar perdido")
	}
	d, _ := perdidos.CarregarDetalhe(ctx, db, n.ID)
	plano := perdidos.GerarPlano(1234, 1, "98765", nil)
	if d.TotalPlano != plano.Total() || d.Status != perdidos.EmPesquisa {
		t.Fatalf("plano gravado = gerado: %d x %d", d.TotalPlano, plano.Total())
	}
	if _, err := perdidos.Verificar(ctx, db, n.ID, 9999, false, "Bia"); erros.Como(err).Codigo != erros.RegraNegocio {
		t.Fatal("caixa fora do plano")
	}
	msg, err := perdidos.Verificar(ctx, db, n.ID, 1233, false, "Bia")
	if err != nil || msg != "Caixa 1233 registrada." {
		t.Fatal(msg, err)
	}
	if _, err := perdidos.Verificar(ctx, db, n.ID, 1233, false, "Bia"); erros.Como(err).Codigo != erros.Duplicado {
		t.Fatal("verificar a mesma caixa 2x")
	}
	// requisitar de novo enquanto em pesquisa: não duplica
	n2, err := perdidos.Criar(ctx, db, 98765, 2024, 1234, 5, "Caio")
	if err != nil || !n2.JaEmPesquisa || n2.Vezes != 2 || n2.ID != n.ID {
		t.Fatalf("reincidência em pesquisa: %+v %v", n2, err)
	}
	// verifica todas => esgotado (gatilho do banco)
	for c := range plano.CaixasUnicas() {
		if c == 1233 {
			continue
		}
		msg, err = perdidos.Verificar(ctx, db, n.ID, c, false, "Bia")
		if err != nil {
			if erros.Como(err) != nil && strings.Contains(err.Error(), "não está mais em pesquisa") {
				break
			}
			t.Fatal(err)
		}
	}
	if msg != "Todas as caixas do plano foram verificadas sem localizar o processo: processo extraviado." {
		t.Fatal(msg)
	}
	d, _ = perdidos.CarregarDetalhe(ctx, db, n.ID)
	if d.Status != perdidos.Esgotado || d.EncerradoEm == nil || len(d.Historico) != d.TotalPlano {
		t.Fatalf("esgotado: %+v", d.Busca)
	}
	// nova busca do mesmo processo: reincidência com data da busca anterior
	n3, err := perdidos.Criar(ctx, db, 98765, 2024, 1234, 5, "Caio")
	if err != nil || n3.JaEmPesquisa || n3.Vezes != 3 || n3.Anterior == nil || !strings.Contains(n3.Mensagem(), "Processo já procurado em:") {
		t.Fatalf("reincidência: %+v %v %s", n3, err, n3.Mensagem())
	}
	msg, err = perdidos.Verificar(ctx, db, n3.ID, 1235, true, "Bia")
	if err != nil || msg != "Processo encontrado na caixa 1235!" {
		t.Fatal(msg, err)
	}
	if b, _ := perdidos.BuscarBusca(ctx, db, n3.ID); b.Status != perdidos.Encontrado || *b.CaixaEncontrada != 1235 || b.Anterior == nil {
		t.Fatalf("encontrado: %+v", b)
	}
}

func TestCaixaObrigatoriaECaixaSequencial(t *testing.T) {
	db := testsupport.Banco(t)
	if _, err := perdidos.Criar(ctx, db, 5, 2024, nil, 5, "Ana"); erros.Como(err).Codigo != erros.CaixaObrigatoria {
		t.Fatal("sem caixa conhecida")
	}
	n, err := perdidos.Criar(ctx, db, 5, 2024, "0", 3, "Ana")
	if err != nil {
		t.Fatal(err)
	}
	d, _ := perdidos.CarregarDetalhe(ctx, db, n.ID)
	if len(d.Plano[2]) != 0 || len(d.Plano[3]) != 0 || len(d.Plano[1]) != 6 {
		t.Fatalf("caixa 0: %+v", d.Plano)
	}
}

func TestEditarManuaisERemocaoEExclusao(t *testing.T) {
	db := testsupport.Banco(t)
	_, _ = pendencias.RegistrarPedidos(ctx, db, pendencias.Desarquivo, "Ana", "lote", []pendencias.Item{{Numero: 4321, Ano: 2020}})
	n, err := perdidos.Criar(ctx, db, 4321, 2020, 500, 2, "Ana")
	if err != nil {
		t.Fatal(err)
	}
	if err := perdidos.AdicionarCaixa(ctx, db, n.ID, 500, "Ana"); erros.Como(err).Codigo != erros.Duplicado {
		t.Fatal("caixa de origem não entra no plano")
	}
	if err := perdidos.AdicionarCaixa(ctx, db, n.ID, 0, "Ana"); erros.Como(err).Codigo != erros.DadosInvalidos {
		t.Fatal("POP 4 só caixa numerada")
	}
	if err := perdidos.AdicionarCaixa(ctx, db, n.ID, 7777, "Ana"); err != nil {
		t.Fatal(err)
	}
	if _, err := perdidos.Verificar(ctx, db, n.ID, 499, false, "Bia"); err != nil {
		t.Fatal(err)
	}
	// editar recalcula, mantém a manual e o histórico
	if err := perdidos.Editar(ctx, db, n.ID, 4321, 2020, 600, "3", "Bia"); err != nil {
		t.Fatal(err)
	}
	d, _ := perdidos.CarregarDetalhe(ctx, db, n.ID)
	temManual := false
	for _, it := range d.Plano[4] {
		temManual = temManual || (it.Caixa == 7777 && it.Manual)
	}
	if d.CaixaOrigem != 600 || d.Raio != 3 || !temManual || len(d.Historico) != 1 {
		t.Fatalf("edição: origem=%d raio=%d manual=%v hist=%d", d.CaixaOrigem, d.Raio, temManual, len(d.Historico))
	}
	if err := perdidos.RemoverCaixa(ctx, db, n.ID, 601, "Bia"); erros.Como(err).Codigo != erros.NaoEncontrado {
		t.Fatal("só remove manual")
	}
	if err := perdidos.RemoverCaixa(ctx, db, n.ID, 7777, "Bia"); err != nil {
		t.Fatal(err)
	}
	// excluir devolve o pedido à fila
	if _, err := perdidos.Excluir(ctx, db, n.ID); err != nil {
		t.Fatal(err)
	}
	fila, _ := pendencias.Fila(ctx, db, pendencias.Desarquivo)
	if len(fila) != 1 || fila[0].Numero != 4321 {
		t.Fatalf("pedido devolvido à fila: %+v", fila)
	}
}

func TestOrdenacaoDaListaIgualAoGAS(t *testing.T) {
	l := []perdidos.Busca{
		{ID: 1, Status: perdidos.Encontrado},
		{ID: 2, Status: perdidos.EmPesquisa, RequisitadoVezes: 1},
		{ID: 3, Status: perdidos.EmPesquisa, RequisitadoVezes: 3},
		{ID: 4, Status: perdidos.EmPesquisa, RequisitadoVezes: 1, Verificadas: 2},
	}
	perdidos.Ordenar(l)
	if l[0].ID != 4 || l[1].ID != 3 || l[2].ID != 2 || l[3].ID != 1 {
		t.Fatalf("iniciada > mais requisitada > não iniciada > encerrada: %v %v %v %v", l[0].ID, l[1].ID, l[2].ID, l[3].ID)
	}
}

func esgotar(t *testing.T, db *sql.DB, id int64) {
	t.Helper()
	d, err := perdidos.CarregarDetalhe(ctx, db, id)
	if err != nil {
		t.Fatal(err)
	}
	for c := range d.Plano.CaixasUnicas() {
		if _, err := perdidos.Verificar(ctx, db, id, c, false, "Bia"); err != nil {
			if e := erros.Como(err); e == nil || (e.Codigo != erros.Duplicado && e.Codigo != erros.RegraNegocio) {
				t.Fatal(err)
			}
		}
	}
	if b, _ := perdidos.BuscarBusca(ctx, db, id); b.Status != perdidos.Esgotado {
		t.Fatalf("esperava extraviado: %+v", b)
	}
}

func TestReprocurar(t *testing.T) {
	db := testsupport.Banco(t)
	n, err := perdidos.Criar(ctx, db, 55501, 2020, 1234, 1, "Ana")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := perdidos.Reprocurar(ctx, db, n.ID, "", "Caio"); erros.Como(err).Codigo != erros.RegraNegocio {
		t.Fatalf("em pesquisa não reprocura: %v", err)
	}
	esgotar(t, db, n.ID)
	antes, _ := perdidos.BuscarBusca(ctx, db, n.ID)

	// mesmo raio: volta à pesquisa com tudo marcado
	b, err := perdidos.Reprocurar(ctx, db, n.ID, "", "Caio")
	if err != nil || b.Status != perdidos.EmPesquisa || b.EncerradoEm != nil || b.Reprocuras != 1 || b.ReprocuradoPor != "Caio" ||
		b.ReprocuradoEm == nil || b.Verificadas != antes.Verificadas || b.TotalPlano != antes.TotalPlano {
		t.Fatalf("reprocurar: %+v %v", b, err)
	}
	if hs, _ := perdidos.Verificacoes(ctx, db, n.ID); len(hs) != antes.Verificadas {
		t.Fatalf("histórico mantido: %d", len(hs))
	}
	// nova caixa personalizada, verificada sem achar: extraviado de novo
	if err := perdidos.AdicionarCaixa(ctx, db, n.ID, 1240, "Caio"); err != nil {
		t.Fatal(err)
	}
	esgotar(t, db, n.ID)
	// raio maior: plano cresce, verificadas continuam
	b, err = perdidos.Reprocurar(ctx, db, n.ID, "3", "Dani")
	if err != nil || b.Reprocuras != 2 || b.Raio != 3 || b.TotalPlano <= antes.TotalPlano || b.Verificadas != antes.Verificadas+1 {
		t.Fatalf("reprocurar com raio: %+v %v", b, err)
	}
	// achou: não reprocura mais
	if _, err := perdidos.Verificar(ctx, db, n.ID, 1231, true, "Bia"); err != nil {
		t.Fatal(err)
	}
	if _, err := perdidos.Reprocurar(ctx, db, n.ID, "", "Caio"); erros.Como(err).Codigo != erros.RegraNegocio {
		t.Fatalf("encontrado não reprocura: %v", err)
	}
	// extraviado com outra busca ativa do mesmo processo: recusa
	m, _ := perdidos.Criar(ctx, db, 55502, 2020, 1234, 1, "Ana")
	esgotar(t, db, m.ID)
	if _, err := perdidos.Criar(ctx, db, 55502, 2020, 1234, 1, "Ana"); err != nil {
		t.Fatal(err)
	}
	if _, err := perdidos.Reprocurar(ctx, db, m.ID, "", "Caio"); erros.Como(err).Codigo != erros.Duplicado {
		t.Fatalf("busca ativa duplicada: %v", err)
	}
}

// Auditoria P2: o conjunto de caixas vem em faixas; a consulta de existência precisa bater caixa a caixa.
func TestCaixasExistentesPorFaixas(t *testing.T) {
	db := testsupport.Banco(t)
	if _, err := db.Exec(`TRUNCATE caixas CASCADE`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO caixas (numero) SELECT g FROM generate_series(1, 50) g UNION ALL SELECT g FROM generate_series(60, 61) g UNION ALL SELECT 100`); err != nil {
		t.Fatal(err)
	}
	existe, err := perdidos.CaixasExistentes(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	for c, esperado := range map[int]bool{0: false, 1: true, 25: true, 50: true, 51: false, 59: false, 60: true, 61: true, 62: false, 99: false, 100: true, 101: false} {
		if existe(c) != esperado {
			t.Errorf("caixa %d: %v", c, !esperado)
		}
	}
}
