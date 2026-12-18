// Package pendencias é o Model das filas de Rearquivo e Desarquivo (Pendencias.js do GAS).
// Deduplicação: o mesmo processo+tipo pendente nunca vira dois registros; incrementa pedido_vezes (índice único parcial).
package pendencias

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

	"scoaci/internal/model/comum"
	"scoaci/internal/model/erros"
	"scoaci/internal/platform/database"
)

const (
	Rearquivo  = "rearquivo"
	Desarquivo = "desarquivo"
	MaxLote    = 200
	MaxTxt     = 2000
)

func ValidarTipo(t string) error {
	if t != Rearquivo && t != Desarquivo {
		return erros.Novo(erros.DadosInvalidos, "Tipo de fila inválido.")
	}
	return nil
}

type Registro struct {
	ID          int64
	Tipo        string
	Numero      int64
	Ano         int
	Caixa       *int
	Status      string
	PedidoVezes int
	Registrado  string
	CriadoEm    time.Time
	AtendidoPor string
	AtendidoEm  *time.Time
	// Só na fila de desarquivo: o último desarquivamento concluído do mesmo processo (antes deste pedido).
	// Não impede o pedido (o processo pode ser pedido de novo); serve de aviso para conferir antes de procurar.
	UltimoDesarq *UltimoDesarquivo
}

// UltimoDesarquivo: quando, há quantos dias (calendário de Brasília) e quem desarquivou da última vez.
type UltimoDesarquivo struct {
	Em   time.Time
	Dias int
	Por  string
}

// DiasDesarquivoRecente: até quantos dias um desarquivamento anterior conta como "recente" (aviso na importação).
const DiasDesarquivoRecente = 30

// sqlUltimoDesarq: último desarquivo concluído do processo $1 (dias contados no calendário de Brasília).
const sqlUltimoDesarq = `SELECT COALESCE(q.atendido_em, q.criado_em),
	((now() AT TIME ZONE 'America/Sao_Paulo')::date - (COALESCE(q.atendido_em, q.criado_em) AT TIME ZONE 'America/Sao_Paulo')::date),
	COALESCE(NULLIF(q.atendido_por, ''), q.registrado_por, '')
	FROM pendencias q WHERE q.processo_id = $1 AND q.tipo = 'desarquivo' AND q.status = 'concluido'
	ORDER BY COALESCE(q.atendido_em, q.criado_em) DESC LIMIT 1`

// UltimoDesarquivoDe devolve o último desarquivamento concluído do processo (nil = nunca foi desarquivado).
func UltimoDesarquivoDe(ctx context.Context, ex database.Executor, processoID int64) (*UltimoDesarquivo, error) {
	var u UltimoDesarquivo
	err := ex.QueryRowContext(ctx, sqlUltimoDesarq, processoID).Scan(&u.Em, &u.Dias, &u.Por)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &u, nil
}

const selRegistro = `SELECT p.id, p.tipo, pr.numero, pr.ano, p.caixa, p.status, p.pedido_vezes, p.registrado_por, p.criado_em,
	COALESCE(p.atendido_por, ''), p.atendido_em FROM pendencias p JOIN processos pr ON pr.id = p.processo_id`

func scan(s interface{ Scan(...any) error }) (Registro, error) {
	var r Registro
	var cx sql.NullInt64
	var at sql.NullTime
	err := s.Scan(&r.ID, &r.Tipo, &r.Numero, &r.Ano, &cx, &r.Status, &r.PedidoVezes, &r.Registrado, &r.CriadoEm, &r.AtendidoPor, &at)
	if cx.Valid {
		c := int(cx.Int64)
		r.Caixa = &c
	}
	if at.Valid {
		r.AtendidoEm = &at.Time
	}
	return r, err
}

