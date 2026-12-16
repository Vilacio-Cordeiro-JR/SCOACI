package ordens_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"scoaci/internal/model/comum"
	"scoaci/internal/model/erros"
	"scoaci/internal/model/ordens"
	"scoaci/internal/testsupport"
)

var ctx = context.Background()

func TestCodigoEPrioridade(t *testing.T) {
	d := time.Date(2026, 12, 3, 10, 0, 0, 0, comum.Fuso)
	if c := ordens.CodigoOS(7, d, 4, "Supervisor"); c != "007-031226-402" {
		t.Fatal(c)
	}
	if c := ordens.CodigoOS(1234, d, 1, "Digitalizador"); c != "1234-031226-105" {
		t.Fatal(c)
	}
	for v, esp := range map[any]int{"": 2, 3.0: 3, "5": 5, "Alta": 3, "Crítica": 5} {
		if p, err := ordens.Prioridade(v); err != nil || p != esp {
			t.Fatalf("%v => %d %v", v, p, err)
		}
	}
	if _, err := ordens.Prioridade(9); err == nil {
		t.Fatal("prioridade 9")
	}
}

func TestFilaPesoPrioridadeAntiguidade(t *testing.T) {
	base := time.Now()
	l := []ordens.OS{
		{ID: 1, Status: ordens.Concluida, AtualizadoEm: base},
		{ID: 2, Status: ordens.Pendente, SolicitantePeso: 1, Prioridade: 5, CriadoEm: base},
		{ID: 3, Status: ordens.Pendente, SolicitantePeso: 3, Prioridade: 1, CriadoEm: base},
		{ID: 4, Status: ordens.Agendada, SolicitantePeso: 2, Prioridade: 3, CriadoEm: base.Add(-time.Hour)},
		{ID: 5, Status: ordens.Andamento, SolicitantePeso: 2, Prioridade: 3, CriadoEm: base.Add(-2 * time.Hour)},
	}
	for i := 0; i < len(l); i++ {
		for j := i + 1; j < len(l); j++ {
			if ordens.CompararFila(l[j], l[i]) {
				l[i], l[j] = l[j], l[i]
			}
		}
	}
	ids := []int64{}
	for _, o := range l {
		ids = append(ids, o.ID)
	}
	if got := ids; got[0] != 3 || got[1] != 5 || got[2] != 4 || got[3] != 2 || got[4] != 1 {
		t.Fatalf("ordem da fila: %v (esperado 3,5,4,2,1)", got)
	}
}

func TestCicloDeVidaEVisibilidade(t *testing.T) {
	db := testsupport.Banco(t)
	ana := testsupport.Sessao(testsupport.CriarUsuario(t, db, "Ana", "Operador", "Senha-Teste-1"))
	sup := testsupport.Sessao(testsupport.CriarUsuario(t, db, "Sid", "Supervisor", "Senha-Teste-1"))
	adm := testsupport.Sessao(testsupport.CriarUsuario(t, db, "Chefe", "ADM", "Senha-Teste-1"))

	cod, criada, err := ordens.Abrir(ctx, db, ordens.Autor{Nome: "Ana", Cargo: "Operador"}, ordens.Dados{Classe: "Higienização", Descricao: "Caixas 10-20", Prioridade: 3, Destinos: []string{"Supervisor"}}, nil)
	if err != nil || !criada || !strings.HasPrefix(cod, "001-") || !strings.HasSuffix(cod, "-305") {
		t.Fatal(cod, err)
	}
	if _, _, err := ordens.Abrir(ctx, db, ordens.Autor{Nome: "Ana", Cargo: "Operador"}, ordens.Dados{Classe: "", Descricao: "x"}, nil); erros.Como(err).Codigo != erros.DadosInvalidos {
		t.Fatal("classe obrigatória")
	}
	outro := testsupport.Sessao(testsupport.CriarUsuario(t, db, "Bia", "Operador", "Senha-Teste-1"))
	if l, _ := ordens.Listar(ctx, db, outro); len(l) != 0 {
		t.Fatal("OS direcionada ao Supervisor não aparece para outro Operador")
	}
	la, _ := ordens.Listar(ctx, db, ana)
	if len(la) != 1 || la[0].PodeAgir || la[0].PosicaoFila != 1 {
		t.Fatalf("autora vê mas não age: %+v", la)
	}
	id := la[0].ID
	atender := func(s interface{ GetNome() string }) {}
	_ = atender
	_, _, err = ordens.Transicionar(ctx, db, id, "Ana", func(o ordens.OS) (ordens.Transicao, error) {
		if err := ordens.ExigirDestino(o, ana); err != nil {
			return ordens.Transicao{}, err
		}
		return ordens.Transicao{}, nil
	})
	if erros.Como(err).Codigo != erros.SemPermissao {
		t.Fatalf("Operador não atende OS do Supervisor: %v", err)
	}
	texto, _, err := ordens.Transicionar(ctx, db, id, sup.Nome, func(o ordens.OS) (ordens.Transicao, error) {
		if err := ordens.ExigirStatus(o, "atender", ordens.Pendente, ordens.Agendada); err != nil {
			return ordens.Transicao{}, err
		}
		return ordens.Transicao{Acao: "Atendimento iniciado", Para: ordens.Andamento, Campos: map[string]any{"status": ordens.Andamento, "atendido_por": sup.Nome, "atendido_em": time.Now()},
			Texto: "Atendimento da OS {codigo} iniciado."}, nil
	})
	if err != nil || texto != "Atendimento da OS "+cod+" iniciado." {
		t.Fatal(texto, err)
	}
	_, _, err = ordens.Transicionar(ctx, db, id, adm.Nome, func(o ordens.OS) (ordens.Transicao, error) {
		return ordens.Transicao{}, ordens.ExigirStatus(o, "recusar", ordens.Pendente, ordens.Agendada)
	})
	if n := erros.Como(err); n == nil || n.Codigo != erros.Desatualizado || !strings.Contains(n.Mensagem, "\"Em Andamento\" por Sid") {
		t.Fatalf("estado mudou: %v", err)
	}
	l, _ := ordens.Listar(ctx, db, adm)
	if len(l[0].Historico) != 2 || l[0].Historico[1].De != "Pendente" || l[0].Historico[1].Para != "Em Andamento" {
		t.Fatalf("histórico: %+v", l[0].Historico)
	}
	if _, err := ordens.Excluir(ctx, db, id); err != nil {
		t.Fatal(err)
	}
}

