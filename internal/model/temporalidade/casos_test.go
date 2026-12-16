package temporalidade_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"scoaci/internal/model/erros"
	"scoaci/internal/model/temporalidade"
	"scoaci/internal/platform/llm"
	"scoaci/internal/testsupport"
)

const arvoreTeste = `{"cod":"RAIZ","descricao":"Plano","documento":null,"filhos":[
 {"cod":"MEIO","descricao":"Área Meio","documento":null,"filhos":[
  {"cod":"003","descricao":"GESTÃO DE RECURSOS HUMANOS","documento":null,"filhos":[
   {"cod":"003.02","descricao":"Expediente de pessoal","documento":null,"filhos":[
    {"cod":"003.02.07","descricao":"Vida funcional","documento":null,"filhos":[
     {"cod":"003.02.07.002","descricao":"Contrato de estágio","documento":{"prazo_vigencia":"vigência","unidade_atribuicao_arquivistica":1,"eliminacao":true,"obs":"Vigência definida no contrato."},"filhos":[]},
     {"cod":"003.02.07.010","descricao":"Termo de compromisso de estágio","documento":{"prazo_vigencia":"vigência","unidade_atribuicao_arquivistica":5,"eliminacao":true,"obs":null},"filhos":[]},
     {"cod":"003.02.07.020","descricao":"Ficha funcional","documento":{"prazo_vigencia":"vigência","unidade_atribuicao_arquivistica":95,"eliminacao":false,"obs":null},"filhos":[]}
    ]}]}]}]}]}`

func tabela(t *testing.T) *temporalidade.Tabela {
	tb, err := temporalidade.CarregarTabela([]byte(arvoreTeste))
	if err != nil {
		t.Fatal(err)
	}
	return tb
}

func TestTabelaECandidata(t *testing.T) {
	tb := tabela(t)
	d, ok := tb.Doc("003.02.07.002")
	if !ok || tb.Total() != 3 {
		t.Fatalf("tabela: %v %d", ok, tb.Total())
	}
	want := "003.02.07.002 | Contrato de estágio | vigência | 1 | Eliminação | Vigência definida no contrato. | 003 gestão de recursos humanos > Expediente de pessoal > Vida funcional"
	if d.LinhaCandidata() != want {
		t.Fatalf("linha:\n%s\n%s", d.LinhaCandidata(), want)
	}
	if !temporalidade.Obvio("onde guardo o contrato de estágio?", "Contrato de estágio") {
		t.Fatal("acerto óbvio não detectado")
	}
	if temporalidade.Obvio("papel que o estudante assina com a escola e a prefeitura", "Termo de compromisso de estágio") {
		t.Fatal("descrição incomum não é óbvia")
	}
}

