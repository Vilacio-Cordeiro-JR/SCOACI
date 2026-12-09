package mapa_test

import (
	"context"
	"testing"

	"scoaci/internal/model/caixas"
	"scoaci/internal/model/erros"
	"scoaci/internal/model/mapa"
	"scoaci/internal/testsupport"
)

func TestEstantesDoMapa(t *testing.T) {
	db := testsupport.Banco(t)
	ctx := context.Background()
	s6, _ := caixas.SalvarSetor(ctx, db, 0, "Prateleira 06", "", "", 0)
	s7, _ := caixas.SalvarSetor(ctx, db, 0, "Prateleira 07", "", "", 0)
	s8, _ := caixas.SalvarSetor(ctx, db, 0, "Prateleira 08", "", "", 0)

	codigo := func(err error) string {
		if e := erros.Como(err); e != nil {
			return e.Codigo
		}
		return ""
	}
	if err := mapa.Salvar(ctx, db, 1, "x99", []mapa.Item{{SetorID: s6}}); codigo(err) != erros.DadosInvalidos {
		t.Fatalf("estante inexistente: %v", err)
	}
	if err := mapa.Salvar(ctx, db, 1, "d01", []mapa.Item{{SetorID: s6}, {SetorID: s7}, {SetorID: s8}}); codigo(err) != erros.DadosInvalidos {
		t.Fatalf("mais de 2 setores: %v", err)
	}
	if err := mapa.Salvar(ctx, db, 1, "d01", []mapa.Item{{SetorID: s6}, {SetorID: s6}}); codigo(err) != erros.DadosInvalidos {
		t.Fatalf("setor repetido: %v", err)
	}
	if err := mapa.Salvar(ctx, db, 1, "d01", []mapa.Item{{SetorID: 9999}}); codigo(err) != erros.NaoEncontrado {
		t.Fatalf("setor inexistente: %v", err)
	}
	// sigla em branco: sugere pelo nome; sigla informada: maiúsculas
	if err := mapa.Salvar(ctx, db, 1, "d01", []mapa.Item{{SetorID: s6}, {SetorID: s7, Sigla: " pr7 "}}); err != nil {
		t.Fatal(err)
	}
	at, _ := mapa.Atribuicoes(ctx, db, 1)
	if l := at["d01"]; len(l) != 2 || l[0] != s6 || l[1] != s7 {
		t.Fatalf("atribuições: %v", at)
	}
	l, _ := caixas.Setores(ctx, db)
	siglas := map[string]string{}
	for _, s := range l {
		siglas[s.Nome] = s.Sigla
	}
	if siglas["Prateleira 06"] != "P06" || siglas["Prateleira 07"] != "PR7" {
		t.Fatalf("siglas: %v", siglas)
	}
	// trocar e esvaziar
	if err := mapa.Salvar(ctx, db, 1, "d01", []mapa.Item{{SetorID: s8, Sigla: "X"}}); err != nil {
		t.Fatal(err)
	}
	if at, _ = mapa.Atribuicoes(ctx, db, 1); len(at["d01"]) != 1 || at["d01"][0] != s8 {
		t.Fatalf("troca: %v", at)
	}
	if err := mapa.Salvar(ctx, db, 1, "d01", nil); err != nil {
		t.Fatal(err)
	}
	if at, _ = mapa.Atribuicoes(ctx, db, 1); len(at) != 0 {
		t.Fatalf("estante deveria ficar vazia: %v", at)
	}
	// 2º andar: estantes próprias, independentes do 1º
	if err := mapa.Salvar(ctx, db, 2, "d01", []mapa.Item{{SetorID: s6}}); erros.Como(err) == nil {
		t.Fatal("d01 não existe no 2º andar")
	}
	if err := mapa.Salvar(ctx, db, 2, "u01", []mapa.Item{{SetorID: s6}}); err != nil {
		t.Fatal(err)
	}
	if at2, _ := mapa.Atribuicoes(ctx, db, 2); len(at2["u01"]) != 1 {
		t.Fatalf("2º andar: %v", at2)
	}
	if at1, _ := mapa.Atribuicoes(ctx, db, 1); len(at1) != 0 {
		t.Fatalf("1º andar não deveria mudar: %v", at1)
	}
	_ = mapa.Salvar(ctx, db, 2, "u01", nil)
	// excluir o setor tira ele do mapa
	_ = mapa.Salvar(ctx, db, 1, "c01", []mapa.Item{{SetorID: s7}})
	if _, _, err := caixas.ExcluirSetor(ctx, db, s7); err != nil {
		t.Fatal(err)
	}
	if at, _ = mapa.Atribuicoes(ctx, db, 1); len(at) != 0 {
		t.Fatalf("setor excluído continua no mapa: %v", at)
	}
}

func TestSiglaPadrao(t *testing.T) {
	for nome, esperado := range map[string]string{"Prateleira 07": "P07", "Arquivo Geral": "AG", "estante 12 b": "E12B", "Setor de Obras Públicas 2020": "SDOP2020"} {
		if s := mapa.SiglaPadrao(nome); s != esperado {
			t.Errorf("%q: %q (esperado %q)", nome, s, esperado)
		}
	}
}
