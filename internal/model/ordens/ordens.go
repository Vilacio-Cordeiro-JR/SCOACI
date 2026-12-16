// Package ordens é o Model das Ordens de Serviço e das OS recorrentes (OS.js e OSRecorrentes.js do GAS).
//
// Fila: (1) peso ATUAL do cargo de quem abriu (ADM > Supervisor > Operador); (2) prioridade 1-5; (3) mais antiga primeiro.
// Abertas primeiro; fechadas depois, da mais recente para a mais antiga (até 200 por usuário).
package ordens

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"scoaci/internal/model/acesso"
	"scoaci/internal/model/comum"
	"scoaci/internal/model/erros"
	"scoaci/internal/platform/database"
)

const (
	Pendente    = "pendente"
	Agendada    = "agendada"
	Andamento   = "em_andamento"
	Concluida   = "concluida"
	Recusada    = "recusada"
	MaxClasse   = 80
	MaxDescr    = 1500
	MinJust     = 5
	MaxJust     = 500
	MaxObs      = 300
	MaxFechadas = 200
)

// Rotulo: códigos do banco -> textos exibidos pelo front (idênticos ao GAS).
var Rotulo = map[string]string{Pendente: "Pendente", Agendada: "Agendada", Andamento: "Em Andamento", Concluida: "Concluída", Recusada: "Recusada"}

var Prioridades = map[int]string{1: "Baixa", 2: "Média", 3: "Alta", 4: "Urgente", 5: "Crítica"}

var codigoCargo = map[string]string{"ADM": "01", "Administrador": "01", "Supervisor": "02", "Solicitante": "03", "Operador": "05", "Operacional": "05"}

func Aberta(status string) bool {
	return status == Pendente || status == Agendada || status == Andamento
}

// Prioridade aceita 1..5 ou o rótulo legado ("Alta").
func Prioridade(v any) (int, error) {
	s := strings.TrimSpace(comum.Texto(v))
	if s == "" {
		return 2, nil
	}
	n, err := strconv.Atoi(s)
	if err != nil {
		if f, e2 := strconv.ParseFloat(s, 64); e2 == nil {
			n, err = int(f), nil
		}
	}
	if err != nil {
		for k, r := range Prioridades {
			if r == s {
				n, err = k, nil
			}
		}
	}
	if err != nil || n < 1 || n > 5 {
		return 0, erros.Novo(erros.DadosInvalidos, "Prioridade inválida. Use um valor de 1 a 5.")
	}
	return n, nil
}

// CodigoOS: SEQ-DDMMAA-PRR (P = prioridade, RR = código do cargo de quem abriu).
func CodigoOS(seq int, data time.Time, prioridade int, cargo string) string {
	cc, ok := codigoCargo[cargo]
	if !ok {
		cc = "05"
	}
	return fmt.Sprintf("%03d-%s-%d%s", seq, data.In(comum.Fuso).Format("020106"), prioridade, cc)
}

type Evento struct {
	TS      time.Time
	Usuario string
	Acao    string
	De      string
	Para    string
	Obs     string
}

type OS struct {
	ID               int64
	Codigo           string
	Sequencial       int
	Classe           string
	Descricao        string
	Prioridade       int
	Status           string
	SolicitanteNome  string
	SolicitanteCargo string
	SolicitantePeso  int
	Destinos         []string
	AtendidoPor      string
	AtendidoEm       *time.Time
	AgendadoPara     *time.Time
	AgendadoPor      string
	AgendadoObs      string
	RecusadoPor      string
	RecusadoEm       *time.Time
	Justificativa    string
	ConcluidoPor     string
	ConcluidoEm      *time.Time
	RecorrenteID     int64
	RecorrenteNome   string
	Ocorrencia       string
	CriadoEm         time.Time
	AtualizadoEm     time.Time
	Historico        []Evento
	PodeAgir         bool
	PosicaoFila      int // 0 = fora da fila (fechada)
	Comentarios      int
}

