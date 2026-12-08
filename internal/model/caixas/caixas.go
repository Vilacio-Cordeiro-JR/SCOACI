// Package caixas é o Model do cadastro de caixas e setores.
//
// A tabela caixas é o cadastro das caixas que existem fisicamente (o limite prático é a maior caixa
// cadastrada; o campo aceita até 6 dígitos). Cada caixa pertence a um setor (opcional) e pode estar
// perdida. Os processos ficam na caixa pelo campo processos.caixa, que o próprio uso (rearquivo,
// desarquivo, perdidos) e o cadastro direto pela tela de caixas mantêm.
package caixas

import (
	"context"
	"database/sql"
	"fmt"
	"strconv"
	"strings"
	"time"

	"scoaci/internal/model/comum"
	"scoaci/internal/model/erros"
	"scoaci/internal/model/pendencias"
	"scoaci/internal/model/perdidos"
	"scoaci/internal/platform/database"
)

// Limites de listagem (a tela "todas as caixas" é paginada).
const (
	PorPaginaPadrao = 300
	PorPaginaMax    = 2000
	MaxFaixa        = 5000 // caixas criadas/atribuídas de uma vez
	MaxSugestoesPOP = 10
)

type Setor struct {
	ID       int
	Nome     string
	Grupo    string
	Sigla    string // aparece nas estantes do mapa do arquivo
	PastaID  *int
	Pasta    string
	Total    int
	Perdidas int
	Faixas   [][2]int // caixas do setor em faixas contínuas, em ordem (ex.: [[3925 4202] [4300 4310]])
}

// Pasta agrupa setores na visão "Por setor" (só organização visual).
type Pasta struct {
	ID      int
	Nome    string
	Setores int
}

type Caixa struct {
	Numero      int
	SetorID     *int
	Setor       string
	Assunto     string
	Localizacao string
	Observacao  string
	Perdida     bool
	PerdidaEm   *time.Time
	PerdidaPor  string
	Processos   int
}

type ProcessoNaCaixa struct {
	ID         int64
	Numero     int64
	Ano        int
	Pendencias []string // ex.: "desarquivo pendente"
}

// Sugestao: caixa onde procurar uma caixa perdida (POPs como nos processos perdidos).
type Sugestao struct {
	Caixa  int
	Motivo string
}

type GrupoSugestao struct {
	Pop    int
	Titulo string
	Caixas []Sugestao
}

type Detalhe struct {
	Caixa
	Lista     []ProcessoNaCaixa
	Sugestoes []GrupoSugestao // só quando perdida
}

// ------------------------------------------------------------------------------------------- setores

