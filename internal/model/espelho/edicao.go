package espelho

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"scoaci/internal/model/auditoria"
	"scoaci/internal/model/erros"
	"scoaci/internal/model/pendencias"
	"scoaci/internal/platform/database"
)

// Coluna editável pela planilha: tipo SQL usado no cast (o banco valida o resto: CHECKs, chaves estrangeiras).
type Coluna struct {
	Nome        string
	Tipo        string // bigint | smallint | caixa_num | text
	Obrigatoria bool   // exigida na inserção
}

// Regra do espelho reverso de uma aba. Abas sem regra são somente leitura.
// Só entram aqui cadastros simples, sem fluxo de negócio; pedidos de rearquivo/desarquivo chegam pela aba
// "Entrada" (RegistrarPedido), que passa pelas mesmas regras do site.
type Regra struct {
	Inserir          []Coluna
	Editar           []string
	TocaAtualizadoEm bool
}

var Regras = map[string]Regra{
	"processos": {
		Inserir:          []Coluna{{"numero", "bigint", true}, {"ano", "smallint", true}, {"caixa", "caixa_num", false}},
		Editar:           []string{"caixa"},
		TocaAtualizadoEm: true,
	},
	"caixas": {
		Inserir: []Coluna{{"numero", "caixa_num", true}, {"setor_id", "smallint", false}, {"assunto", "text", false},
			{"localizacao", "text", false}, {"observacao", "text", false}},
		Editar: []string{"setor_id", "assunto", "localizacao", "observacao"},
	},
	"setores": {
		Inserir: []Coluna{{"nome", "text", true}, {"grupo", "text", false}},
		Editar:  []string{"nome", "grupo"},
	},
}

func (r Regra) coluna(nome string) *Coluna {
	for i := range r.Inserir {
		if r.Inserir[i].Nome == nome {
			return &r.Inserir[i]
		}
	}
	return nil
}

func (r Regra) editavel(nome string) bool {
	for _, c := range r.Editar {
		if c == nome {
			return true
		}
	}
	return false
}

// Resultado de uma edição/inserção: a linha como ficou no banco, já no formato da planilha.
type Resultado struct {
	PK      string `json:"pk"`
	Valores []any  `json:"valores"`
}

func invalido(f string, a ...any) error { return erros.Novof(erros.DadosInvalidos, f, a...) }

// AplicarEdicao grava na tabela as colunas alteradas numa linha da planilha.
func AplicarEdicao(ctx context.Context, db *sql.DB, aba, pk string, valores map[string]string, autor string) (Resultado, error) {
	tb, regra, err := regraDe(aba)
	if err != nil {
		return Resultado{}, err
	}
	if pk == "" {
		return Resultado{}, invalido("linha sem chave (coluna pk vazia)")
	}
	if len(valores) == 0 {
		return Resultado{}, invalido("nada para alterar")
	}
	cols := chavesOrdenadas(valores)
	var sets []string
	var args []any
	for _, c := range cols {
		if !regra.editavel(c) {
			return Resultado{}, invalido("a coluna %q da aba %q é somente leitura", c, aba)
		}
		args = append(args, nulo(valores[c]))
		sets = append(sets, fmt.Sprintf("%s = $%d::%s", ident(c), len(args), regra.coluna(c).Tipo))
	}
	if regra.TocaAtualizadoEm {
		sets = append(sets, "atualizado_em = now()")
	}
	pkCol := tb.PK[0]
	args = append(args, pk)
	q := fmt.Sprintf(`UPDATE %s SET %s WHERE %s = $%d::%s RETURNING to_jsonb(%s.*)::text`,
		ident(tb.Nome), strings.Join(sets, ", "), ident(pkCol), len(args), tipoPK(regra, pkCol), ident(tb.Nome))
	return gravar(ctx, db, tb, q, args, autor, "PLANILHA_EDITAR", fmt.Sprintf("Editou pela planilha %s %s: %s", aba, pk, resumo(valores)))
}

// AplicarInsercao cria uma linha a partir de uma linha nova (sem pk) da planilha.
func AplicarInsercao(ctx context.Context, db *sql.DB, aba string, valores map[string]string, autor string) (Resultado, error) {
	tb, regra, err := regraDe(aba)
	if err != nil {
		return Resultado{}, err
	}
	var faltam []string
	for _, c := range regra.Inserir {
		if c.Obrigatoria && strings.TrimSpace(valores[c.Nome]) == "" {
			faltam = append(faltam, c.Nome)
		}
	}
	if len(faltam) > 0 {
		return Resultado{}, invalido("preencha: %s", strings.Join(faltam, ", "))
	}
	var nomes, marcas []string
	var args []any
	for _, c := range chavesOrdenadas(valores) {
		col := regra.coluna(c)
		if col == nil {
			if strings.TrimSpace(valores[c]) == "" {
				continue // coluna calculada pelo banco (id, datas...) deixada em branco
			}
			return Resultado{}, invalido("a coluna %q não pode ser preenchida numa linha nova de %q", c, aba)
		}
		args = append(args, nulo(valores[c]))
		nomes = append(nomes, ident(c))
		marcas = append(marcas, fmt.Sprintf("$%d::%s", len(args), col.Tipo))
	}
	q := fmt.Sprintf(`INSERT INTO %s (%s) VALUES (%s) RETURNING to_jsonb(%s.*)::text`,
		ident(tb.Nome), strings.Join(nomes, ", "), strings.Join(marcas, ", "), ident(tb.Nome))
	return gravar(ctx, db, tb, q, args, autor, "PLANILHA_INSERIR", fmt.Sprintf("Inseriu pela planilha em %s: %s", aba, resumo(valores)))
}

