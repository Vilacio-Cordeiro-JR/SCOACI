package pendencias_test

import (
	"context"
	"strings"
	"sync"
	"testing"

	"scoaci/internal/model/erros"
	"scoaci/internal/model/pendencias"
	"scoaci/internal/testsupport"
)

var ctx = context.Background()

func TestDeduplicacaoSobConcorrencia(t *testing.T) {
	db := testsupport.Banco(t)
	var wg sync.WaitGroup
	erroCh := make(chan error, 40)
	for i := 0; i < 40; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := pendencias.RegistrarPedidos(ctx, db, pendencias.Desarquivo, "Ana", "lote", []pendencias.Item{{Numero: 777, Ano: 2025}})
			if err != nil {
				erroCh <- err
			}
		}()
	}
	wg.Wait()
	close(erroCh)
	for err := range erroCh {
		t.Fatal(err)
	}
	fila, _ := pendencias.Fila(ctx, db, pendencias.Desarquivo)
	if len(fila) != 1 || fila[0].PedidoVezes != 40 {
		t.Fatalf("40 pedidos simultâneos => 1 registro com pedidoVezes=40; obtido %d registro(s) %+v", len(fila), fila)
	}
	var log int
	_ = db.QueryRow(`SELECT count(*) FROM pendencia_pedidos`).Scan(&log)
	if log != 40 {
		t.Fatalf("cada pedido fica no histórico: %d", log)
	}
}

func TestLoteFIFOCaixaEMensagem(t *testing.T) {
	db := testsupport.Banco(t)
	cx := 12
	r, err := pendencias.RegistrarPedidos(ctx, db, pendencias.Rearquivo, "Ana", "txt", []pendencias.Item{{Numero: 1, Ano: 2024}, {Numero: 2, Ano: 2024, Caixa: &cx}, {Numero: 1, Ano: 2024}})
	if err != nil || r.Novos != 2 || r.Repetidos != 1 {
		t.Fatalf("%+v %v", r, err)
	}
	if m := pendencias.MensagemPedidos("rearquivo", r); m != "2 processo(s) adicionado(s) à fila de rearquivo; 1 já constava(m) na fila e teve(tiveram) o contador de pedidos incrementado!" {
		t.Fatal(m)
	}
	fila, _ := pendencias.Fila(ctx, db, pendencias.Rearquivo)
	if fila[0].Numero != 1 || fila[0].PedidoVezes != 2 || fila[1].Caixa == nil || *fila[1].Caixa != 12 {
		t.Fatalf("FIFO/caixa: %+v", fila)
	}
	// o mesmo processo em OUTRA fila é outro pedido
	if r, _ := pendencias.RegistrarPedidos(ctx, db, pendencias.Desarquivo, "Ana", "lote", []pendencias.Item{{Numero: 1, Ano: 2024}}); r.Novos != 1 {
		t.Fatal("tipos diferentes não se misturam")
	}
}

func TestConfirmarEditarExcluir(t *testing.T) {
	db := testsupport.Banco(t)
	_, _ = pendencias.RegistrarPedidos(ctx, db, pendencias.Rearquivo, "Ana", "lote", []pendencias.Item{{Numero: 10, Ano: 2023}, {Numero: 11, Ano: 2023}})
	fila, _ := pendencias.Fila(ctx, db, pendencias.Rearquivo)
	if err := pendencias.EditarPendente(ctx, db, fila[0].ID, 11, 2023, nil); erros.Como(err).Codigo != erros.Duplicado {
		t.Fatalf("editar para um processo já na fila: %v", err)
	}
	if _, err := pendencias.Confirmar(ctx, db, fila[0].ID, "Bia"); err != nil {
		t.Fatal(err)
	}
	if _, err := pendencias.Confirmar(ctx, db, fila[0].ID, "Bia"); erros.Como(err).Codigo != erros.Desatualizado {
		t.Fatal("confirmar duas vezes")
	}
	l, total, _ := pendencias.Concluidos(ctx, db, pendencias.Rearquivo)
	if total != 1 || l[0].AtendidoPor != "Bia" {
		t.Fatalf("%+v", l)
	}
	if tipo, proc, err := pendencias.Excluir(ctx, db, l[0].ID); err != nil || tipo != "rearquivo" || proc != "10/2023" {
		t.Fatal(tipo, proc, err)
	}
	if _, _, err := pendencias.Excluir(ctx, db, 999999); erros.Como(err).Codigo != erros.NaoEncontrado {
		t.Fatal("excluir inexistente")
	}
}

func TestLerTxtIgualAoGAS(t *testing.T) {
	txt := "Processo   Ano   Local\r\n00123   2024   Caixa: 45\n456   2023   CX 0\nlixo\n789  1800  caixa 3\n\n999   2022   sem caixa\n321   2021   99999"
	itens := pendencias.LerTxt(txt)
	if len(itens) != 4 {
		t.Fatalf("esperava 4 válidos: %+v", itens)
	}
	if itens[0].Numero != 123 || *itens[0].Caixa != 45 || *itens[1].Caixa != 0 || itens[2].Caixa != nil || itens[3].Caixa == nil || *itens[3].Caixa != 99999 {
		t.Fatalf("caixas: %+v", itens)
	}
}

