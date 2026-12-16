package temporalidade

import (
	"context"
	"database/sql"
	"fmt"
	"sort"
	"strings"
	"time"

	"scoaci/internal/model/erros"
	"scoaci/internal/platform/database"
)

// Memória de classificações validadas do assistente.
//   - Qualquer usuário marca Certo/Errado numa resposta; tudo entra PENDENTE.
//   - O arquivista aprova, corrige ou rejeita. Só APROVADOS vão para o contexto do assistente.
//   - Só se guarda o que ensina algo: correções sempre; acertos só quando não são óbvios.
//   - A tabela é a fonte oficial: código inexistente ou que não bate com o nome nunca é guardado.

const (
	MaxFeedbackHora   = 20   // feedbacks por usuário por hora
	LimiarDuplicado   = 0.8  // descrição equivalente (mesma tipologia): só soma confirmação
	LimiarContradicao = 0.6  // correção parecida com um aprovado de outra tipologia: aprovado volta para revisão
	LimiarLembranca   = 0.34 // semelhança mínima para lembrar um caso numa pergunta nova
	MaxLembrados      = 4
)

// Caso como fica no banco (e como o arquivista vê).
type Caso struct {
	ID                int64
	Descricao         string
	CodSugerido       string
	TipologiaSugerida string
	CodCorreto        string
	TipologiaCorreta  string
	Resultado         string // certo | errado
	Motivo            string
	Status            string // pendente | aprovado | rejeitado
	Revisar           bool
	RevisarMotivo     string
	OrigemID          int64
	Confirmacoes      int
	MarcadoPor        string
	MarcadoEm         time.Time
	RevisadoPor       string
	RevisadoEm        *time.Time
}

// CodFinal: a tipologia que vale para o caso (a correta, se foi corrigido; senão a sugerida).
func (c Caso) CodFinal() string {
	if c.Resultado == "errado" && c.CodCorreto != "" {
		return c.CodCorreto
	}
	return c.CodSugerido
}

func (c Caso) TipologiaFinal() string {
	if c.Resultado == "errado" && c.TipologiaCorreta != "" {
		return c.TipologiaCorreta
	}
	return c.TipologiaSugerida
}

// Feedback enviado pelo painel do assistente.
type Feedback struct {
	Descricao         string  `json:"descricao"`
	CodSugerido       string  `json:"cod_sugerido"`
	TipologiaSugerida string  `json:"tipologia_sugerida"`
	Resultado         string  `json:"resultado"`
	CodCorreto        string  `json:"cod_correto"`
	Motivo            string  `json:"motivo"`
	Ambigua           bool    `json:"ambigua"` // a resposta tinha mais de uma tipologia possível
	CasosUsados       []int64 `json:"casos_usados"`
}

// Resultado do registro: o que aconteceu com o feedback.
type Registro struct {
	Acao     string `json:"acao"` // pendente | confirmado | descartado | repetido
	ID       int64  `json:"id,omitempty"`
	Mensagem string `json:"mensagem"`
}

func cortar(s string, max int) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > max {
		s = strings.TrimSpace(string(r[:max]))
	}
	return s
}