func TestMemoriaDeCasos(t *testing.T) {
	db := testsupport.Banco(t)
	ctx := context.Background()
	tb := tabela(t)
	var u, u2 int64
	for _, x := range []struct {
		nome string
		id   *int64
	}{{"Arquivista Teste", &u}, {"Operador Teste", &u2}} {
		if err := db.QueryRowContext(ctx, `INSERT INTO usuarios (nome, cargo_id, senha_hash) SELECT $1, min(id), 'x' FROM cargos RETURNING id`, x.nome).Scan(x.id); err != nil {
			t.Fatal(err)
		}
	}
	codigo := func(err error) string {
		if e := erros.Como(err); e != nil {
			return e.Codigo
		}
		return ""
	}

	// Incoerente: código inexistente ou nome que não bate: nunca guarda.
	r, err := temporalidade.Registrar(ctx, db, tb, temporalidade.Feedback{Descricao: "algo", CodSugerido: "999.99.99.999", TipologiaSugerida: "X", Resultado: "certo"}, u)
	if err != nil || r.Acao != "descartado" {
		t.Fatalf("código inexistente: %+v %v", r, err)
	}
	r, _ = temporalidade.Registrar(ctx, db, tb, temporalidade.Feedback{Descricao: "algo", CodSugerido: "003.02.07.002", TipologiaSugerida: "Ficha funcional", Resultado: "certo"}, u)
	if r.Acao != "descartado" {
		t.Fatalf("nome não bate: %+v", r)
	}
	// Acerto óbvio: descartado.
	r, _ = temporalidade.Registrar(ctx, db, tb, temporalidade.Feedback{Descricao: "contrato de estágio", CodSugerido: "003.02.07.002", TipologiaSugerida: "Contrato de estágio", Resultado: "certo"}, u)
	if r.Acao != "descartado" || !strings.Contains(r.Mensagem, "óbvio") {
		t.Fatalf("acerto óbvio: %+v", r)
	}
	// Acerto relevante: pendente.
	desc := "papel que o estudante assina com a escola e a prefeitura antes de começar"
	r, err = temporalidade.Registrar(ctx, db, tb, temporalidade.Feedback{Descricao: desc, CodSugerido: "003.02.07.010", TipologiaSugerida: "Termo de compromisso de estágio", Resultado: "certo"}, u)
	if err != nil || r.Acao != "pendente" || r.ID == 0 {
		t.Fatalf("acerto relevante: %+v %v", r, err)
	}
	acerto := r.ID
	// Igual, ainda pendente: não duplica.
	r, _ = temporalidade.Registrar(ctx, db, tb, temporalidade.Feedback{Descricao: desc + "!", CodSugerido: "003.02.07.010", TipologiaSugerida: "Termo de compromisso de estágio", Resultado: "certo"}, u2)
	if r.Acao != "repetido" || r.ID != acerto {
		t.Fatalf("pendente repetido: %+v", r)
	}
	// Pendente não entra na memória.
	if l, _ := temporalidade.Lembrar(ctx, db, tb, "estudante assina com a escola", 4); len(l) != 0 {
		t.Fatalf("pendente não pode ser lembrado: %+v", l)
	}
	// Errado exige código existente, diferente e motivo.
	if _, err := temporalidade.Registrar(ctx, db, tb, temporalidade.Feedback{Descricao: desc, CodSugerido: "003.02.07.010", TipologiaSugerida: "Termo de compromisso de estágio", Resultado: "errado", CodCorreto: "003.02.07.010", Motivo: "x"}, u); codigo(err) != erros.DadosInvalidos {
		t.Fatalf("correção igual à sugestão: %v", err)
	}
	if _, err := temporalidade.Registrar(ctx, db, tb, temporalidade.Feedback{Descricao: desc, CodSugerido: "003.02.07.010", TipologiaSugerida: "Termo de compromisso de estágio", Resultado: "errado", CodCorreto: "003.02.07.002"}, u); codigo(err) != erros.DadosInvalidos {
		t.Fatalf("correção sem motivo: %v", err)
	}

	// Arquivista aprova o acerto; agora é lembrado e uma marcação igual só soma confirmação.
	if _, err := temporalidade.Aprovar(ctx, db, tb, acerto, u, temporalidade.Ajuste{}); err != nil {
		t.Fatal(err)
	}
	l, err := temporalidade.Lembrar(ctx, db, tb, "o estudante assina um papel com a escola e a prefeitura", 4)
	if err != nil || len(l) != 1 || l[0].ID != acerto {
		t.Fatalf("lembrar: %+v %v", l, err)
	}
	r, _ = temporalidade.Registrar(ctx, db, tb, temporalidade.Feedback{Descricao: desc, CodSugerido: "003.02.07.010", TipologiaSugerida: "Termo de compromisso de estágio", Resultado: "certo", CasosUsados: []int64{acerto}}, u2)
	if r.Acao != "confirmado" || r.ID != acerto {
		t.Fatalf("confirmação: %+v", r)
	}
	// Resposta baseada no caso lembrado, descrição diferente: novo caso vinculado à origem.
	r, _ = temporalidade.Registrar(ctx, db, tb, temporalidade.Feedback{Descricao: "documento que o aluno estagiário assina com a escola", CodSugerido: "003.02.07.010", TipologiaSugerida: "Termo de compromisso de estágio", Resultado: "certo", CasosUsados: []int64{acerto}}, u2)
	if r.Acao != "pendente" {
		t.Fatalf("vinculado: %+v", r)
	}
	cs, _ := temporalidade.Listar(ctx, db, "pendente", 10)
	if len(cs) != 1 || cs[0].OrigemID != acerto {
		t.Fatalf("origem: %+v", cs)
	}
	if _, err := temporalidade.Rejeitar(ctx, db, cs[0].ID, u); err != nil {
		t.Fatal(err)
	}

	// Correção que contradiz o aprovado: aprovado volta para revisão e sai da memória.
	r, err = temporalidade.Registrar(ctx, db, tb, temporalidade.Feedback{Descricao: "papel que o estudante assina com a escola e a prefeitura", CodSugerido: "003.02.07.010", TipologiaSugerida: "Termo de compromisso de estágio", Resultado: "errado", CodCorreto: "003.02.07.002", Motivo: "é o próprio contrato"}, u2)
	if err != nil || r.Acao != "pendente" {
		t.Fatalf("correção: %+v %v", r, err)
	}
	correcao := r.ID
	rev, _ := temporalidade.Listar(ctx, db, "revisar", 10)
	if len(rev) != 1 || rev[0].ID != acerto || !strings.Contains(rev[0].RevisarMotivo, "#") {
		t.Fatalf("revisão: %+v", rev)
	}
	if l, _ := temporalidade.Lembrar(ctx, db, tb, "estudante assina papel com a escola e a prefeitura", 4); len(l) != 0 {
		t.Fatalf("caso em revisão não pode ser lembrado: %+v", l)
	}
	// Arquivista corrige a correção (motivo) e aprova; correções têm prioridade na lembrança.
	c, err := temporalidade.Aprovar(ctx, db, tb, correcao, u, temporalidade.Ajuste{Motivo: "Estágio formalizado por contrato"})
	if err != nil || c.Status != "aprovado" || c.Motivo != "Estágio formalizado por contrato" || c.RevisadoPor == "" || c.RevisadoEm == nil {
		t.Fatalf("aprovar correção: %+v %v", c, err)
	}
	if _, err := temporalidade.Aprovar(ctx, db, tb, acerto, u, temporalidade.Ajuste{}); err != nil { // mantém o antigo
		t.Fatal(err)
	}
	l, _ = temporalidade.Lembrar(ctx, db, tb, "papel que o estudante assina com a escola e a prefeitura", 4)
	if len(l) != 2 || l[0].ID != correcao {
		t.Fatalf("correção primeiro: %+v", l)
	}
	if _, err := temporalidade.Aprovar(ctx, db, tb, acerto, u, temporalidade.Ajuste{}); codigo(err) != erros.RegraNegocio {
		t.Fatalf("aprovado sem revisão não volta a ser aprovado: %v", err)
	}
	// Ajuste do arquivista pode trocar a tipologia de um acerto (vira correção).
	r, _ = temporalidade.Registrar(ctx, db, tb, temporalidade.Feedback{Descricao: "registro com todo o histórico do servidor", CodSugerido: "003.02.07.002", TipologiaSugerida: "Contrato de estágio", Resultado: "certo"}, u)
	if _, err := temporalidade.Aprovar(ctx, db, tb, r.ID, u, temporalidade.Ajuste{CodCorreto: "003.02.07.020"}); codigo(err) != erros.DadosInvalidos {
		t.Fatalf("troca sem motivo: %v", err)
	}
	c, err = temporalidade.Aprovar(ctx, db, tb, r.ID, u, temporalidade.Ajuste{CodCorreto: "003.02.07.020", Motivo: "histórico funcional é a ficha"})
	if err != nil || c.Resultado != "errado" || c.CodFinal() != "003.02.07.020" || c.TipologiaFinal() != "Ficha funcional" {
		t.Fatalf("ajuste: %+v %v", c, err)
	}
	cont, _ := temporalidade.Contagens(ctx, db)
	if cont["aprovado"] != 3 || cont["rejeitado"] != 1 || cont["pendente"] != 0 {
		t.Fatalf("contagens: %v", cont)
	}

	// Limite por usuário por hora.
	for i := 0; ; i++ {
		_, err := temporalidade.Registrar(ctx, db, tb, temporalidade.Feedback{Descricao: fmt.Sprintf("registro item%d variante%d", i, i), CodSugerido: "003.02.07.020", TipologiaSugerida: "Ficha funcional", Resultado: "certo", Ambigua: true}, u2)
		if codigo(err) == erros.LimiteExcedido {
			break
		}
		if err != nil || i > temporalidade.MaxFeedbackHora {
			t.Fatalf("limite não aplicado (i=%d): %v", i, err)
		}
	}
}