func listar(ctx context.Context, ex database.Executor, q string, args ...any) ([]Registro, error) {
	rows, err := ex.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Registro
	for rows.Next() {
		r, err := scan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func Buscar(ctx context.Context, ex database.Executor, id int64) (*Registro, error) {
	r, err := scan(ex.QueryRowContext(ctx, selRegistro+` WHERE p.id = $1`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return &r, err
}

// Fila: pendentes do tipo em ordem FIFO real (criado_em). Na de desarquivo, cada item traz o último
// desarquivamento concluído do mesmo processo (aviso "desarquivado há X dias").
func Fila(ctx context.Context, ex database.Executor, tipo string) ([]Registro, error) {
	l, err := listar(ctx, ex, selRegistro+` WHERE p.status='pendente' AND p.tipo=$1 ORDER BY p.criado_em, p.id`, tipo)
	if err != nil || tipo != "desarquivo" || len(l) == 0 {
		return l, err
	}
	// Uma consulta só para a fila toda (DISTINCT ON pega o mais recente de cada processo).
	rows, err := ex.QueryContext(ctx, `SELECT DISTINCT ON (p.id) p.id, COALESCE(q.atendido_em, q.criado_em),
		((now() AT TIME ZONE 'America/Sao_Paulo')::date - (COALESCE(q.atendido_em, q.criado_em) AT TIME ZONE 'America/Sao_Paulo')::date),
		COALESCE(NULLIF(q.atendido_por, ''), q.registrado_por, '')
		FROM pendencias p JOIN pendencias q ON q.processo_id = p.processo_id AND q.tipo = 'desarquivo' AND q.status = 'concluido'
		WHERE p.status = 'pendente' AND p.tipo = 'desarquivo'
		ORDER BY p.id, COALESCE(q.atendido_em, q.criado_em) DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	ult := map[int64]*UltimoDesarquivo{}
	for rows.Next() {
		var id int64
		var u UltimoDesarquivo
		if err := rows.Scan(&id, &u.Em, &u.Dias, &u.Por); err != nil {
			return nil, err
		}
		ult[id] = &u
	}
	for i := range l {
		l[i].UltimoDesarq = ult[l[i].ID]
	}
	return l, rows.Err()
}

// Concluidos: mais recentes primeiro, até o limite; total = contagem completa.
func Concluidos(ctx context.Context, ex database.Executor, tipo string) ([]Registro, int, error) {
	var total int
	if err := ex.QueryRowContext(ctx, `SELECT count(*) FROM pendencias WHERE status='concluido' AND tipo=$1`, tipo).Scan(&total); err != nil {
		return nil, 0, err
	}
	l, err := listar(ctx, ex, selRegistro+` WHERE p.status='concluido' AND p.tipo=$1 ORDER BY COALESCE(p.atendido_em, p.criado_em) DESC, p.id DESC LIMIT $2`, tipo, comum.LimiteLista)
	return l, total, err
}

// GarantirProcesso cria/atualiza o índice processo -> caixa e devolve o id.
func GarantirProcesso(ctx context.Context, ex database.Executor, numero int64, ano int, caixa *int) (int64, error) {
	var id int64
	err := ex.QueryRowContext(ctx, `INSERT INTO processos (numero, ano, caixa) VALUES ($1, $2, $3)
		ON CONFLICT (numero, ano) DO UPDATE SET caixa = COALESCE(EXCLUDED.caixa, processos.caixa), atualizado_em = now()
		RETURNING id`, numero, ano, ptr(caixa)).Scan(&id)
	return id, err
}

// CaixaExiste: a caixa está no cadastro de caixas?
func CaixaExiste(ctx context.Context, ex database.Executor, n int) (bool, error) {
	var ok bool
	err := ex.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM caixas WHERE numero = $1)`, n).Scan(&ok)
	return ok, err
}

func ptr(c *int) any {
	if c == nil {
		return nil
	}
	return int64(*c)
}

// Item de entrada de pedidos já validado.
type Item struct {
	Numero int64
	Ano    int
	Caixa  *int
}

type ResultadoPedidos struct {
	Novos, Repetidos int
	// Recentes: pedidos de desarquivo de processos desarquivados há DiasDesarquivoRecente dias ou menos.
	// O pedido entra na fila mesmo assim (um processo pode ser pedido em dias diferentes).
	Recentes  int
	Processos []string // "123/2020 · cx 5 · novo" — vai para a AUDIT
}

// RegistrarPedidos: cada item vira pedido novo ou incrementa o existente (atômico, seguro sob concorrência).
func RegistrarPedidos(ctx context.Context, db *sql.DB, tipo, usuario, origem string, itens []Item) (ResultadoPedidos, error) {
	var r ResultadoPedidos
	err := database.Transacao(ctx, db, func(tx *sql.Tx) error {
		r = ResultadoPedidos{}
		for _, it := range itens {
			if it.Caixa != nil { // caixa que não existe no cadastro (ex.: TXT antigo) é ignorada
				if ok, err := CaixaExiste(ctx, tx, *it.Caixa); err != nil {
					return err
				} else if !ok {
					it.Caixa = nil
				}
			}
			procID, err := GarantirProcesso(ctx, tx, it.Numero, it.Ano, it.Caixa)
			if err != nil {
				return err
			}
			var pendID int64
			var novo bool
			err = tx.QueryRowContext(ctx, `INSERT INTO pendencias (tipo, processo_id, caixa, registrado_por) VALUES ($1, $2, $3, $4)
				ON CONFLICT (processo_id, tipo) WHERE status = 'pendente' DO UPDATE SET
				  pedido_vezes = pendencias.pedido_vezes + 1,
				  caixa = COALESCE(pendencias.caixa, EXCLUDED.caixa),
				  ultimo_pedido_por = EXCLUDED.registrado_por, ultimo_pedido_em = now()
				RETURNING id, (xmax = 0)`, tipo, procID, ptr(it.Caixa), usuario).Scan(&pendID, &novo)
			if err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO pendencia_pedidos (pendencia_id, usuario, caixa_informada, origem) VALUES ($1, $2, $3, $4)`,
				pendID, usuario, ptr(it.Caixa), origem); err != nil {
				return err
			}
			situacao := "repetido"
			if novo {
				r.Novos++
				situacao = "novo"
			} else {
				r.Repetidos++
			}
			if tipo == "desarquivo" {
				u, err := UltimoDesarquivoDe(ctx, tx, procID)
				if err != nil {
					return err
				}
				if u != nil && u.Dias <= DiasDesarquivoRecente {
					r.Recentes++
					situacao += " · desarquivado " + QuandoDias(u.Dias)
				}
			}
			r.Processos = append(r.Processos, DescreverItem(it, situacao))
		}
		return nil
	})
	return r, err
}

// DescreverItem: "123/2020 · cx 5 · novo" (caixa e situação só quando houver).
func DescreverItem(it Item, situacao string) string {
	txt := strconv.FormatInt(it.Numero, 10) + "/" + strconv.Itoa(it.Ano)
	if it.Caixa != nil {
		txt += " · cx " + strconv.Itoa(*it.Caixa)
	}
	if situacao != "" {
		txt += " · " + situacao
	}
	return txt
}

func MensagemPedidos(tipo string, r ResultadoPedidos) string {
	var partes []string
	if r.Novos > 0 {
		partes = append(partes, itoa(r.Novos)+" processo(s) adicionado(s) à fila de "+tipo)
	}
	if r.Repetidos > 0 {
		partes = append(partes, itoa(r.Repetidos)+" já constava(m) na fila e teve(tiveram) o contador de pedidos incrementado")
	}
	msg := strings.Join(partes, "; ") + "!"
	if r.Recentes > 0 {
		msg += " Atenção: " + itoa(r.Recentes) + " já foi(ram) desarquivado(s) nos últimos " + itoa(DiasDesarquivoRecente) +
			" dias e está(ão) marcado(s) na fila; confira com o setor antes de procurar."
	}
	return msg
}

// QuandoDias: "hoje", "ontem" ou "há N dias".
func QuandoDias(d int) string {
	switch {
	case d <= 0:
		return "hoje"
	case d == 1:
		return "ontem"
	}
	return "há " + itoa(d) + " dias"
}

var (
	reEspacos = regexp.MustCompile(`\s{2,}`)
	reCaixa   = regexp.MustCompile(`(?i)caixa[:\s]*(\d+)`)
	reNaoDig  = regexp.MustCompile(`\D`)
)

// LerTxt interpreta o relatório TXT (colunas separadas por 2+ espaços: processo, ano, local). Linhas inválidas são ignoradas.
func LerTxt(conteudo string) []Item {
	var itens []Item
	for _, linha := range strings.Split(strings.ReplaceAll(conteudo, "\r\n", "\n"), "\n") {
		linha = strings.TrimSpace(linha)
		if linha == "" || strings.HasPrefix(strings.ToLower(linha), "processo") {
			continue
		}
		partes := reEspacos.Split(linha, -1)
		if len(partes) < 2 {
			continue
		}
		n, a, err := comum.Processo(strings.TrimSpace(partes[0]), strings.TrimSpace(partes[1]))
		if err != nil {
			continue
		}
		var caixaTxt string
		if len(partes) > 2 {
			local := strings.TrimSpace(partes[2])
			if m := reCaixa.FindStringSubmatch(local); m != nil {
				caixaTxt = m[1]
			} else {
				caixaTxt = reNaoDig.ReplaceAllString(local, "")
			}
		}
		itens = append(itens, Item{Numero: n, Ano: a, Caixa: comum.CaixaTolerante(caixaTxt)})
	}
	return itens
}

// Confirmar conclui uma pendência ainda pendente.
func Confirmar(ctx context.Context, ex database.Executor, id int64, usuario string) (*Registro, error) {
	r, err := ex.ExecContext(ctx, `UPDATE pendencias SET status='concluido', atendido_por=$2, atendido_em=now() WHERE id=$1 AND status='pendente'`, id, usuario)
	if err != nil {
		return nil, err
	}
	if n, _ := r.RowsAffected(); n == 0 {
		return nil, erros.Novo(erros.Desatualizado, "A pendência mudou ou já foi atendida.")
	}
	return Buscar(ctx, ex, id)
}

// ConfirmarTodos conclui de uma vez as pendências abertas de um tipo. lancadasPor vazio = todas da fila;
// senão, só as que essa pessoa lançou. Devolve os processos concluídos ("numero/ano"), na ordem da fila.
func ConfirmarTodos(ctx context.Context, ex database.Executor, tipo, lancadasPor, usuario string) ([]string, error) {
	rows, err := ex.QueryContext(ctx, `UPDATE pendencias p SET status = 'concluido', atendido_por = $3, atendido_em = now()
		FROM processos pr
		WHERE pr.id = p.processo_id AND p.tipo = $1 AND p.status = 'pendente' AND ($2 = '' OR p.registrado_por = $2)
		RETURNING pr.numero, pr.ano, p.criado_em`, tipo, lancadasPor, usuario)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	type item struct {
		proc string
		em   time.Time
	}
	var l []item
	for rows.Next() {
		var n int64
		var a int
		var em time.Time
		if err := rows.Scan(&n, &a, &em); err != nil {
			return nil, err
		}
		l = append(l, item{fmt.Sprintf("%d/%d", n, a), em})
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	sort.SliceStable(l, func(i, j int) bool { return l[i].em.Before(l[j].em) })
	out := make([]string, len(l))
	for i, x := range l {
		out[i] = x.proc
	}
	return out, nil
}

// EditarPendente troca processo/caixa de uma pendência aberta, sem colidir com outro pedido ativo.
func EditarPendente(ctx context.Context, db *sql.DB, id int64, numero int64, ano int, caixa *int) error {
	return database.Transacao(ctx, db, func(tx *sql.Tx) error {
		atual, err := Buscar(ctx, tx, id)
		if err != nil {
			return err
		}
		if atual == nil || atual.Status != "pendente" {
			return erros.Novo(erros.NaoEncontrado, "Pendência não encontrada ou já concluída.")
		}
		procID, err := GarantirProcesso(ctx, tx, numero, ano, caixa)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `UPDATE pendencias SET processo_id=$2, caixa=$3 WHERE id=$1`, id, procID, ptr(caixa))
		if erros.ViolouUnicidade(err, "pend_aberta_uq") {
			return erros.Novof(erros.Duplicado, "O processo %d/%d já consta na fila. Exclua este pedido ou reaproveite o existente.", numero, ano)
		}
		return err
	})
}

// SalvarConcluido cadastra ou edita um registro do histórico (tela Rearquivo/Desarquivo).
func SalvarConcluido(ctx context.Context, db *sql.DB, id int64, tipo string, numero int64, ano int, caixa *int, data *time.Time, usuario string) error {
	return database.Transacao(ctx, db, func(tx *sql.Tx) error {
		procID, err := GarantirProcesso(ctx, tx, numero, ano, caixa)
		if err != nil {
			return err
		}
		if id == 0 {
			quando := comum.Agora()
			if data != nil {
				quando = *data
			}
			_, err = tx.ExecContext(ctx, `INSERT INTO pendencias (tipo, processo_id, caixa, status, registrado_por, criado_em, atendido_por, atendido_em)
				VALUES ($1, $2, $3, 'concluido', $4, $5, $4, $5)`, tipo, procID, ptr(caixa), usuario, quando)
			return err
		}
		r, err := tx.ExecContext(ctx, `UPDATE pendencias SET processo_id=$2, caixa=$3, atendido_em=COALESCE($4, atendido_em, criado_em)
			WHERE id=$1 AND status='concluido'`, id, procID, ptr(caixa), tempo(data))
		if err != nil {
			return err
		}
		if n, _ := r.RowsAffected(); n == 0 {
			return erros.Novo(erros.NaoEncontrado, "Registro não encontrado. Atualize a lista.")
		}
		return nil
	})
}

func tempo(t *time.Time) any {
	if t == nil {
		return nil
	}
	return *t
}

// Excluir remove o registro e devolve (tipo, "numero/ano").
func Excluir(ctx context.Context, ex database.Executor, id int64) (string, string, error) {
	r, err := Buscar(ctx, ex, id)
	if err != nil {
		return "", "", err
	}
	if r == nil {
		return "", "", erros.Novo(erros.NaoEncontrado, "Registro não encontrado.")
	}
	if _, err := ex.ExecContext(ctx, `DELETE FROM pendencias WHERE id = $1`, id); err != nil {
		return "", "", err
	}
	return r.Tipo, itoa64(r.Numero) + "/" + itoa(r.Ano), nil
}

// PendenteDesarquivo: pedido aberto de desarquivo para o processo (usado ao registrar perdido manualmente).
func PendenteDesarquivo(ctx context.Context, ex database.Executor, numero int64, ano int) (*Registro, error) {
	r, err := scan(ex.QueryRowContext(ctx, selRegistro+` WHERE p.status='pendente' AND p.tipo='desarquivo' AND pr.numero=$1 AND pr.ano=$2 LIMIT 1`, numero, ano))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return &r, err
}

// ContagemDia: concluídos por dia (gráficos do dashboard).
type ContagemDia struct {
	Dia        time.Time
	Rearquivo  int
	Desarquivo int
}

// DiasGraficoConcluidos: o gráfico diário do dashboard mostra o último ano (os totais continuam sendo de toda
// a história). Sem esse corte, o recálculo agregaria todos os anos a cada 15 s de cache (auditoria P1).
const DiasGraficoConcluidos = 365

func ConcluidosPorDia(ctx context.Context, ex database.Executor) ([]ContagemDia, error) {
	rows, err := ex.QueryContext(ctx, `SELECT (COALESCE(atendido_em, criado_em) AT TIME ZONE 'America/Sao_Paulo')::date AS dia,
		count(*) FILTER (WHERE tipo='rearquivo'), count(*) FILTER (WHERE tipo='desarquivo')
		FROM pendencias WHERE status='concluido' AND COALESCE(atendido_em, criado_em) >= now() - make_interval(days => $1)
		GROUP BY 1 ORDER BY 1`, DiasGraficoConcluidos)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ContagemDia
	for rows.Next() {
		var c ContagemDia
		if err := rows.Scan(&c.Dia, &c.Rearquivo, &c.Desarquivo); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func Totais(ctx context.Context, ex database.Executor) (rearq, desarq int, err error) {
	err = ex.QueryRowContext(ctx, `SELECT count(*) FILTER (WHERE tipo='rearquivo'), count(*) FILTER (WHERE tipo='desarquivo')
		FROM pendencias WHERE status='concluido'`).Scan(&rearq, &desarq)
	return
}

func itoa(n int) string            { return itoa64(int64(n)) }
func itoa64(n int64) string        { return strconvFormat(n) }
func strconvFormat(n int64) string { return strconv.FormatInt(n, 10) }