func TestRecorrentesSlotsEIdempotencia(t *testing.T) {
	db := testsupport.Banco(t)
	testsupport.CriarUsuario(t, db, "Chefe", "ADM", "Senha-Teste-1")
	agora := time.Date(2026, 12, 3, 9, 10, 0, 0, comum.Fuso) // quinta (4)
	comum.Agora = func() time.Time { return agora }
	defer func() { comum.Agora = time.Now }()
	if _, _, err := ordens.SalvarRecorrente(ctx, db, ordens.DadosRec{Nome: "Ronda", Classe: "Vistoria", Descricao: "Ronda", Prioridade: 2,
		Horarios: []string{"09:00", "08:00", "09:00", "23:59"}, Dias: []float64{4, 1}, Ativo: true}, ordens.Autor{Nome: "Chefe", Cargo: "ADM"}); err != nil {
		t.Fatal(err)
	}
	_, _ = db.Exec(`UPDATE os_recorrentes SET ativo_desde = $1`, agora.Add(-24*time.Hour))
	m, _ := ordens.ListarRecorrentes(ctx, db, false)
	if strings.Join(m[0].Horarios, ",") != "08:00,09:00,23:59" || len(m[0].Dias) != 2 {
		t.Fatalf("horários ordenados e sem repetição: %+v", m[0])
	}
	if s := ordens.SlotsDevidos(m[0], agora); len(s) != 2 {
		t.Fatalf("08:00 e 09:00 devidos às 09:10: %+v", s)
	}
	c1, err := ordens.GerarDevidas(ctx, db)
	if err != nil || len(c1) != 2 {
		t.Fatal(c1, err)
	}
	c2, _ := ordens.GerarDevidas(ctx, db)
	if len(c2) != 0 {
		t.Fatal("rodar de novo NÃO pode duplicar")
	}
	if _, err := ordens.ValidarHorarios([]string{"25:00"}); err == nil {
		t.Fatal("horário inválido")
	}
	if _, err := ordens.ValidarDias([]float64{7}); err == nil {
		t.Fatal("dia inválido")
	}
}

// Auditoria O1: duas execuções simultâneas da mesma ocorrência recorrente criam UMA OS e nenhuma dá erro.
func TestOcorrenciaRecorrenteConcorrente(t *testing.T) {
	db := testsupport.Banco(t)
	if _, _, err := ordens.SalvarRecorrente(ctx, db, ordens.DadosRec{Nome: "Limpeza", Classe: "Higienização", Descricao: "Rotina", Prioridade: 3,
		Horarios: []string{"07:30"}, Dias: []float64{1}, Ativo: true}, ordens.Autor{Nome: "Sistema", Cargo: "ADM"}); err != nil {
		t.Fatal(err)
	}
	m, _ := ordens.ListarRecorrentes(ctx, db, false)
	rec := &ordens.Recorrencia{ID: m[0].ID, Nome: "Limpeza", Rotulo: "07:30", Chave: "teste-concorrencia-1", Quando: time.Now()}
	d := ordens.Dados{Classe: "Higienização", Descricao: "Rotina", Prioridade: 3, Destinos: []string{"Supervisor"}}
	type res struct {
		criada bool
		err    error
	}
	saida := make(chan res, 4)
	for i := 0; i < 4; i++ {
		go func() {
			_, criada, err := ordens.Abrir(ctx, db, ordens.Autor{Nome: "Sistema", Cargo: "ADM"}, d, rec)
			saida <- res{criada, err}
		}()
	}
	criadas := 0
	for i := 0; i < 4; i++ {
		r := <-saida
		if r.err != nil {
			t.Fatalf("execução concorrente com erro: %v", r.err)
		}
		if r.criada {
			criadas++
		}
	}
	var n int
	_ = db.QueryRow(`SELECT count(*) FROM ordens_servico WHERE ocorrencia_chave = $1`, rec.Chave).Scan(&n)
	if criadas != 1 || n != 1 {
		t.Fatalf("esperava 1 OS, criadas=%d no banco=%d", criadas, n)
	}
}