const selOS = `SELECT o.id, o.codigo, o.sequencial, o.classe_servico, o.descricao, o.prioridade, o.status, o.solicitante_nome, o.solicitante_cargo,
	COALESCE(c.peso, CASE WHEN o.solicitante_cargo = 'Administrador' THEN 3 ELSE 1 END), array_to_json(o.destinos)::text,
	COALESCE(o.atendido_por,''), o.atendido_em, o.agendado_para, COALESCE(o.agendado_por,''), COALESCE(o.agendado_obs,''),
	COALESCE(o.recusado_por,''), o.recusado_em, COALESCE(o.justificativa_recusa,''), COALESCE(o.concluido_por,''), o.concluido_em,
	COALESCE(o.recorrente_id, 0), COALESCE(o.recorrente_nome,''), COALESCE(o.ocorrencia,''), o.criado_em, o.atualizado_em,
	(SELECT count(*) FROM os_comentarios k WHERE k.os_id = o.id)
	FROM ordens_servico o LEFT JOIN cargos c ON c.nome = o.solicitante_cargo`

func nt(n sql.NullTime) *time.Time {
	if n.Valid {
		t := n.Time
		return &t
	}
	return nil
}

func scanOS(s interface{ Scan(...any) error }) (OS, error) {
	var o OS
	var dest string
	var at, ag, rc, cc sql.NullTime
	err := s.Scan(&o.ID, &o.Codigo, &o.Sequencial, &o.Classe, &o.Descricao, &o.Prioridade, &o.Status, &o.SolicitanteNome, &o.SolicitanteCargo,
		&o.SolicitantePeso, &dest, &o.AtendidoPor, &at, &ag, &o.AgendadoPor, &o.AgendadoObs, &o.RecusadoPor, &rc, &o.Justificativa,
		&o.ConcluidoPor, &cc, &o.RecorrenteID, &o.RecorrenteNome, &o.Ocorrencia, &o.CriadoEm, &o.AtualizadoEm, &o.Comentarios)
	o.Destinos = jsonLista(dest)
	o.AtendidoEm, o.AgendadoPara, o.RecusadoEm, o.ConcluidoEm = nt(at), nt(ag), nt(rc), nt(cc)
	return o, err
}

var reItem = regexp.MustCompile(`"((?:[^"\\]|\\.)*)"`)

func jsonLista(s string) []string {
	out := []string{}
	for _, m := range reItem.FindAllStringSubmatch(s, -1) {
		v, err := strconv.Unquote(`"` + m[1] + `"`)
		if err != nil {
			v = m[1]
		}
		out = append(out, v)
	}
	return out
}

func arrayPG(l []string) string {
	q := make([]string, len(l))
	for i, s := range l {
		q[i] = `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s) + `"`
	}
	return "{" + strings.Join(q, ",") + "}"
}

// CompararFila: comparador idêntico ao compararFilaOS_ do GAS.
func CompararFila(a, b OS) bool {
	aa, ab := Aberta(a.Status), Aberta(b.Status)
	if aa != ab {
		return aa
	}
	if !aa {
		return a.AtualizadoEm.After(b.AtualizadoEm)
	}
	if a.SolicitantePeso != b.SolicitantePeso {
		return a.SolicitantePeso > b.SolicitantePeso
	}
	if a.Prioridade != b.Prioridade {
		return a.Prioridade > b.Prioridade
	}
	if !a.CriadoEm.Equal(b.CriadoEm) {
		return a.CriadoEm.Before(b.CriadoEm)
	}
	return a.Sequencial < b.Sequencial
}

func Visivel(o OS, s *acesso.Sessao) bool {
	return len(o.Destinos) == 0 || s.Admin || contem(o.Destinos, s.Cargo) || o.SolicitanteNome == s.Nome
}

func PodeAgir(o OS, s *acesso.Sessao) bool {
	return len(o.Destinos) == 0 || s.Admin || contem(o.Destinos, s.Cargo)
}

func contem(l []string, v string) bool {
	for _, x := range l {
		if x == v {
			return true
		}
	}
	return false
}