func TestConfirmarTodos(t *testing.T) {
	db := testsupport.Banco(t)
	ctx := context.Background()
	if _, err := pendencias.RegistrarPedidos(ctx, db, pendencias.Rearquivo, "Ana", "lote", []pendencias.Item{{Numero: 10, Ano: 2020}, {Numero: 11, Ano: 2020}}); err != nil {
		t.Fatal(err)
	}
	if _, err := pendencias.RegistrarPedidos(ctx, db, pendencias.Rearquivo, "Bia", "lote", []pendencias.Item{{Numero: 12, Ano: 2020}}); err != nil {
		t.Fatal(err)
	}
	if _, err := pendencias.RegistrarPedidos(ctx, db, pendencias.Desarquivo, "Ana", "lote", []pendencias.Item{{Numero: 13, Ano: 2020}}); err != nil {
		t.Fatal(err)
	}
	// só o que a Ana lançou, só no rearquivo
	l, err := pendencias.ConfirmarTodos(ctx, db, pendencias.Rearquivo, "Ana", "Ana")
	if err != nil || len(l) != 2 || l[0] != "10/2020" || l[1] != "11/2020" {
		t.Fatalf("meus: %v %v", l, err)
	}
	if l, _ = pendencias.ConfirmarTodos(ctx, db, pendencias.Rearquivo, "Ana", "Ana"); len(l) != 0 {
		t.Fatalf("de novo deveria ser vazio: %v", l)
	}
	// fila inteira (Supervisor/ADM): pega o da Bia, não mexe no desarquivo
	if l, _ = pendencias.ConfirmarTodos(ctx, db, pendencias.Rearquivo, "", "Chefe"); len(l) != 1 || l[0] != "12/2020" {
		t.Fatalf("todos: %v", l)
	}
	var abertos int
	_ = db.QueryRowContext(ctx, `SELECT count(*) FROM pendencias WHERE status = 'pendente'`).Scan(&abertos)
	if abertos != 1 {
		t.Fatalf("o desarquivo deveria continuar aberto: %d", abertos)
	}
}

// Desarquivo de processo desarquivado recentemente: entra na fila normalmente, mas vem marcado com o último
// desarquivamento ("há X dias"), e a importação avisa quantos são recentes.
func TestDesarquivoRecenteMarcadoSemImpedir(t *testing.T) {
	db := testsupport.Banco(t)
	itens := []pendencias.Item{{Numero: 10, Ano: 2025}, {Numero: 20, Ano: 2025}, {Numero: 30, Ano: 2025}}
	if _, err := pendencias.RegistrarPedidos(ctx, db, pendencias.Desarquivo, "Ana", "txt", itens); err != nil {
		t.Fatal(err)
	}
	fila, _ := pendencias.Fila(ctx, db, pendencias.Desarquivo)
	for _, r := range fila {
		if r.UltimoDesarq != nil {
			t.Fatal("processo nunca desarquivado não tem marca")
		}
		if _, err := pendencias.Confirmar(ctx, db, r.ID, "Beto"); err != nil {
			t.Fatal(err)
		}
	}
	// 10 foi desarquivado hoje, 20 há 12 dias, 30 há 45 dias (fora da janela de recentes).
	if _, err := db.Exec(`UPDATE pendencias p SET atendido_em = now() - make_interval(days => d.dias)
		FROM processos pr, (VALUES (20::bigint, 12), (30::bigint, 45)) d(num, dias)
		WHERE pr.id = p.processo_id AND pr.numero = d.num`); err != nil {
		t.Fatal(err)
	}
	r, err := pendencias.RegistrarPedidos(ctx, db, pendencias.Desarquivo, "Ana", "txt", append(itens, pendencias.Item{Numero: 40, Ano: 2025}))
	if err != nil || r.Novos != 4 || r.Recentes != 2 {
		t.Fatalf("pedidos de novo entram (não impede) e 2 são recentes: %+v %v", r, err)
	}
	if !strings.Contains(pendencias.MensagemPedidos(pendencias.Desarquivo, r), "2 já foi(ram) desarquivado(s) nos últimos 30 dias") {
		t.Fatalf("mensagem: %s", pendencias.MensagemPedidos(pendencias.Desarquivo, r))
	}
	if !strings.Contains(strings.Join(r.Processos, "|"), "10/2025 · novo · desarquivado hoje") {
		t.Fatalf("auditoria: %v", r.Processos)
	}
	fila, _ = pendencias.Fila(ctx, db, pendencias.Desarquivo)
	dias := map[int64]int{}
	for _, f := range fila {
		if f.UltimoDesarq == nil {
			dias[f.Numero] = -1
			continue
		}
		dias[f.Numero] = f.UltimoDesarq.Dias
		if f.UltimoDesarq.Por != "Beto" {
			t.Fatalf("quem desarquivou: %q", f.UltimoDesarq.Por)
		}
	}
	if dias[10] != 0 || dias[20] != 12 || dias[30] != 45 || dias[40] != -1 {
		t.Fatalf("dias desde o último desarquivo: %v", dias)
	}
	if pendencias.QuandoDias(0) != "hoje" || pendencias.QuandoDias(1) != "ontem" || pendencias.QuandoDias(12) != "há 12 dias" {
		t.Fatal("QuandoDias")
	}
}