func gravar(ctx context.Context, db *sql.DB, tb *Tabela, q string, args []any, autor, acao, detalhes string) (Resultado, error) {
	var linha string
	err := database.Transacao(ctx, db, func(tx *sql.Tx) error {
		if err := tx.QueryRowContext(ctx, q, args...).Scan(&linha); err != nil {
			return traduzir(err)
		}
		auditoria.Registrar(ctx, tx, Autor(autor), acao, detalhes)
		return nil
	})
	if err != nil {
		return Resultado{}, err
	}
	var m map[string]any
	if err := json.Unmarshal([]byte(linha), &m); err != nil {
		return Resultado{}, err
	}
	partes := make([]string, len(tb.PK))
	for i, c := range tb.PK {
		partes[i] = fmt.Sprint(valorExibido(m[c]))
	}
	vals, err := tb.Projetar(json.RawMessage(linha))
	return Resultado{PK: strings.Join(partes, "|"), Valores: vals}, err
}

// RegistrarPedido: linha da aba "Entrada" → pedido de rearquivo/desarquivo, pelas regras do site.
func RegistrarPedido(ctx context.Context, db *sql.DB, tipo, numero, ano, caixa, autor string) (pendencias.ResultadoPedidos, error) {
	tipo = strings.ToLower(strings.TrimSpace(tipo))
	if tipo != "rearquivo" && tipo != "desarquivo" {
		return pendencias.ResultadoPedidos{}, invalido("tipo deve ser rearquivo ou desarquivo")
	}
	n, err1 := strconv.ParseInt(strings.TrimSpace(numero), 10, 64)
	a, err2 := strconv.Atoi(strings.TrimSpace(ano))
	if err1 != nil || err2 != nil || n <= 0 || a < 1900 || a > 2100 {
		return pendencias.ResultadoPedidos{}, invalido("número/ano inválidos")
	}
	it := pendencias.Item{Numero: n, Ano: a}
	if s := strings.TrimSpace(caixa); s != "" {
		cx, err := strconv.Atoi(s)
		if err != nil || cx < 0 || cx > 12500 {
			return pendencias.ResultadoPedidos{}, invalido("caixa inválida")
		}
		it.Caixa = &cx
	}
	r, err := pendencias.RegistrarPedidos(ctx, db, tipo, Autor(autor), "planilha", []pendencias.Item{it})
	if err != nil {
		return r, traduzir(err)
	}
	auditoria.RegistrarProcessos(ctx, db, Autor(autor), "PLANILHA_PEDIDO", fmt.Sprintf("Pedido de %s pela planilha: processo %d/%d", tipo, n, a), r.Processos)
	return r, nil
}

// Autor identifica quem editou a planilha na auditoria e nos registros.
func Autor(email string) string {
	email = strings.TrimSpace(email)
	if email == "" {
		return "Planilha"
	}
	if len(email) > 50 {
		email = email[:50]
	}
	return "Planilha (" + email + ")"
}

func regraDe(aba string) (*Tabela, Regra, error) {
	tb := Buscar(aba)
	regra, ok := Regras[aba]
	if tb == nil || !ok {
		return nil, Regra{}, invalido("a aba %q é somente leitura: altere pelo site", aba)
	}
	return tb, regra, nil
}

func tipoPK(r Regra, col string) string {
	if c := r.coluna(col); c != nil {
		return c.Tipo
	}
	return "bigint"
}

func traduzir(err error) error {
	if erros.Como(err) != nil {
		return err
	}
	if errors.Is(err, sql.ErrNoRows) {
		return invalido("linha não encontrada no banco (foi apagada?)")
	}
	switch erros.CodigoSQL(err) {
	case "23503":
		return invalido("referência inexistente (ex.: caixa ou setor não cadastrado)")
	case "23505":
		return invalido("já existe um registro com esses dados")
	case "23514", "23502":
		return invalido("valor fora das regras do sistema")
	case "22P02", "22003", "22001":
		return invalido("valor em formato inválido")
	}
	return err
}

func nulo(s string) any {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	return strings.TrimSpace(s)
}

func ident(s string) string { return `"` + strings.ReplaceAll(s, `"`, `""`) + `"` }

func chavesOrdenadas(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func resumo(m map[string]string) string {
	var p []string
	for _, k := range chavesOrdenadas(m) {
		v := m[k]
		if len(v) > 60 {
			v = v[:60] + "…"
		}
		p = append(p, k+"="+v)
	}
	return strings.Join(p, ", ")
}