func TestAnexarMemoria(t *testing.T) {
	tb := tabela(t)
	msgs := []llm.Mensagem{{Role: "system", Content: "S"}, {Role: "user", Content: "pergunta\n\nCANDIDATAS\n(nenhuma encontrada pela busca local)"}}
	l := []temporalidade.Lembrado{{Caso: temporalidade.Caso{ID: 7, Descricao: "papel do estagiário", CodSugerido: "003.02.07.010", TipologiaSugerida: "Termo de compromisso de estágio", CodCorreto: "003.02.07.002", TipologiaCorreta: "Contrato de estágio", Resultado: "errado", Motivo: "é o contrato"}}}
	out := temporalidade.AnexarMemoria(msgs, l, tb)
	if len(out) != 3 || out[1].Role != "system" || !strings.Contains(out[1].Content, "caso semelhante") {
		t.Fatalf("prompt de memória: %+v", out)
	}
	u := out[2].Content
	if strings.Contains(u, "(nenhuma") || !strings.Contains(u, "CANDIDATAS\n003.02.07.002 | Contrato de estágio") ||
		!strings.Contains(u, "caso #7") || !strings.Contains(u, "CORREÇÃO") {
		t.Fatalf("mensagem: %s", u)
	}
	if got := temporalidade.AnexarMemoria(msgs[:1], l, tb); len(got) != 1 {
		t.Fatal("sem pergunta não mexe")
	}
}