// carregar lê OS (abertas + fechadas recentes) com histórico.
func carregar(ctx context.Context, ex database.Executor, soAbertas bool) ([]OS, error) {
	q := selOS + ` WHERE o.aberta`
	if !soAbertas {
		q = selOS + ` WHERE o.aberta OR o.id IN (SELECT id FROM ordens_servico WHERE NOT aberta ORDER BY atualizado_em DESC LIMIT 1000)`
	}
	rows, err := ex.QueryContext(ctx, q)
	if err != nil {
		return nil, err
	}
	var lista []OS
	idx := map[int64]int{}
	for rows.Next() {
		o, err := scanOS(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		idx[o.ID] = len(lista)
		lista = append(lista, o)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(lista) > 0 {
		ev, err := ex.QueryContext(ctx, `SELECT os_id, criado_em, usuario, acao, status_de, status_para, observacao FROM os_eventos
			WHERE os_id IN (SELECT o.id FROM ordens_servico o WHERE o.aberta OR NOT $1) ORDER BY id`, soAbertas)
		if err != nil {
			return nil, err
		}
		defer ev.Close()
		for ev.Next() {
			var id int64
			var e Evento
			if err := ev.Scan(&id, &e.TS, &e.Usuario, &e.Acao, &e.De, &e.Para, &e.Obs); err != nil {
				return nil, err
			}
			if i, ok := idx[id]; ok {
				lista[i].Historico = append(lista[i].Historico, e)
			}
		}
	}
	sort.SliceStable(lista, func(i, j int) bool { return CompararFila(lista[i], lista[j]) })
	return lista, nil
}

// ParaSessao filtra visibilidade, numera a fila (só entre as visíveis) e marca PodeAgir.
func ParaSessao(bruta []OS, s *acesso.Sessao) []OS {
	var out []OS
	pos, fechadas := 0, 0
	for _, o := range bruta {
		if !Visivel(o, s) {
			continue
		}
		o.PodeAgir = PodeAgir(o, s)
		if Aberta(o.Status) {
			pos++
			o.PosicaoFila = pos
		} else {
			o.PosicaoFila = 0
			fechadas++
			if fechadas > MaxFechadas {
				continue
			}
		}
		out = append(out, o)
	}
	return out
}

func Listar(ctx context.Context, ex database.Executor, s *acesso.Sessao) ([]OS, error) {
	b, err := carregar(ctx, ex, false)
	if err != nil {
		return nil, err
	}
	return ParaSessao(b, s), nil
}

func Abertas(ctx context.Context, ex database.Executor) ([]OS, error) { return carregar(ctx, ex, true) }

// ----------------------------------------------------------------- Abertura

type Dados struct {
	Classe     any
	Descricao  any
	Prioridade any
	Destinos   []string
}

type Autor struct{ Nome, Cargo string }

type Recorrencia struct {
	ID     int64
	Nome   string
	Rotulo string    // "07:30" ou "Manual"
	Chave  string    // idempotência (vazio = sempre cria)
	Quando time.Time // slot
}

// Abrir cria a OS (manual ou recorrente). Com Recorrencia.Chave repetida não cria nada (criada=false).
func Abrir(ctx context.Context, db *sql.DB, autor Autor, d Dados, rec *Recorrencia) (codigo string, criada bool, err error) {
	classe, err := comum.TextoObrigatorio(d.Classe, "A classe do serviço", MaxClasse)
	if err != nil {
		return "", false, err
	}
	descr, err := comum.TextoObrigatorio(d.Descricao, "A descrição", MaxDescr)
	if err != nil {
		return "", false, err
	}
	prio, err := Prioridade(d.Prioridade)
	if err != nil {
		return "", false, err
	}
	destinos, err := acesso.ValidarDestinos(ctx, db, d.Destinos)
	if err != nil {
		return "", false, err
	}
	err = database.Transacao(ctx, db, func(tx *sql.Tx) error {
		if rec != nil && rec.Chave != "" {
			// Duas execuções do cron ao mesmo tempo: a trava faz a segunda esperar a primeira e então ver
			// que a ocorrência já existe (auditoria O1).
			if err := database.Bloquear(ctx, tx, "os-ocorrencia:"+rec.Chave); err != nil {
				return err
			}
			var existe bool
			if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM ordens_servico WHERE ocorrencia_chave = $1)`, rec.Chave).Scan(&existe); err != nil {
				return err
			}
			if existe {
				criada = false
				return nil
			}
		}
		var seq int
		if err := tx.QueryRowContext(ctx, `UPDATE os_sequencias SET ultimo = ultimo + 1 WHERE chave = 0 RETURNING ultimo`).Scan(&seq); err != nil {
			return err
		}
		agora := comum.Agora()
		codigo = CodigoOS(seq, agora, prio, autor.Cargo)
		var recID, recNome, recRot, recChave any
		usuarioEv, obs := autor.Nome, fmt.Sprintf("Prioridade %d (%s)", prio, Prioridades[prio])
		if rec != nil {
			recID, recNome, recRot = rec.ID, rec.Nome, rec.Rotulo
			if rec.Chave != "" {
				recChave = rec.Chave
			}
			usuarioEv = "Sistema (recorrente)"
			obs = fmt.Sprintf("Gerada automaticamente: \"%s\" às %s", rec.Nome, rec.Rotulo)
		}
		var id int64
		err := tx.QueryRowContext(ctx, `INSERT INTO ordens_servico (codigo, sequencial, classe_servico, descricao, prioridade, solicitante_nome, solicitante_cargo,
			destinos, recorrente_id, recorrente_nome, ocorrencia, ocorrencia_chave, criado_em, atualizado_em)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8::text[],$9,$10,$11,$12,$13,$13) RETURNING id`,
			codigo, seq, classe, descr, prio, autor.Nome, autor.Cargo, arrayPG(destinos), recID, recNome, recRot, recChave, agora).Scan(&id)
		if erros.ViolouUnicidade(err, "ocorrencia_chave") {
			// Depois de um erro a transação do PostgreSQL fica abortada: não dá para "fingir sucesso" aqui
			// dentro. Desfaz a transação e trata como "já existia" fora dela.
			return errOcorrenciaExistente
		}
		if err != nil {
			return err
		}
		criada = true
		_, err = tx.ExecContext(ctx, `INSERT INTO os_eventos (os_id, acao, status_de, status_para, usuario, observacao) VALUES ($1,'Abertura','',$2,$3,$4)`,
			id, Rotulo[Pendente], usuarioEv, obs)
		return err
	})
	if errors.Is(err, errOcorrenciaExistente) {
		return "", false, nil
	}
	return codigo, criada, err
}

var errOcorrenciaExistente = errors.New("ordens: ocorrência recorrente já criada")

// ----------------------------------------------------------------- Transições

type Transicao struct {
	Campos map[string]any // coluna -> valor
	Acao   string
	Para   string
	Obs    string
	Texto  string // mensagem ao usuário ({codigo})
	Log    string // auditoria ({codigo})
}

// Transicionar relê a OS com lock, valida via fn e grava + evento. Devolve (texto, log) com o código aplicado.
func Transicionar(ctx context.Context, db *sql.DB, id int64, usuario string, fn func(o OS) (Transicao, error)) (string, string, error) {
	var texto, log string
	err := database.Transacao(ctx, db, func(tx *sql.Tx) error {
		o, err := scanOS(tx.QueryRowContext(ctx, selOS+` WHERE o.id = $1 FOR UPDATE OF o`, id))
		if errors.Is(err, sql.ErrNoRows) {
			return erros.Novo(erros.NaoEncontrado, "Ordem de serviço não encontrada. Atualize a lista.")
		} else if err != nil {
			return err
		}
		t, err := fn(o)
		if err != nil {
			return err
		}
		sets := []string{"atualizado_em = clock_timestamp()", "versao = versao + 1"}
		args := []any{id}
		cols := make([]string, 0, len(t.Campos))
		for c := range t.Campos {
			cols = append(cols, c)
		}
		sort.Strings(cols)
		for _, c := range cols {
			v, cast := t.Campos[c], ""
			if l, ok := v.([]string); ok {
				v, cast = arrayPG(l), "::text[]"
			}
			args = append(args, v)
			sets = append(sets, fmt.Sprintf("%s = $%d%s", c, len(args), cast))
		}
		if _, err := tx.ExecContext(ctx, `UPDATE ordens_servico SET `+strings.Join(sets, ", ")+` WHERE id = $1`, args...); err != nil {
			return err
		}
		para := t.Para
		if para == "" {
			para = o.Status
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO os_eventos (os_id, acao, status_de, status_para, usuario, observacao) VALUES ($1,$2,$3,$4,$5,$6)`,
			id, t.Acao, Rotulo[o.Status], Rotulo[para], usuario, t.Obs); err != nil {
			return err
		}
		texto = strings.ReplaceAll(t.Texto, "{codigo}", o.Codigo)
		log = strings.ReplaceAll(t.Log, "{codigo}", o.Codigo)
		return nil
	})
	return texto, log, err
}

