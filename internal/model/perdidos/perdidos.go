package perdidos

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"scoaci/internal/model/comum"
	"scoaci/internal/model/erros"
	"scoaci/internal/model/pendencias"
	"scoaci/internal/platform/database"
)

// Status como no banco e como o front exibe.
const (
	EmPesquisa = "em_pesquisa"
	Encontrado = "encontrado"
	Esgotado   = "esgotado"
)

var Rotulo = map[string]string{EmPesquisa: "Em Pesquisa", Encontrado: "Encontrado", Esgotado: "Extraviado"} // "esgotado" no banco: busca concluída sem localizar

const (
	ResAchou = "Encontrado"
	ResVazio = "Não encontrado"
)

type Busca struct {
	ID               int64
	Numero           int64
	Ano              int
	CaixaOrigem      int
	Raio             int
	Status           string
	PlanoVersao      int
	RequisitadoVezes int
	RegistradoPor    string
	CriadoEm         time.Time
	AtualizadoEm     time.Time
	EncerradoEm      *time.Time
	CaixaEncontrada  *int
	TotalPlano       int
	Verificadas      int
	Anterior         *BuscaAnterior
	Reprocuras       int
	ReprocuradoEm    *time.Time
	ReprocuradoPor   string
}

type BuscaAnterior struct {
	Status string
	Fim    time.Time
	Caixa  *int
}

const selBusca = `SELECT b.id, pr.numero, pr.ano, b.caixa_origem, b.raio, b.status, b.plano_versao, b.requisitado_vezes, b.registrado_por,
	b.criado_em, b.atualizado_em, b.encerrado_em, b.caixa_encontrada,
	(SELECT count(*) FROM perdido_plano_caixas pc WHERE pc.busca_id = b.id),
	(SELECT count(*) FROM perdido_verificacoes v JOIN perdido_plano_caixas pc ON pc.busca_id = v.busca_id AND pc.caixa = v.caixa WHERE v.busca_id = b.id),
	a.status, COALESCE(a.encerrado_em, a.atualizado_em, a.criado_em), a.caixa_encontrada,
	b.reprocuras, b.reprocurado_em, COALESCE(b.reprocurado_por, '')
	FROM perdido_buscas b JOIN processos pr ON pr.id = b.processo_id
	LEFT JOIN perdido_buscas a ON a.id = b.busca_anterior_id`

func scanBusca(s interface{ Scan(...any) error }) (Busca, error) {
	var b Busca
	var enc sql.NullTime
	var cxEnc, aCx sql.NullInt64
	var aSt sql.NullString
	var aFim, rep sql.NullTime
	err := s.Scan(&b.ID, &b.Numero, &b.Ano, &b.CaixaOrigem, &b.Raio, &b.Status, &b.PlanoVersao, &b.RequisitadoVezes, &b.RegistradoPor,
		&b.CriadoEm, &b.AtualizadoEm, &enc, &cxEnc, &b.TotalPlano, &b.Verificadas, &aSt, &aFim, &aCx,
		&b.Reprocuras, &rep, &b.ReprocuradoPor)
	if rep.Valid {
		b.ReprocuradoEm = &rep.Time
	}
	if enc.Valid {
		b.EncerradoEm = &enc.Time
	}
	if cxEnc.Valid {
		c := int(cxEnc.Int64)
		b.CaixaEncontrada = &c
	}
	if aSt.Valid {
		b.Anterior = &BuscaAnterior{Status: aSt.String, Fim: aFim.Time}
		if aCx.Valid {
			c := int(aCx.Int64)
			b.Anterior.Caixa = &c
		}
	}
	return b, err
}