// Setores na ordem das caixas (menor caixa de cada setor); setores sem caixas no fim, por nome.
func Setores(ctx context.Context, ex database.Executor) ([]Setor, error) {
	rows, err := ex.QueryContext(ctx, `SELECT s.id, s.nome::text, coalesce(s.grupo, ''), coalesce(s.sigla, ''), s.pasta_id, coalesce(p.nome::text, ''),
		count(c.numero), count(c.numero) FILTER (WHERE c.perdida)
		FROM setores s LEFT JOIN caixas c ON c.setor_id = s.id LEFT JOIN setor_pastas p ON p.id = s.pasta_id
		GROUP BY s.id, p.nome
		ORDER BY min(c.numero) NULLS LAST, s.nome`) // ordem física: pela menor caixa de cada setor; setores vazios no fim
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Setor
	idx := map[int]int{}
	for rows.Next() {
		var s Setor
		var pasta sql.NullInt64
		if err := rows.Scan(&s.ID, &s.Nome, &s.Grupo, &s.Sigla, &pasta, &s.Pasta, &s.Total, &s.Perdidas); err != nil {
			return nil, err
		}
		if pasta.Valid {
			v := int(pasta.Int64)
			s.PastaID = &v
		}
		idx[s.ID] = len(out)
		out = append(out, s)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// Faixas contínuas de cada setor ("ilhas": número − posição é constante dentro de uma sequência sem buracos).
	fr, err := ex.QueryContext(ctx, `SELECT setor_id, min(numero), max(numero) FROM (
		SELECT setor_id, numero, numero - row_number() OVER (PARTITION BY setor_id ORDER BY numero) AS ilha
		FROM caixas WHERE setor_id IS NOT NULL) x
		GROUP BY setor_id, ilha ORDER BY setor_id, min(numero)`)
	if err != nil {
		return nil, err
	}
	defer fr.Close()
	for fr.Next() {
		var id, de, ate int
		if err := fr.Scan(&id, &de, &ate); err != nil {
			return nil, err
		}
		if i, ok := idx[id]; ok {
			out[i].Faixas = append(out[i].Faixas, [2]int{de, ate})
		}
	}
	return out, fr.Err()
}

// ------------------------------------------------------------------------------------------- pastas

// Pastas na ordem da menor caixa dos seus setores (pastas sem caixas no fim).
func Pastas(ctx context.Context, ex database.Executor) ([]Pasta, error) {
	rows, err := ex.QueryContext(ctx, `SELECT p.id, p.nome::text, count(s.id) FROM setor_pastas p
		LEFT JOIN setores s ON s.pasta_id = p.id GROUP BY p.id
		ORDER BY (SELECT min(c.numero) FROM caixas c JOIN setores s2 ON s2.id = c.setor_id WHERE s2.pasta_id = p.id) NULLS LAST, p.nome`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Pasta
	for rows.Next() {
		var p Pasta
		if err := rows.Scan(&p.ID, &p.Nome, &p.Setores); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// SalvarPasta cria (id 0) ou renomeia uma pasta. Devolve o id.
func SalvarPasta(ctx context.Context, ex database.Executor, id int, nome string) (int, error) {
	nome = strings.TrimSpace(nome)
	if nome == "" || len([]rune(nome)) > 60 {
		return 0, erros.Novo(erros.DadosInvalidos, "Informe o nome da pasta (até 60 caracteres).")
	}
	var err error
	if id == 0 {
		err = ex.QueryRowContext(ctx, `INSERT INTO setor_pastas (nome) VALUES ($1) RETURNING id`, nome).Scan(&id)
	} else {
		var r sql.Result
		r, err = ex.ExecContext(ctx, `UPDATE setor_pastas SET nome = $2 WHERE id = $1`, id, nome)
		if err == nil {
			if n, _ := r.RowsAffected(); n == 0 {
				return 0, erros.Novo(erros.NaoEncontrado, "Pasta não encontrada.")
			}
		}
	}
	if erros.ViolouUnicidade(err, "") {
		return 0, erros.Novof(erros.Duplicado, "Já existe uma pasta chamada %q.", nome)
	}
	return id, err
}

// ExcluirPasta apaga a pasta; os setores dela ficam sem pasta (nada é apagado).
func ExcluirPasta(ctx context.Context, ex database.Executor, id int) (nome string, setores int, err error) {
	err = ex.QueryRowContext(ctx, `WITH p AS (SELECT nome::text FROM setor_pastas WHERE id = $1),
		s AS (SELECT count(*) n FROM setores WHERE pasta_id = $1),
		d AS (DELETE FROM setor_pastas WHERE id = $1)
		SELECT p.nome, s.n FROM p, s`, id).Scan(&nome, &setores)
	if err == sql.ErrNoRows {
		return "", 0, erros.Novo(erros.NaoEncontrado, "Pasta não encontrada.")
	}
	return nome, setores, err
}

// SalvarSetor cria (id 0) ou altera um setor. pastaID 0 = sem pasta; sigla vazia = sem sigla. Devolve o id.
func SalvarSetor(ctx context.Context, ex database.Executor, id int, nome, grupo, sigla string, pastaID int) (int, error) {
	nome, grupo, sigla = strings.TrimSpace(nome), strings.TrimSpace(grupo), strings.ToUpper(strings.TrimSpace(sigla))
	if len([]rune(sigla)) > 10 {
		return 0, erros.Novo(erros.DadosInvalidos, "A sigla do setor tem no máximo 10 caracteres.")
	}
	if nome == "" || len(nome) > 80 {
		return 0, erros.Novo(erros.DadosInvalidos, "Informe o nome do setor (até 80 caracteres).")
	}
	var err error
	if id == 0 {
		err = ex.QueryRowContext(ctx, `INSERT INTO setores (nome, grupo, pasta_id, sigla) VALUES ($1, nullif($2, ''), nullif($3, 0), nullif($4, '')) RETURNING id`, nome, grupo, pastaID, sigla).Scan(&id)
	} else {
		var r sql.Result
		r, err = ex.ExecContext(ctx, `UPDATE setores SET nome = $2, grupo = nullif($3, ''), pasta_id = nullif($4, 0), sigla = nullif($5, '') WHERE id = $1`, id, nome, grupo, pastaID, sigla)
		if err == nil {
			if n, _ := r.RowsAffected(); n == 0 {
				return 0, erros.Novo(erros.NaoEncontrado, "Setor não encontrado.")
			}
		}
	}
	if erros.ViolouUnicidade(err, "") {
		return 0, erros.Novof(erros.Duplicado, "Já existe um setor chamado %q.", nome)
	}
	if erros.ViolouChaveEstrangeira(err) {
		return 0, erros.Novo(erros.NaoEncontrado, "Pasta não encontrada. Recarregue a página.")
	}
	return id, err
}

// ExcluirSetor apaga o setor; as caixas dele ficam sem setor (nada é apagado).
func ExcluirSetor(ctx context.Context, ex database.Executor, id int) (nome string, caixas int, err error) {
	err = ex.QueryRowContext(ctx, `WITH s AS (SELECT nome::text FROM setores WHERE id = $1),
		c AS (SELECT count(*) n FROM caixas WHERE setor_id = $1),
		d AS (DELETE FROM setores WHERE id = $1)
		SELECT s.nome, c.n FROM s, c`, id).Scan(&nome, &caixas)
	if err == sql.ErrNoRows {
		return "", 0, erros.Novo(erros.NaoEncontrado, "Setor não encontrado.")
	}
	return nome, caixas, err
}

// ------------------------------------------------------------------------------------------- caixas

type Filtro struct {
	SetorID   int    // 0 = todos; -1 = sem setor
	Busca     string // início do número da caixa
	Perdidas  bool
	Pagina    int
	PorPagina int
}

const colunasCaixa = `c.numero, c.setor_id, coalesce(s.nome::text, ''), coalesce(c.assunto, ''), coalesce(c.localizacao, ''),
	coalesce(c.observacao, ''), c.perdida, c.perdida_em, coalesce(c.perdida_por, ''),
	(SELECT count(*) FROM processos p WHERE p.caixa = c.numero)`

func scanCaixa(sc interface{ Scan(...any) error }) (Caixa, error) {
	var c Caixa
	var setor sql.NullInt64
	var em sql.NullTime
	err := sc.Scan(&c.Numero, &setor, &c.Setor, &c.Assunto, &c.Localizacao, &c.Observacao, &c.Perdida, &em, &c.PerdidaPor, &c.Processos)
	if setor.Valid {
		v := int(setor.Int64)
		c.SetorID = &v
	}
	if em.Valid {
		c.PerdidaEm = &em.Time
	}
	return c, err
}

// Listar devolve uma página de caixas e o total que atende ao filtro.
func Listar(ctx context.Context, ex database.Executor, f Filtro) ([]Caixa, int, error) {
	if f.PorPagina <= 0 {
		f.PorPagina = PorPaginaPadrao
	}
	if f.PorPagina > PorPaginaMax {
		f.PorPagina = PorPaginaMax
	}
	if f.Pagina < 1 {
		f.Pagina = 1
	}
	var conds []string
	var args []any
	add := func(cond string, v any) {
		args = append(args, v)
		conds = append(conds, fmt.Sprintf(cond, len(args)))
	}
	switch {
	case f.SetorID > 0:
		add("c.setor_id = $%d", f.SetorID)
	case f.SetorID < 0:
		conds = append(conds, "c.setor_id IS NULL")
	}
	if b := somenteDigitos(f.Busca); b != "" {
		add("c.numero::text LIKE $%d || '%%'", b)
	}
	if f.Perdidas {
		conds = append(conds, "c.perdida")
	}
	where := ""
	if len(conds) > 0 {
		where = "WHERE " + strings.Join(conds, " AND ")
	}
	var total int
	if err := ex.QueryRowContext(ctx, `SELECT count(*) FROM caixas c `+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	args = append(args, f.PorPagina, (f.Pagina-1)*f.PorPagina)
	rows, err := ex.QueryContext(ctx, `SELECT `+colunasCaixa+` FROM caixas c LEFT JOIN setores s ON s.id = c.setor_id `+where+
		fmt.Sprintf(` ORDER BY c.numero LIMIT $%d OFFSET $%d`, len(args)-1, len(args)), args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	var out []Caixa
	for rows.Next() {
		c, err := scanCaixa(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, c)
	}
	return out, total, rows.Err()
}

// Ler devolve a caixa com os processos e, se perdida, as sugestões de busca.
func Ler(ctx context.Context, ex database.Executor, numero int) (Detalhe, error) {
	var d Detalhe
	c, err := scanCaixa(ex.QueryRowContext(ctx, `SELECT `+colunasCaixa+` FROM caixas c LEFT JOIN setores s ON s.id = c.setor_id WHERE c.numero = $1`, numero))
	if err == sql.ErrNoRows {
		return d, erros.Novof(erros.NaoEncontrado, "A caixa %d não está cadastrada.", numero)
	}
	if err != nil {
		return d, err
	}
	d.Caixa = c
	rows, err := ex.QueryContext(ctx, `SELECT p.id, p.numero, p.ano,
		coalesce((SELECT array_to_string(array_agg(x.tipo || ' pendente' ORDER BY x.tipo), '|') FROM pendencias x
		          WHERE x.processo_id = p.id AND x.status = 'pendente'), '')
		FROM processos p WHERE p.caixa = $1 ORDER BY p.ano, p.numero`, numero)
	if err != nil {
		return d, err
	}
	defer rows.Close()
	for rows.Next() {
		var p ProcessoNaCaixa
		var pend string
		if err := rows.Scan(&p.ID, &p.Numero, &p.Ano, &pend); err != nil {
			return d, err
		}
		if pend != "" {
			p.Pendencias = strings.Split(pend, "|")
		}
		d.Lista = append(d.Lista, p)
	}
	if err := rows.Err(); err != nil {
		return d, err
	}
	if c.Perdida {
		existe, err := perdidos.CaixasExistentes(ctx, ex)
		if err != nil {
			return d, err
		}
		d.Sugestoes = SugerirBusca(existe, numero, d.Lista)
	}
	return d, nil
}

// SugerirBusca: onde procurar uma caixa perdida. POP 1–3 pelo número da caixa (vizinhas, dígitos trocados,
// dígito ±1) e POP 4 correlata aos processos que estão nela (como no plano dos processos perdidos).
func SugerirBusca(existe perdidos.Existe, numero int, lista []ProcessoNaCaixa) []GrupoSugestao {
	plano := existe.Plano(numero, comum.RaioPadrao, "", nil)
	var out []GrupoSugestao
	for pop := 1; pop <= 3; pop++ {
		g := GrupoSugestao{Pop: pop, Titulo: perdidos.TitulosPOP[pop]}
		for _, it := range plano[pop] {
			g.Caixas = append(g.Caixas, Sugestao{Caixa: it.Caixa, Motivo: it.Motivo})
		}
		if len(g.Caixas) > 0 {
			out = append(out, g)
		}
	}
	vistas := plano.CaixasUnicas()
	vistas[numero] = true
	g := GrupoSugestao{Pop: 4, Titulo: "POP 4 — Correlatas aos processos da caixa"}
	for _, p := range lista {
		for _, c := range existe.Candidatas(strconv.FormatInt(p.Numero, 10)) {
			if len(g.Caixas) >= MaxSugestoesPOP || vistas[c.Caixa] {
				continue
			}
			vistas[c.Caixa] = true
			g.Caixas = append(g.Caixas, Sugestao{Caixa: c.Caixa, Motivo: fmt.Sprintf("%s %d/%d", c.Motivo, p.Numero, p.Ano)})
		}
	}
	if len(g.Caixas) > 0 {
		out = append(out, g)
	}
	return out
}

type Dados struct {
	Numero      int
	SetorID     *int
	Assunto     string
	Localizacao string
	Observacao  string
}

// Salvar cria (novo) ou altera uma caixa.
func Salvar(ctx context.Context, ex database.Executor, d Dados, novo bool) error {
	if d.Numero < 0 || d.Numero > comum.MaxCaixa {
		return erros.Novof(erros.DadosInvalidos, "Número de caixa inválido (0 a %d).", comum.MaxCaixa)
	}
	var setor any
	if d.SetorID != nil && *d.SetorID > 0 {
		setor = *d.SetorID
	}
	args := []any{d.Numero, setor, nulo(d.Assunto), nulo(d.Localizacao), nulo(d.Observacao)}
	if novo {
		_, err := ex.ExecContext(ctx, `INSERT INTO caixas (numero, setor_id, assunto, localizacao, observacao) VALUES ($1, $2, $3, $4, $5)`, args...)
		if erros.ViolouUnicidade(err, "") {
			return erros.Novof(erros.Duplicado, "A caixa %d já está cadastrada.", d.Numero)
		}
		return traduzirSetor(err)
	}
	r, err := ex.ExecContext(ctx, `UPDATE caixas SET setor_id = $2, assunto = $3, localizacao = $4, observacao = $5, atualizado_em = now()
		WHERE numero = $1`, args...)
	if err != nil {
		return traduzirSetor(err)
	}
	if n, _ := r.RowsAffected(); n == 0 {
		return erros.Novof(erros.NaoEncontrado, "A caixa %d não está cadastrada.", d.Numero)
	}
	return nil
}

// Excluir apaga a caixa. Processos e pendências que apontavam para ela ficam sem caixa.
// Caixas usadas em buscas de processos perdidos não podem ser apagadas (histórico da busca).
func Excluir(ctx context.Context, db *sql.DB, numero int) (processos int, err error) {
	err = database.Transacao(ctx, db, func(tx *sql.Tx) error {
		var existe, emBusca bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM caixas WHERE numero = $1),
			EXISTS (SELECT 1 FROM perdido_buscas WHERE caixa_origem = $1 OR caixa_encontrada = $1)
			OR EXISTS (SELECT 1 FROM perdido_plano_caixas WHERE caixa = $1)`, numero).Scan(&existe, &emBusca); err != nil {
			return err
		}
		if !existe {
			return erros.Novof(erros.NaoEncontrado, "A caixa %d não está cadastrada.", numero)
		}
		if emBusca {
			return erros.Novof(erros.RegraNegocio, "A caixa %d faz parte de buscas de processos perdidos e não pode ser excluída.", numero)
		}
		r, err := tx.ExecContext(ctx, `UPDATE processos SET caixa = NULL, atualizado_em = now() WHERE caixa = $1`, numero)
		if err != nil {
			return err
		}
		n, _ := r.RowsAffected()
		processos = int(n)
		if _, err := tx.ExecContext(ctx, `UPDATE pendencias SET caixa = NULL WHERE caixa = $1`, numero); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE pendencia_pedidos SET caixa_informada = NULL WHERE caixa_informada = $1`, numero); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `DELETE FROM caixas WHERE numero = $1`, numero)
		return err
	})
	return processos, err
}

// CriarFaixa cadastra as caixas de..ate que ainda não existem e coloca toda a faixa no setor (se informado).
func CriarFaixa(ctx context.Context, db *sql.DB, de, ate, setorID int) (criadas, noSetor int, err error) {
	if de > ate {
		de, ate = ate, de
	}
	if de < 0 || ate > comum.MaxCaixa {
		return 0, 0, erros.Novof(erros.DadosInvalidos, "Faixa inválida (0 a %d).", comum.MaxCaixa)
	}
	if ate-de+1 > MaxFaixa {
		return 0, 0, erros.Novof(erros.DadosInvalidos, "Faixa grande demais: no máximo %d caixas por vez.", MaxFaixa)
	}
	err = database.Transacao(ctx, db, func(tx *sql.Tx) error {
		r, err := tx.ExecContext(ctx, `INSERT INTO caixas (numero) SELECT g FROM generate_series($1::int, $2::int) g ON CONFLICT DO NOTHING`, de, ate)
		if err != nil {
			return err
		}
		n, _ := r.RowsAffected()
		criadas = int(n)
		if setorID > 0 {
			r, err := tx.ExecContext(ctx, `UPDATE caixas SET setor_id = $3, atualizado_em = now() WHERE numero BETWEEN $1 AND $2`, de, ate, setorID)
			if err != nil {
				return traduzirSetor(err)
			}
			n, _ := r.RowsAffected()
			noSetor = int(n)
		}
		return nil
	})
	return criadas, noSetor, err
}

// MarcarPerdida marca (perdida=true) ou desmarca (achada) a caixa.
func MarcarPerdida(ctx context.Context, ex database.Executor, numero int, perdida bool, usuario string) error {
	var r sql.Result
	var err error
	if perdida {
		r, err = ex.ExecContext(ctx, `UPDATE caixas SET perdida = true, perdida_em = now(), perdida_por = $2, atualizado_em = now()
			WHERE numero = $1 AND NOT perdida`, numero, usuario)
	} else {
		r, err = ex.ExecContext(ctx, `UPDATE caixas SET perdida = false, perdida_em = NULL, perdida_por = NULL, atualizado_em = now()
			WHERE numero = $1 AND perdida`, numero)
	}
	if err != nil {
		return err
	}
	if n, _ := r.RowsAffected(); n == 0 {
		var existe bool
		_ = ex.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM caixas WHERE numero = $1)`, numero).Scan(&existe)
		if !existe {
			return erros.Novof(erros.NaoEncontrado, "A caixa %d não está cadastrada.", numero)
		}
		if perdida {
			return erros.Novof(erros.RegraNegocio, "A caixa %d já está marcada como perdida.", numero)
		}
		return erros.Novof(erros.RegraNegocio, "A caixa %d não está perdida.", numero)
	}
	return nil
}

// AdicionarProcesso coloca o processo na caixa (cria o processo se ainda não existir).
// Devolve a caixa anterior do processo (nil se não tinha).
func AdicionarProcesso(ctx context.Context, db *sql.DB, caixa int, numero int64, ano int) (anterior *int, err error) {
	err = database.Transacao(ctx, db, func(tx *sql.Tx) error {
		if ok, err := pendencias.CaixaExiste(ctx, tx, caixa); err != nil {
			return err
		} else if !ok {
			return erros.Novof(erros.NaoEncontrado, "A caixa %d não está cadastrada.", caixa)
		}
		var ant sql.NullInt64
		_ = tx.QueryRowContext(ctx, `SELECT caixa FROM processos WHERE numero = $1 AND ano = $2`, numero, ano).Scan(&ant)
		if ant.Valid {
			v := int(ant.Int64)
			anterior = &v
		}
		_, err := pendencias.GarantirProcesso(ctx, tx, numero, ano, &caixa)
		return err
	})
	return anterior, err
}

func traduzirSetor(err error) error {
	if erros.CodigoSQL(err) == "23503" {
		return erros.Novo(erros.DadosInvalidos, "Setor não encontrado.")
	}
	return err
}

func nulo(s string) any {
	if s = strings.TrimSpace(s); s == "" {
		return nil
	}
	return s
}

func somenteDigitos(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	return b.String()
}