func ExigirDestino(o OS, s *acesso.Sessao) error {
	if PodeAgir(o, s) {
		return nil
	}
	return erros.Novo(erros.SemPermissao, "Esta OS é direcionada a: "+strings.Join(o.Destinos, ", ")+".")
}

func ExigirStatus(o OS, acaoTxt string, permitidos ...string) error {
	for _, p := range permitidos {
		if o.Status == p {
			return nil
		}
	}
	quem := ""
	if o.Status == Andamento && o.AtendidoPor != "" {
		quem = " por " + o.AtendidoPor
	}
	return erros.Novof(erros.Desatualizado, "Não é possível %s: a OS está \"%s\"%s. Atualize a lista.", acaoTxt, Rotulo[o.Status], quem)
}

func Excluir(ctx context.Context, ex database.Executor, id int64) (string, error) {
	var codigo string
	err := ex.QueryRowContext(ctx, `DELETE FROM ordens_servico WHERE id = $1 RETURNING codigo`, id).Scan(&codigo)
	if errors.Is(err, sql.ErrNoRows) {
		return "", erros.Novo(erros.NaoEncontrado, "Ordem de serviço não encontrada. Atualize a lista.")
	}
	return codigo, err
}

// ----------------------------------------------------------------- Recorrentes

type Recorrente struct {
	ID               int64
	Nome             string
	Classe           string
	Descricao        string
	Prioridade       int
	Destinos         []string
	Horarios         []string
	Dias             []int
	Ativo            bool
	AtivoDesde       time.Time
	CriadoPor        string
	CriadoCargo      string
	CriadoEm         time.Time
	UltimaGeracao    *time.Time
	UltimaOcorrencia string
}