func BuscarBusca(ctx context.Context, ex database.Executor, id int64) (*Busca, error) {
	b, err := scanBusca(ex.QueryRowContext(ctx, selBusca+` WHERE b.id = $1`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return &b, err
}

func listarBuscas(ctx context.Context, ex database.Executor, filtro string, args ...any) ([]Busca, error) {
	rows, err := ex.QueryContext(ctx, selBusca+filtro, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Busca
	for rows.Next() {
		b, err := scanBusca(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

// grupo: 0 pesquisa iniciada, 1 não iniciada, 2 encerrada.
func grupo(b Busca) int {
	if b.Status != EmPesquisa {
		return 2
	}
	if b.Verificadas > 0 {
		return 0
	}
	return 1
}

// Ordenar: iniciadas > não iniciadas > encerradas; nos dois primeiros, mais requisitado e depois mais antigo; encerradas, mais recentes.
func Ordenar(l []Busca) {
	sort.SliceStable(l, func(i, j int) bool {
		a, b := l[i], l[j]
		ga, gb := grupo(a), grupo(b)
		if ga != gb {
			return ga < gb
		}
		if ga == 2 {
			return a.CriadoEm.After(b.CriadoEm)
		}
		if a.RequisitadoVezes != b.RequisitadoVezes {
			return a.RequisitadoVezes > b.RequisitadoVezes
		}
		return a.CriadoEm.Before(b.CriadoEm)
	})
}

func Listar(ctx context.Context, ex database.Executor) ([]Busca, error) {
	l, err := listarBuscas(ctx, ex, "")
	if err != nil {
		return nil, err
	}
	Ordenar(l)
	if len(l) > 300 {
		l = l[:300]
	}
	return l, nil
}

func EmPesquisaOrdenados(ctx context.Context, ex database.Executor) ([]Busca, error) {
	l, err := listarBuscas(ctx, ex, ` WHERE b.status = 'em_pesquisa'`)
	if err != nil {
		return nil, err
	}
	Ordenar(l)
	return l, nil
}

// ----------------------------------------------------------------- Plano persistido

func LerPlano(ctx context.Context, ex database.Executor, buscaID int64) (Plano, error) {
	rows, err := ex.QueryContext(ctx, `SELECT pop, caixa, motivo, manual FROM perdido_plano_itens WHERE busca_id = $1 ORDER BY pop, ordem`, buscaID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	p := Plano{1: {}, 2: {}, 3: {}, 4: {}}
	for rows.Next() {
		var pop int
		var it ItemPlano
		if err := rows.Scan(&pop, &it.Caixa, &it.Motivo, &it.Manual); err != nil {
			return nil, err
		}
		p[pop] = append(p[pop], it)
	}
	return p, rows.Err()
}

func gravarPlano(ctx context.Context, tx *sql.Tx, buscaID int64, p Plano) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM perdido_plano_caixas WHERE busca_id = $1`, buscaID); err != nil {
		return err
	}
	for c := range p.CaixasUnicas() {
		if _, err := tx.ExecContext(ctx, `INSERT INTO perdido_plano_caixas (busca_id, caixa) VALUES ($1, $2)`, buscaID, c); err != nil {
			return err
		}
	}
	for pop := 1; pop <= 4; pop++ {
		for i, it := range p[pop] {
			if _, err := tx.ExecContext(ctx, `INSERT INTO perdido_plano_itens (busca_id, caixa, pop, ordem, motivo, manual) VALUES ($1,$2,$3,$4,$5,$6)`,
				buscaID, it.Caixa, pop, i, it.Motivo, it.Manual); err != nil {
				return err
			}
		}
	}
	return nil
}

// Verificacao é um registro do histórico de buscas físicas.
type Verificacao struct {
	Caixa      int
	Encontrado bool
	Etapa      int
	Operador   string
	Em         time.Time
}

func Verificacoes(ctx context.Context, ex database.Executor, buscaID int64) ([]Verificacao, error) {
	rows, err := ex.QueryContext(ctx, `SELECT caixa, encontrado, etapa, operador, verificado_em FROM perdido_verificacoes
		WHERE busca_id = $1 ORDER BY verificado_em DESC, caixa`, buscaID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Verificacao
	for rows.Next() {
		var v Verificacao
		if err := rows.Scan(&v.Caixa, &v.Encontrado, &v.Etapa, &v.Operador, &v.Em); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// Detalhe = busca + plano + histórico (o presenter monta as etapas).
type Detalhe struct {
	Busca
	Plano     Plano
	Historico []Verificacao
}

func CarregarDetalhe(ctx context.Context, ex database.Executor, id int64) (*Detalhe, error) {
	b, err := BuscarBusca(ctx, ex, id)
	if err != nil {
		return nil, err
	}
	if b == nil {
		return nil, erros.Novo(erros.NaoEncontrado, "Não encontrado.")
	}
	p, err := LerPlano(ctx, ex, id)
	if err != nil {
		return nil, err
	}
	h, err := Verificacoes(ctx, ex, id)
	if err != nil {
		return nil, err
	}
	return &Detalhe{Busca: *b, Plano: p, Historico: h}, nil
}

// ----------------------------------------------------------------- Registro de perdido

// Novo descreve o que aconteceu ao registrar (para a mensagem ao usuário).
type Novo struct {
	ID           int64
	Caixa        int
	Vezes        int
	JaEmPesquisa bool
	Anterior     *BuscaAnterior
}

func (n Novo) Mensagem() string {
	if n.JaEmPesquisa {
		return fmt.Sprintf("O processo já estava em pesquisa: agora consta como requisitado %d vezes.", n.Vezes)
	}
	m := fmt.Sprintf("Registrado como perdido (caixa %d).", n.Caixa)
	if n.Vezes > 1 {
		m += fmt.Sprintf(" Requisitado %d vezes.", n.Vezes)
	}
	if n.Anterior != nil {
		verbo := "procurado"
		if n.Anterior.Status == Encontrado {
			verbo = "encontrado"
		}
		m += " Processo já " + verbo + " em: " + comum.FmtDia(n.Anterior.Fim) + "."
	}
	return m
}

// novoPerdido: deve rodar em transação. Três casos: já em pesquisa (incrementa), já buscado antes (nova busca
// com reincidência e aviso), nunca perdido (nova busca).
func novoPerdido(ctx context.Context, tx *sql.Tx, usuario string, numero int64, ano int, caixaInformada any, raio int, preferirInformada bool, pendenciaID int64) (Novo, error) {
	chave := fmt.Sprintf("perdido:%d/%d", numero, ano)
	if err := database.Bloquear(ctx, tx, chave); err != nil {
		return Novo{}, err
	}
	procID, err := pendencias.GarantirProcesso(ctx, tx, numero, ano, nil)
	if err != nil {
		return Novo{}, err
	}
	var ativoID int64
	var vezes, caixaAtivo int
	err = tx.QueryRowContext(ctx, `UPDATE perdido_buscas SET requisitado_vezes = requisitado_vezes + 1, ultima_requisicao_por = $2,
		ultima_requisicao_em = now(), atualizado_em = now() WHERE processo_id = $1 AND status = 'em_pesquisa'
		RETURNING id, requisitado_vezes, caixa_origem`, procID, usuario).Scan(&ativoID, &vezes, &caixaAtivo)
	if err == nil {
		return Novo{ID: ativoID, Caixa: caixaAtivo, Vezes: vezes, JaEmPesquisa: true}, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return Novo{}, err
	}

	// histórico: buscas anteriores encerradas
	var qtd, maxVezes int
	var antID sql.NullInt64
	var antSt sql.NullString
	var antFim sql.NullTime
	if err := tx.QueryRowContext(ctx, `SELECT count(*), COALESCE(max(requisitado_vezes), 0) FROM perdido_buscas WHERE processo_id = $1`, procID).Scan(&qtd, &maxVezes); err != nil {
		return Novo{}, err
	}
	err = tx.QueryRowContext(ctx, `SELECT id, status, COALESCE(encerrado_em, atualizado_em, criado_em) FROM perdido_buscas
		WHERE processo_id = $1 ORDER BY COALESCE(encerrado_em, atualizado_em, criado_em) DESC LIMIT 1`, procID).Scan(&antID, &antSt, &antFim)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return Novo{}, err
	}
	vezesAcum := 1
	if qtd > 0 {
		vezesAcum = max(maxVezes, qtd) + 1
	}

	var caixa int
	var doIndice sql.NullInt64
	if err := tx.QueryRowContext(ctx, `SELECT caixa FROM processos WHERE id = $1`, procID).Scan(&doIndice); err != nil {
		return Novo{}, err
	}
	switch {
	case preferirInformada && comum.TemValor(caixaInformada):
		if caixa, err = comum.Caixa(caixaInformada); err != nil {
			return Novo{}, err
		}
	case doIndice.Valid:
		caixa = int(doIndice.Int64)
	case comum.TemValor(caixaInformada):
		if caixa, err = comum.Caixa(caixaInformada); err != nil {
			return Novo{}, err
		}
	default:
		return Novo{}, erros.Novo(erros.CaixaObrigatoria, "Caixa desconhecida. Informe a caixa (0 para caixa sequencial).")
	}

	existe, err := CaixasExistentes(ctx, tx)
	if err != nil {
		return Novo{}, err
	}
	plano := existe.Plano(caixa, raio, strconv.FormatInt(numero, 10), nil)
	var id int64
	var pend any
	if pendenciaID > 0 {
		pend = pendenciaID
	}
	var ant any
	if antID.Valid {
		ant = antID.Int64
	}
	err = tx.QueryRowContext(ctx, `INSERT INTO perdido_buscas (codigo, processo_id, caixa_origem, raio, requisitado_vezes, busca_anterior_id, pendencia_id, registrado_por)
		VALUES ('P' || nextval(pg_get_serial_sequence('scoaci.perdido_buscas', 'id'))::text, $1, $2, $3, $4, $5, $6, $7) RETURNING id`,
		procID, caixa, raio, vezesAcum, ant, pend, usuario).Scan(&id)
	if err != nil {
		return Novo{}, err
	}
	if err := gravarPlano(ctx, tx, id, plano); err != nil {
		return Novo{}, err
	}
	n := Novo{ID: id, Caixa: caixa, Vezes: vezesAcum}
	if antID.Valid {
		n.Anterior = &BuscaAnterior{Status: antSt.String, Fim: antFim.Time}
	}
	return n, nil
}

// RegistrarDaFila: o operador marca como perdido um pedido de desarquivo da fila.
func RegistrarDaFila(ctx context.Context, db *sql.DB, pendenciaID int64, caixa any, raio int, usuario string) (Novo, error) {
	var n Novo
	err := database.Transacao(ctx, db, func(tx *sql.Tx) error {
		f, err := pendencias.Buscar(ctx, tx, pendenciaID)
		if err != nil {
			return err
		}
		if f == nil || f.Status != "pendente" {
			return erros.Novo(erros.Desatualizado, "A lista mudou.")
		}
		if n, err = novoPerdido(ctx, tx, usuario, f.Numero, f.Ano, caixa, raio, false, f.ID); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `UPDATE pendencias SET status='perdido', perdido_busca_id=$2, atendido_em=now() WHERE id=$1`, f.ID, n.ID)
		return err
	})
	return n, err
}

// Criar: cadastro manual de perdido (tela Perdidos). Se houver desarquivo pendente do processo, ele é vinculado.
func Criar(ctx context.Context, db *sql.DB, numero int64, ano int, caixa any, raio int, usuario string) (Novo, error) {
	var n Novo
	err := database.Transacao(ctx, db, func(tx *sql.Tx) error {
		f, err := pendencias.PendenteDesarquivo(ctx, tx, numero, ano)
		if err != nil {
			return err
		}
		var pendID int64
		if f != nil {
			pendID = f.ID
		}
		if n, err = novoPerdido(ctx, tx, usuario, numero, ano, caixa, raio, true, pendID); err != nil {
			return err
		}
		if f != nil {
			_, err = tx.ExecContext(ctx, `UPDATE pendencias SET status='perdido', perdido_busca_id=$2, atendido_em=now() WHERE id=$1`, f.ID, n.ID)
		}
		return err
	})
	return n, err
}

// Verificar registra a busca física numa caixa do plano e devolve a mensagem.
func Verificar(ctx context.Context, db *sql.DB, id int64, caixa int, achou bool, usuario string) (string, error) {
	var msg string
	err := database.Transacao(ctx, db, func(tx *sql.Tx) error {
		var status string
		err := tx.QueryRowContext(ctx, `SELECT status FROM perdido_buscas WHERE id = $1 FOR UPDATE`, id).Scan(&status)
		if errors.Is(err, sql.ErrNoRows) {
			return erros.Novo(erros.NaoEncontrado, "Processo perdido não encontrado.")
		} else if err != nil {
			return err
		}
		if status != EmPesquisa {
			return erros.Novof(erros.RegraNegocio, "Processo não está mais em pesquisa (%s).", Rotulo[status])
		}
		var etapa sql.NullInt64
		if err := tx.QueryRowContext(ctx, `SELECT min(pop) FROM perdido_plano_itens WHERE busca_id = $1 AND caixa = $2`, id, caixa).Scan(&etapa); err != nil {
			return err
		}
		if !etapa.Valid {
			return erros.Novof(erros.RegraNegocio, "A caixa %d não faz parte do plano de busca deste processo.", caixa)
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO perdido_verificacoes (busca_id, caixa, encontrado, etapa, operador) VALUES ($1,$2,$3,$4,$5)`,
			id, caixa, achou, etapa.Int64, usuario)
		if erros.ViolouUnicidade(err, "") {
			return erros.Novof(erros.Duplicado, "A caixa %d já foi verificada para este processo.", caixa)
		}
		if err != nil {
			return err
		}
		if err := tx.QueryRowContext(ctx, `SELECT status FROM perdido_buscas WHERE id = $1`, id).Scan(&status); err != nil {
			return err
		}
		switch {
		case achou:
			msg = fmt.Sprintf("Processo encontrado na caixa %d!", caixa)
			_, err = tx.ExecContext(ctx, `UPDATE processos SET caixa = $2, atualizado_em = now() WHERE id = (SELECT processo_id FROM perdido_buscas WHERE id = $1)`, id, caixa)
			return err
		case status == Esgotado:
			msg = "Todas as caixas do plano foram verificadas sem localizar o processo: processo extraviado."
		default:
			msg = fmt.Sprintf("Caixa %d registrada.", caixa)
		}
		return nil
	})
	return msg, err
}

func verificadasSet(ctx context.Context, ex database.Executor, id int64) (map[int]bool, error) {
	rows, err := ex.QueryContext(ctx, `SELECT caixa FROM perdido_verificacoes WHERE busca_id = $1`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	m := map[int]bool{}
	for rows.Next() {
		var c int
		if err := rows.Scan(&c); err != nil {
			return nil, err
		}
		m[c] = true
	}
	return m, rows.Err()
}

func contarVerificadas(p Plano, feitas map[int]bool) int {
	n := 0
	for c := range p.CaixasUnicas() {
		if feitas[c] {
			n++
		}
	}
	return n
}

func exigirEmPesquisa(ctx context.Context, tx *sql.Tx, id int64, msgEncerrado string) (*Busca, error) {
	var st string
	err := tx.QueryRowContext(ctx, `SELECT status FROM perdido_buscas WHERE id = $1 FOR UPDATE`, id).Scan(&st)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, erros.Novo(erros.NaoEncontrado, "Não encontrado.")
	} else if err != nil {
		return nil, err
	}
	if st != EmPesquisa {
		return nil, erros.Novo(erros.RegraNegocio, msgEncerrado)
	}
	return BuscarBusca(ctx, tx, id)
}

// Editar recalcula o plano (mantém as caixas manuais do POP 4 e o histórico já verificado).
func Editar(ctx context.Context, db *sql.DB, id int64, numero int64, ano int, caixa int, raioTxt, usuario string) error {
	return database.Transacao(ctx, db, func(tx *sql.Tx) error {
		b, err := exigirEmPesquisa(ctx, tx, id, "Só edita em pesquisa.")
		if err != nil {
			return err
		}
		return editarTx(ctx, tx, b, id, numero, ano, caixa, raioTxt, usuario)
	})
}

// Reprocurar: processo extraviado volta para a pesquisa. As caixas já verificadas continuam marcadas;
// com raioTxt maior que o atual, o plano é recalculado (entram caixas novas). Sem caixa pendente, o operador
// pode acrescentar caixas personalizadas no POP 4.
func Reprocurar(ctx context.Context, db *sql.DB, id int64, raioTxt, usuario string) (*Busca, error) {
	var out *Busca
	err := database.Transacao(ctx, db, func(tx *sql.Tx) error {
		var st string
		err := tx.QueryRowContext(ctx, `SELECT status FROM perdido_buscas WHERE id = $1 FOR UPDATE`, id).Scan(&st)
		if errors.Is(err, sql.ErrNoRows) {
			return erros.Novo(erros.NaoEncontrado, "Processo perdido não encontrado.")
		} else if err != nil {
			return err
		}
		switch st {
		case EmPesquisa:
			return erros.Novo(erros.RegraNegocio, "Este processo já está em pesquisa.")
		case Encontrado:
			return erros.Novo(erros.RegraNegocio, "Este processo já foi encontrado: não precisa reprocurar.")
		}
		_, err = tx.ExecContext(ctx, `UPDATE perdido_buscas SET status = 'em_pesquisa', encerrado_em = NULL, reprocuras = reprocuras + 1,
			reprocurado_em = now(), reprocurado_por = $2, atualizado_em = now() WHERE id = $1`, id, usuario)
		if erros.ViolouUnicidade(err, "busca_ativa_uq") {
			return erros.Novo(erros.Duplicado, "Este processo já está em pesquisa em outro registro.")
		}
		if err != nil {
			return err
		}
		b, err := BuscarBusca(ctx, tx, id)
		if err != nil {
			return err
		}
		if n, e := strconv.Atoi(strings.TrimSpace(raioTxt)); e == nil && RaioValido(raioTxt) > b.Raio && n > 0 {
			if err := editarTx(ctx, tx, b, id, b.Numero, b.Ano, b.CaixaOrigem, raioTxt, usuario); err != nil {
				return err
			}
		}
		out, err = BuscarBusca(ctx, tx, id)
		return err
	})
	return out, err
}

func editarTx(ctx context.Context, tx *sql.Tx, b *Busca, id int64, numero int64, ano int, caixa int, raioTxt, usuario string) error {
	raio := b.Raio
	if n, err := strconv.Atoi(raioTxt); err == nil && n != 0 {
		raio = RaioValido(raioTxt)
	}
	antigo, err := LerPlano(ctx, tx, id)
	if err != nil {
		return err
	}
	var manuais []ItemPlano
	if b.PlanoVersao >= 2 {
		for _, it := range antigo[4] {
			if it.Manual {
				manuais = append(manuais, it)
			}
		}
	}
	existe, err := CaixasExistentes(ctx, tx)
	if err != nil {
		return err
	}
	plano := existe.Plano(caixa, raio, strconv.FormatInt(numero, 10), manuais)
	feitas, err := verificadasSet(ctx, tx, id)
	if err != nil {
		return err
	}
	if contarVerificadas(plano, feitas) >= plano.Total() {
		return erros.Novo(erros.RegraNegocio, "Aumente o raio.")
	}
	procID, err := pendencias.GarantirProcesso(ctx, tx, numero, ano, nil)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `UPDATE perdido_buscas SET processo_id=$2, caixa_origem=$3, raio=$4, plano_versao=$5, editado_por=$6, atualizado_em=now() WHERE id=$1`,
		id, procID, caixa, raio, VersaoPlano, usuario)
	if erros.ViolouUnicidade(err, "busca_ativa_uq") {
		return erros.Novof(erros.Duplicado, "O processo %d/%d já está em pesquisa em outro registro.", numero, ano)
	}
	if err != nil {
		return err
	}
	return gravarPlano(ctx, tx, id, plano)
}

// AdicionarCaixa: POP 4 personalizada.
func AdicionarCaixa(ctx context.Context, db *sql.DB, id int64, caixa int, usuario string) error {
	if caixa < 1 {
		return erros.Novof(erros.DadosInvalidos, "Informe uma caixa numerada (1 a %d).", comum.MaxCaixa)
	}
	return database.Transacao(ctx, db, func(tx *sql.Tx) error {
		b, err := exigirEmPesquisa(ctx, tx, id, "O processo não está mais em pesquisa.")
		if err != nil {
			return err
		}
		if b.PlanoVersao < 2 {
			return erros.Novo(erros.RegraNegocio, "Este processo usa o plano antigo. Edite-o (botão Editar) para recalcular os POPs 1 a 4.")
		}
		plano, err := LerPlano(ctx, tx, id)
		if err != nil {
			return err
		}
		if caixa == b.CaixaOrigem || plano.CaixasUnicas()[caixa] {
			return erros.Novof(erros.Duplicado, "A caixa %d já consta no plano de busca.", caixa)
		}
		feitas, err := verificadasSet(ctx, tx, id)
		if err != nil {
			return err
		}
		if feitas[caixa] {
			return erros.Novof(erros.Duplicado, "A caixa %d já foi verificada para este processo.", caixa)
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO perdido_plano_caixas (busca_id, caixa) VALUES ($1, $2)`, id, caixa); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO perdido_plano_itens (busca_id, caixa, pop, ordem, motivo, manual) VALUES ($1, $2, 4, $3, $4, true)`,
			id, caixa, len(plano[4]), "personalizada ("+usuario+")")
		if err == nil {
			_, err = tx.ExecContext(ctx, `UPDATE perdido_buscas SET editado_por=$2, atualizado_em=now() WHERE id=$1`, id, usuario)
		}
		return err
	})
}

// RemoverCaixa: só caixas manuais ainda não verificadas.
func RemoverCaixa(ctx context.Context, db *sql.DB, id int64, caixa int, usuario string) error {
	return database.Transacao(ctx, db, func(tx *sql.Tx) error {
		if _, err := exigirEmPesquisa(ctx, tx, id, "O processo não está mais em pesquisa."); err != nil {
			return err
		}
		plano, err := LerPlano(ctx, tx, id)
		if err != nil {
			return err
		}
		var restante []ItemPlano
		achou := false
		for _, it := range plano[4] {
			if it.Caixa == caixa && it.Manual {
				achou = true
				continue
			}
			restante = append(restante, it)
		}
		if !achou {
			return erros.Novo(erros.NaoEncontrado, "Caixa personalizada não encontrada no POP 4.")
		}
		feitas, err := verificadasSet(ctx, tx, id)
		if err != nil {
			return err
		}
		if feitas[caixa] {
			return erros.Novof(erros.RegraNegocio, "A caixa %d já foi verificada e não pode ser removida.", caixa)
		}
		plano[4] = restante
		if contarVerificadas(plano, feitas) >= plano.Total() {
			return erros.Novo(erros.RegraNegocio, "Não restaria nenhuma caixa pendente no plano.")
		}
		if err := gravarPlano(ctx, tx, id, plano); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `UPDATE perdido_buscas SET editado_por=$2, atualizado_em=now() WHERE id=$1`, id, usuario)
		return err
	})
}

// Excluir remove a busca. Se estava em pesquisa, devolve à fila os pedidos que tinham virado "perdido".
func Excluir(ctx context.Context, db *sql.DB, id int64) (string, error) {
	var proc string
	err := database.Transacao(ctx, db, func(tx *sql.Tx) error {
		b, err := BuscarBusca(ctx, tx, id)
		if err != nil {
			return err
		}
		if b == nil {
			return erros.Novo(erros.NaoEncontrado, "Não encontrado.")
		}
		proc = fmt.Sprintf("%d/%d", b.Numero, b.Ano)
		if b.Status == EmPesquisa {
			rows, err := tx.QueryContext(ctx, `SELECT id, processo_id, tipo, pedido_vezes FROM pendencias WHERE perdido_busca_id = $1 AND status = 'perdido'`, id)
			if err != nil {
				return err
			}
			type lig struct {
				id, proc int64
				tipo     string
				vezes    int
			}
			var ligadas []lig
			for rows.Next() {
				var l lig
				if err := rows.Scan(&l.id, &l.proc, &l.tipo, &l.vezes); err != nil {
					rows.Close()
					return err
				}
				ligadas = append(ligadas, l)
			}
			rows.Close()
			for _, l := range ligadas {
				// se já existe outro pedido aberto do mesmo processo, soma os pedidos nele em vez de duplicar
				r, err := tx.ExecContext(ctx, `UPDATE pendencias SET pedido_vezes = pedido_vezes + $3 WHERE processo_id = $1 AND tipo = $2 AND status = 'pendente'`, l.proc, l.tipo, l.vezes)
				if err != nil {
					return err
				}
				if n, _ := r.RowsAffected(); n > 0 {
					if _, err := tx.ExecContext(ctx, `DELETE FROM pendencias WHERE id = $1`, l.id); err != nil {
						return err
					}
					continue
				}
				if _, err := tx.ExecContext(ctx, `UPDATE pendencias SET status='pendente', perdido_busca_id=NULL, atendido_em=NULL WHERE id=$1`, l.id); err != nil {
					return err
				}
			}
		}
		_, err = tx.ExecContext(ctx, `DELETE FROM perdido_buscas WHERE id = $1`, id)
		return err
	})
	return proc, err
}

// Grafico: últimos 30 dias com registro/encerramento.
type DiaGrafico struct {
	Dia                                 time.Time
	Registrados, Encontrados, Esgotados int
}

func Grafico(ctx context.Context, ex database.Executor) ([]DiaGrafico, error) {
	rows, err := ex.QueryContext(ctx, `WITH ev AS (
		  SELECT (criado_em AT TIME ZONE 'America/Sao_Paulo')::date AS dia, 1 AS reg, 0 AS enc, 0 AS esg FROM perdido_buscas
		  UNION ALL
		  SELECT (COALESCE(encerrado_em, atualizado_em, criado_em) AT TIME ZONE 'America/Sao_Paulo')::date,
		         0, (status='encontrado')::int, (status='esgotado')::int FROM perdido_buscas WHERE status <> 'em_pesquisa')
		SELECT dia, sum(reg)::int, sum(enc)::int, sum(esg)::int FROM ev GROUP BY dia ORDER BY dia DESC LIMIT 30`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []DiaGrafico
	for rows.Next() {
		var d DiaGrafico
		if err := rows.Scan(&d.Dia, &d.Registrados, &d.Encontrados, &d.Esgotados); err != nil {
			return nil, err
		}
		out = append([]DiaGrafico{d}, out...)
	}
	return out, rows.Err()
}

// CaixasExistentes: conjunto das caixas cadastradas (planos de busca só sugerem caixas que existem).
// Lê as caixas já agrupadas em FAIXAS contínuas (técnica gaps-and-islands): o cadastro tem ~12,6 mil caixas
// quase todas em sequência, então chegam poucas linhas em vez de uma por caixa (auditoria P2).
func CaixasExistentes(ctx context.Context, ex database.Executor) (Existe, error) {
	rows, err := ex.QueryContext(ctx, `SELECT min(numero), max(numero)
		FROM (SELECT numero, numero - row_number() OVER (ORDER BY numero) AS grupo FROM caixas) f
		GROUP BY grupo ORDER BY 1`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var faixas [][2]int
	for rows.Next() {
		var f [2]int
		if err := rows.Scan(&f[0], &f[1]); err != nil {
			return nil, err
		}
		faixas = append(faixas, f)
	}
	return func(c int) bool {
		i := sort.Search(len(faixas), func(i int) bool { return faixas[i][1] >= c })
		return i < len(faixas) && faixas[i][0] <= c
	}, rows.Err()
}