// Registrar aplica as regras de discernimento e grava (ou não) o feedback.
func Registrar(ctx context.Context, db *sql.DB, t *Tabela, f Feedback, usuarioID int64) (Registro, error) {
	f.Descricao = cortar(f.Descricao, 600)
	f.Motivo = cortar(f.Motivo, 600)
	f.CodSugerido, f.CodCorreto = strings.TrimSpace(f.CodSugerido), strings.TrimSpace(f.CodCorreto)
	if len([]rune(f.Descricao)) < 3 {
		return Registro{}, erros.Novo(erros.DadosInvalidos, "Descrição do documento muito curta.")
	}
	if f.Resultado != "certo" && f.Resultado != "errado" {
		return Registro{}, erros.Novo(erros.DadosInvalidos, "Resultado inválido.")
	}

	var n int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM tt_casos WHERE marcado_por = $1 AND marcado_em > now() - interval '1 hour'`, usuarioID).Scan(&n); err != nil {
		return Registro{}, err
	}
	if n >= MaxFeedbackHora {
		return Registro{}, erros.Novo(erros.LimiteExcedido, fmt.Sprintf("Limite de %d avaliações por hora atingido. Tente mais tarde.", MaxFeedbackHora))
	}

	// Coerência com a tabela (fonte oficial).
	sug, ok := t.Doc(f.CodSugerido)
	if !ok || Normalizar(sug.Descricao) != Normalizar(f.TipologiaSugerida) {
		return Registro{Acao: "descartado", Mensagem: "Resposta incoerente com a tabela (código inexistente ou que não corresponde ao nome): não foi guardada."}, nil
	}
	novo := Caso{Descricao: f.Descricao, CodSugerido: sug.Cod, TipologiaSugerida: sug.Descricao, Resultado: f.Resultado}
	if f.Resultado == "errado" {
		cor, ok := t.Doc(f.CodCorreto)
		if !ok {
			return Registro{}, erros.Novo(erros.DadosInvalidos, "Informe um código correto que exista na tabela.")
		}
		if cor.Cod == sug.Cod {
			return Registro{}, erros.Novo(erros.DadosInvalidos, "A tipologia correta é a mesma que o assistente sugeriu.")
		}
		if f.Motivo == "" {
			return Registro{}, erros.Novo(erros.DadosInvalidos, "Conte por que a sugestão estava errada.")
		}
		novo.CodCorreto, novo.TipologiaCorreta, novo.Motivo = cor.Cod, cor.Descricao, f.Motivo
	} else if Obvio(f.Descricao, sug.Descricao) && !f.Ambigua && len(f.CasosUsados) == 0 {
		return Registro{Acao: "descartado", Mensagem: "Obrigado! Esse acerto é óbvio (a descrição já bate com o nome da tipologia), então não precisa ser guardado."}, nil
	}

	// Comparação com os casos existentes.
	existentes, err := listarAtivos(ctx, db)
	if err != nil {
		return Registro{}, err
	}
	final := novo.CodFinal()
	termos := Termos(novo.Descricao)
	for _, c := range existentes {
		if c.CodFinal() != final || semTermos(termos, Termos(c.Descricao)) < LimiarDuplicado {
			continue
		}
		if c.Status == "aprovado" {
			if _, err := db.ExecContext(ctx, `UPDATE tt_casos SET confirmacoes = confirmacoes + 1, atualizado_em = now() WHERE id = $1`, c.ID); err != nil {
				return Registro{}, err
			}
			return Registro{Acao: "confirmado", ID: c.ID, Mensagem: fmt.Sprintf("Já existe um caso validado igual (#%d): somei uma confirmação.", c.ID)}, nil
		}
		return Registro{Acao: "repetido", ID: c.ID, Mensagem: fmt.Sprintf("Um caso igual já aguarda a revisão do arquivista (#%d).", c.ID)}, nil
	}

	// Resposta que se baseou num caso lembrado e foi confirmada: vincula ao caso de origem.
	var origem sql.NullInt64
	for _, id := range f.CasosUsados {
		for _, c := range existentes {
			if c.ID == id && c.Status == "aprovado" && c.CodFinal() == final {
				origem = sql.NullInt64{Int64: id, Valid: true}
				break
			}
		}
		if origem.Valid {
			break
		}
	}

	var id int64
	err = db.QueryRowContext(ctx, `INSERT INTO tt_casos
		(descricao, cod_sugerido, tipologia_sugerida, cod_correto, tipologia_correta, resultado, motivo, origem_id, marcado_por)
		VALUES ($1, $2, $3, NULLIF($4, ''), NULLIF($5, ''), $6, NULLIF($7, ''), $8, $9) RETURNING id`,
		novo.Descricao, novo.CodSugerido, novo.TipologiaSugerida, novo.CodCorreto, novo.TipologiaCorreta,
		novo.Resultado, novo.Motivo, origem, usuarioID).Scan(&id)
	if err != nil {
		return Registro{}, err
	}
	msg := "Obrigado! O acerto foi enviado para o arquivista validar."
	if novo.Resultado == "errado" {
		msg = "Obrigado! A correção foi enviada para o arquivista validar."
		if err := marcarContradicoes(ctx, db, existentes, novo, id); err != nil {
			return Registro{}, err
		}
	}
	return Registro{Acao: "pendente", ID: id, Mensagem: msg}, nil
}

// marcarContradicoes: aprovados com descrição parecida que apontam para a tipologia agora dada como errada
// voltam para a revisão do arquivista.
func marcarContradicoes(ctx context.Context, ex database.Executor, existentes []Caso, cor Caso, idCorrecao int64) error {
	termos := Termos(cor.Descricao)
	for _, c := range existentes {
		if c.Status != "aprovado" || c.ID == idCorrecao || c.CodFinal() != cor.CodSugerido {
			continue
		}
		if semTermos(termos, Termos(c.Descricao)) < LimiarContradicao {
			continue
		}
		motivo := fmt.Sprintf("A correção #%d diz que \"%s\" deveria ser %s, não %s.", idCorrecao, cortar(cor.Descricao, 80), cor.CodCorreto, cor.CodSugerido)
		if _, err := ex.ExecContext(ctx, `UPDATE tt_casos SET revisar = true, revisar_motivo = $2, atualizado_em = now() WHERE id = $1`, c.ID, motivo); err != nil {
			return err
		}
	}
	return nil
}

const colunasCaso = `c.id, c.descricao, c.cod_sugerido, c.tipologia_sugerida, coalesce(c.cod_correto, ''), coalesce(c.tipologia_correta, ''),
	c.resultado, coalesce(c.motivo, ''), c.status, c.revisar, coalesce(c.revisar_motivo, ''), coalesce(c.origem_id, 0), c.confirmacoes,
	coalesce(um.nome::text, ''), c.marcado_em, coalesce(ur.nome::text, ''), c.revisado_em`

const fromCaso = ` FROM tt_casos c LEFT JOIN usuarios um ON um.id = c.marcado_por LEFT JOIN usuarios ur ON ur.id = c.revisado_por`

func lerCasos(rows *sql.Rows) ([]Caso, error) {
	defer rows.Close()
	var out []Caso
	for rows.Next() {
		var c Caso
		var rev sql.NullTime
		if err := rows.Scan(&c.ID, &c.Descricao, &c.CodSugerido, &c.TipologiaSugerida, &c.CodCorreto, &c.TipologiaCorreta,
			&c.Resultado, &c.Motivo, &c.Status, &c.Revisar, &c.RevisarMotivo, &c.OrigemID, &c.Confirmacoes,
			&c.MarcadoPor, &c.MarcadoEm, &c.RevisadoPor, &rev); err != nil {
			return nil, err
		}
		if rev.Valid {
			t := rev.Time
			c.RevisadoEm = &t
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// listarAtivos: aprovados e pendentes (base para duplicação, origem e contradição).
func listarAtivos(ctx context.Context, ex database.Executor) ([]Caso, error) {
	rows, err := ex.QueryContext(ctx, `SELECT `+colunasCaso+fromCaso+` WHERE c.status IN ('aprovado', 'pendente') ORDER BY c.id DESC LIMIT 5000`)
	if err != nil {
		return nil, err
	}
	return lerCasos(rows)
}

// Lembrado: caso aprovado parecido com a pergunta, para o contexto do assistente.
type Lembrado struct {
	Caso
	Semelhanca float64
}

// Lembrar devolve os casos aprovados mais parecidos com a pergunta (correções primeiro), sem os que estão em revisão
// e sem códigos que tenham saído da tabela.
func Lembrar(ctx context.Context, ex database.Executor, t *Tabela, pergunta string, max int) ([]Lembrado, error) {
	q := Termos(pergunta)
	if len(q) == 0 {
		return nil, nil
	}
	rows, err := ex.QueryContext(ctx, `SELECT `+colunasCaso+fromCaso+` WHERE c.status = 'aprovado' AND NOT c.revisar ORDER BY c.id DESC LIMIT 3000`)
	if err != nil {
		return nil, err
	}
	casos, err := lerCasos(rows)
	if err != nil {
		return nil, err
	}
	var out []Lembrado
	for _, c := range casos {
		if _, ok := t.Doc(c.CodFinal()); !ok {
			continue
		}
		s := semTermos(q, Termos(c.Descricao))
		if s < LimiarLembranca {
			continue
		}
		out = append(out, Lembrado{Caso: c, Semelhanca: s})
	}
	pontos := func(l Lembrado) float64 {
		p := l.Semelhanca
		if l.Resultado == "errado" {
			p += 0.15 // correções do arquivista têm prioridade
		}
		return p + 0.01*float64(min(l.Confirmacoes, 5))
	}
	sort.SliceStable(out, func(i, j int) bool { return pontos(out[i]) > pontos(out[j]) })
	if max <= 0 {
		max = MaxLembrados
	}
	if len(out) > max {
		out = out[:max]
	}
	return out, nil
}

// Listar para a tela do arquivista. filtro: pendente | aprovado | rejeitado | revisar | todos.
func Listar(ctx context.Context, ex database.Executor, filtro string, limite int) ([]Caso, error) {
	where := map[string]string{
		"pendente":  ` WHERE c.status = 'pendente'`,
		"aprovado":  ` WHERE c.status = 'aprovado'`,
		"rejeitado": ` WHERE c.status = 'rejeitado'`,
		"revisar":   ` WHERE c.status = 'aprovado' AND c.revisar`,
		"todos":     ``,
	}[filtro]
	if where == "" && filtro != "todos" {
		return nil, erros.Novo(erros.DadosInvalidos, "Filtro inválido.")
	}
	if limite <= 0 || limite > 500 {
		limite = 200
	}
	rows, err := ex.QueryContext(ctx, `SELECT `+colunasCaso+fromCaso+where+` ORDER BY c.revisar DESC, c.marcado_em DESC LIMIT $1`, limite)
	if err != nil {
		return nil, err
	}
	return lerCasos(rows)
}

// Contagens por situação (para o selo do menu e os filtros).
func Contagens(ctx context.Context, ex database.Executor) (map[string]int, error) {
	out := map[string]int{"pendente": 0, "aprovado": 0, "rejeitado": 0, "revisar": 0}
	rows, err := ex.QueryContext(ctx, `SELECT status, count(*), count(*) FILTER (WHERE revisar) FROM tt_casos GROUP BY status`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var st string
		var n, r int
		if err := rows.Scan(&st, &n, &r); err != nil {
			return nil, err
		}
		out[st] = n
		if st == "aprovado" {
			out["revisar"] = r
		}
	}
	return out, rows.Err()
}

func buscar(ctx context.Context, ex database.Executor, id int64) (Caso, error) {
	rows, err := ex.QueryContext(ctx, `SELECT `+colunasCaso+fromCaso+` WHERE c.id = $1`, id)
	if err != nil {
		return Caso{}, err
	}
	cs, err := lerCasos(rows)
	if err != nil {
		return Caso{}, err
	}
	if len(cs) == 0 {
		return Caso{}, erros.Novo(erros.NaoEncontrado, "Caso não encontrado.")
	}
	return cs[0], nil
}

// Ajuste do arquivista antes de aprovar (corrigir): nova tipologia final e/ou novo motivo. Vazio = mantém.
type Ajuste struct {
	CodCorreto string `json:"cod_correto"`
	Motivo     string `json:"motivo"`
}

// Aprovar (com ajuste opcional). Vale para pendentes e para aprovados marcados para revisão (que voltam ao normal).
func Aprovar(ctx context.Context, db *sql.DB, t *Tabela, id, revisor int64, aj Ajuste) (Caso, error) {
	c, err := buscar(ctx, db, id)
	if err != nil {
		return Caso{}, err
	}
	if c.Status == "rejeitado" || (c.Status == "aprovado" && !c.Revisar) {
		return Caso{}, erros.Novo(erros.RegraNegocio, "Este caso não está aguardando revisão.")
	}
	aj.CodCorreto, aj.Motivo = strings.TrimSpace(aj.CodCorreto), cortar(aj.Motivo, 600)
	if aj.CodCorreto != "" {
		d, ok := t.Doc(aj.CodCorreto)
		if !ok {
			return Caso{}, erros.Novo(erros.DadosInvalidos, "Código inexistente na tabela.")
		}
		if d.Cod == c.CodSugerido {
			c.Resultado, c.CodCorreto, c.TipologiaCorreta = "certo", "", ""
		} else {
			c.Resultado, c.CodCorreto, c.TipologiaCorreta = "errado", d.Cod, d.Descricao
		}
	}
	if aj.Motivo != "" {
		c.Motivo = aj.Motivo
	}
	if c.Resultado == "errado" && c.Motivo == "" {
		return Caso{}, erros.Novo(erros.DadosInvalidos, "Informe o motivo da correção.")
	}
	if c.Resultado == "certo" {
		c.Motivo = ""
	}
	if _, ok := t.Doc(c.CodFinal()); !ok {
		return Caso{}, erros.Novo(erros.RegraNegocio, "A tipologia deste caso não existe mais na tabela: corrija ou rejeite.")
	}
	_, err = db.ExecContext(ctx, `UPDATE tt_casos SET status = 'aprovado', revisar = false, revisar_motivo = NULL, resultado = $2,
		cod_correto = NULLIF($3, ''), tipologia_correta = NULLIF($4, ''), motivo = NULLIF($5, ''),
		revisado_por = $6, revisado_em = now(), atualizado_em = now() WHERE id = $1`,
		id, c.Resultado, c.CodCorreto, c.TipologiaCorreta, c.Motivo, revisor)
	if err != nil {
		return Caso{}, err
	}
	if c.Resultado == "errado" {
		existentes, err := listarAtivos(ctx, db)
		if err != nil {
			return Caso{}, err
		}
		if err := marcarContradicoes(ctx, db, existentes, c, id); err != nil {
			return Caso{}, err
		}
	}
	return buscar(ctx, db, id)
}

// Rejeitar tira o caso da memória (pendente ou aprovado).
func Rejeitar(ctx context.Context, ex database.Executor, id, revisor int64) (Caso, error) {
	res, err := ex.ExecContext(ctx, `UPDATE tt_casos SET status = 'rejeitado', revisar = false, revisado_por = $2, revisado_em = now(),
		atualizado_em = now() WHERE id = $1 AND status <> 'rejeitado'`, id, revisor)
	if err != nil {
		return Caso{}, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return Caso{}, erros.Novo(erros.NaoEncontrado, "Caso não encontrado ou já rejeitado.")
	}
	return buscar(ctx, ex, id)
}