const selRec = `SELECT id, nome, classe_servico, descricao, prioridade, array_to_json(destinos)::text, array_to_json(horarios)::text,
	array_to_json(dias_semana)::text, ativo, ativo_desde, criado_por, criado_cargo, criado_em, ultima_geracao_em, COALESCE(ultima_ocorrencia,'')
	FROM os_recorrentes`

func scanRec(s interface{ Scan(...any) error }) (Recorrente, error) {
	var r Recorrente
	var dest, hor, dias string
	var ug sql.NullTime
	err := s.Scan(&r.ID, &r.Nome, &r.Classe, &r.Descricao, &r.Prioridade, &dest, &hor, &dias, &r.Ativo, &r.AtivoDesde, &r.CriadoPor, &r.CriadoCargo, &r.CriadoEm, &ug, &r.UltimaOcorrencia)
	r.Destinos, r.Horarios = jsonLista(dest), jsonLista(hor)
	for _, p := range strings.FieldsFunc(strings.Trim(dias, "[]"), func(r rune) bool { return r == ',' }) {
		if n, e := strconv.Atoi(strings.TrimSpace(p)); e == nil {
			r.Dias = append(r.Dias, n)
		}
	}
	r.UltimaGeracao = nt(ug)
	return r, err
}

func ListarRecorrentes(ctx context.Context, ex database.Executor, soAtivos bool) ([]Recorrente, error) {
	q := selRec + ` ORDER BY nome`
	if soAtivos {
		q = selRec + ` WHERE ativo ORDER BY nome`
	}
	rows, err := ex.QueryContext(ctx, q)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Recorrente
	for rows.Next() {
		r, err := scanRec(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func BuscarRecorrente(ctx context.Context, ex database.Executor, id int64) (*Recorrente, error) {
	r, err := scanRec(ex.QueryRowContext(ctx, selRec+` WHERE id = $1`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, erros.Novo(erros.NaoEncontrado, "Modelo não encontrado. Atualize a lista.")
	}
	return &r, err
}

var reHora = regexp.MustCompile(`^([01]\d|2[0-3]):[0-5]\d$`)

func ValidarHorarios(l []string) ([]string, error) {
	visto := map[string]bool{}
	var out []string
	for _, h := range l {
		h = strings.TrimSpace(h)
		if !reHora.MatchString(h) {
			return nil, erros.Novof(erros.DadosInvalidos, "Horário inválido: \"%s\". Use HH:MM (00:00 a 23:59).", h)
		}
		if !visto[h] {
			visto[h] = true
			out = append(out, h)
		}
	}
	if len(out) == 0 {
		return nil, erros.Novo(erros.DadosInvalidos, "Informe ao menos um horário de abertura.")
	}
	if len(out) > 24 {
		return nil, erros.Novo(erros.DadosInvalidos, "No máximo 24 horários por dia.")
	}
	sort.Strings(out)
	return out, nil
}

func ValidarDias(l []float64) ([]int, error) {
	visto := map[int]bool{}
	var out []int
	for _, f := range l {
		d := int(f)
		if float64(d) != f || d < 0 || d > 6 {
			return nil, erros.Novo(erros.DadosInvalidos, "Dia da semana inválido.")
		}
		if !visto[d] {
			visto[d] = true
			out = append(out, d)
		}
	}
	if len(out) == 0 {
		return nil, erros.Novo(erros.DadosInvalidos, "Selecione ao menos um dia da semana.")
	}
	sort.Ints(out)
	return out, nil
}

func intsPG(l []int) string {
	s := make([]string, len(l))
	for i, v := range l {
		s[i] = strconv.Itoa(v)
	}
	return "{" + strings.Join(s, ",") + "}"
}

type DadosRec struct {
	ID         int64
	Nome       any
	Classe     any
	Descricao  any
	Prioridade any
	Destinos   []string
	Horarios   []string
	Dias       []float64
	Ativo      bool
}

func SalvarRecorrente(ctx context.Context, ex database.Executor, d DadosRec, autor Autor) (string, []string, error) {
	nome, err := comum.TextoObrigatorio(d.Nome, "O nome da OS recorrente", 60)
	if err != nil {
		return "", nil, err
	}
	classe, err := comum.TextoObrigatorio(d.Classe, "A classe do serviço", MaxClasse)
	if err != nil {
		return "", nil, err
	}
	descr, err := comum.TextoObrigatorio(d.Descricao, "A descrição", MaxDescr)
	if err != nil {
		return "", nil, err
	}
	prio, err := Prioridade(d.Prioridade)
	if err != nil {
		return "", nil, err
	}
	destinos, err := acesso.ValidarDestinos(ctx, ex, d.Destinos)
	if err != nil {
		return "", nil, err
	}
	horarios, err := ValidarHorarios(d.Horarios)
	if err != nil {
		return "", nil, err
	}
	dias, err := ValidarDias(d.Dias)
	if err != nil {
		return "", nil, err
	}
	if d.ID == 0 {
		_, err = ex.ExecContext(ctx, `INSERT INTO os_recorrentes (nome, classe_servico, descricao, prioridade, destinos, horarios, dias_semana, ativo, criado_por, criado_cargo)
			VALUES ($1,$2,$3,$4,$5::text[],$6::text[],$7::smallint[],$8,$9,$10)`, nome, classe, descr, prio, arrayPG(destinos), arrayPG(horarios), intsPG(dias), d.Ativo, autor.Nome, autor.Cargo)
		return nome, horarios, err
	}
	r, err := ex.ExecContext(ctx, `UPDATE os_recorrentes SET nome=$2, classe_servico=$3, descricao=$4, prioridade=$5, destinos=$6::text[], horarios=$7::text[],
		dias_semana=$8::smallint[], ativo=$9, ativo_desde=now() WHERE id=$1`, d.ID, nome, classe, descr, prio, arrayPG(destinos), arrayPG(horarios), intsPG(dias), d.Ativo)
	if err != nil {
		return "", nil, err
	}
	if n, _ := r.RowsAffected(); n == 0 {
		return "", nil, erros.Novo(erros.NaoEncontrado, "Modelo não encontrado. Atualize a lista.")
	}
	return nome, horarios, nil
}

func AlternarRecorrente(ctx context.Context, ex database.Executor, id int64) (string, bool, error) {
	var nome string
	var ativo bool
	err := ex.QueryRowContext(ctx, `UPDATE os_recorrentes SET ativo = NOT ativo, ativo_desde = now() WHERE id = $1 RETURNING nome, ativo`, id).Scan(&nome, &ativo)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, erros.Novo(erros.NaoEncontrado, "Modelo não encontrado. Atualize a lista.")
	}
	return nome, ativo, err
}

func ExcluirRecorrente(ctx context.Context, ex database.Executor, id int64) (string, error) {
	var nome string
	err := ex.QueryRowContext(ctx, `DELETE FROM os_recorrentes WHERE id = $1 RETURNING nome`, id).Scan(&nome)
	if errors.Is(err, sql.ErrNoRows) {
		return "", erros.Novo(erros.NaoEncontrado, "Modelo não encontrado. Atualize a lista.")
	}
	return nome, err
}

// Slot é um horário devido agora.
type Slot struct {
	HHMM   string
	Quando time.Time
}

// SlotsDevidos (função pura): horário já alcançado, dentro da janela de 3 h e posterior à ativação.
func SlotsDevidos(r Recorrente, agora time.Time) []Slot {
	local := agora.In(comum.Fuso)
	dow := int(local.Weekday())
	if !containsInt(r.Dias, dow) {
		return nil
	}
	var out []Slot
	for _, h := range r.Horarios {
		hh, _ := strconv.Atoi(h[:2])
		mm, _ := strconv.Atoi(h[3:])
		quando := time.Date(local.Year(), local.Month(), local.Day(), hh, mm, 0, 0, comum.Fuso)
		atraso := agora.Sub(quando)
		if atraso < 0 || atraso > 180*time.Minute || quando.Before(r.AtivoDesde) {
			continue
		}
		out = append(out, Slot{HHMM: h, Quando: quando})
	}
	return out
}

func containsInt(l []int, v int) bool {
	for _, x := range l {
		if x == v {
			return true
		}
	}
	return false
}

// Gerada descreve uma OS aberta pelo agendador.
type Gerada struct {
	Codigo, Modelo, Horario string
	Destinos                []string
	Prioridade              int
	Classe                  string
}

// GerarDevidas abre as OS recorrentes devidas (idempotente por modelo+dia+horário).
func GerarDevidas(ctx context.Context, db *sql.DB) ([]Gerada, error) {
	agora := comum.Agora()
	modelos, err := ListarRecorrentes(ctx, db, true)
	if err != nil {
		return nil, err
	}
	var criadas []Gerada
	dia := agora.In(comum.Fuso).Format("20060102")
	for _, m := range modelos {
		for _, s := range SlotsDevidos(m, agora) {
			chave := fmt.Sprintf("REC_%d_%s_%s", m.ID, dia, strings.ReplaceAll(s.HHMM, ":", ""))
			cod, criada, err := Abrir(ctx, db, Autor{Nome: m.CriadoPor, Cargo: m.CriadoCargo},
				Dados{Classe: m.Classe, Descricao: m.Descricao, Prioridade: m.Prioridade, Destinos: m.Destinos},
				&Recorrencia{ID: m.ID, Nome: m.Nome, Rotulo: s.HHMM, Chave: chave, Quando: s.Quando})
			if err != nil {
				return criadas, err
			}
			if criada {
				criadas = append(criadas, Gerada{Codigo: cod, Modelo: m.Nome, Horario: s.HHMM, Destinos: m.Destinos, Prioridade: m.Prioridade, Classe: m.Classe})
				_, _ = db.ExecContext(ctx, `UPDATE os_recorrentes SET ultima_ocorrencia=$2, ultima_geracao_em=now() WHERE id=$1`, m.ID, s.HHMM)
			}
		}
	}
	return criadas, nil
}
