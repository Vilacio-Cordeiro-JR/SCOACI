// Package etl migra os dados do Firestore (Apps Script) para o PostgreSQL (F7).
//
// Fontes: a API REST do Firestore (token do gcloud) ou uma pasta com um JSON por coleção.
// A carga roda em UMA transação: ou migra tudo, ou nada. Sessões, notificações e estatísticas não são migradas
// (sessões: todos entram de novo; notificações: retenção de 14 dias; estatísticas: recalculadas por consulta).
package etl

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"scoaci/internal/model/comum"
	"scoaci/internal/model/perdidos"
	"scoaci/internal/platform/database"
)

// Doc é um documento já decodificado: campos simples + "_id".
type Doc map[string]any

// Decodificar converte o formato tipado da REST do Firestore ({"stringValue": ...}) em valores Go.
func Decodificar(campos map[string]any) Doc {
	d := Doc{}
	for k, v := range campos {
		d[k] = valor(v)
	}
	return d
}

func valor(v any) any {
	m, ok := v.(map[string]any)
	if !ok {
		return v
	}
	for tipo, x := range m {
		switch tipo {
		case "stringValue", "referenceValue":
			return x
		case "integerValue":
			n, _ := strconv.ParseInt(fmt.Sprint(x), 10, 64)
			return float64(n)
		case "doubleValue":
			return x
		case "booleanValue":
			return x
		case "nullValue":
			return nil
		case "timestampValue":
			t, _ := time.Parse(time.RFC3339Nano, fmt.Sprint(x))
			return t
		case "arrayValue":
			var out []any
			if arr, ok := x.(map[string]any)["values"].([]any); ok {
				for _, e := range arr {
					out = append(out, valor(e))
				}
			}
			return out
		case "mapValue":
			if f, ok := x.(map[string]any)["fields"].(map[string]any); ok {
				return map[string]any(Decodificar(f))
			}
			return map[string]any{}
		}
	}
	return nil
}

// ----------------------------------------------------------------- leitores tolerantes

func (d Doc) txt(k string) string { return strings.TrimSpace(comum.Texto(d[k])) }
func (d Doc) num(k string) int64 {
	n, _ := strconv.ParseFloat(strings.TrimSpace(comum.Texto(d[k])), 64)
	return int64(n)
}
func (d Doc) caixa(k string) any {
	if c := comum.CaixaTolerante(d.txt(k)); c != nil {
		return int64(*c)
	}
	return nil
}
func (d Doc) data(k string) any {
	switch x := d[k].(type) {
	case time.Time:
		if !x.IsZero() {
			return x
		}
	case string:
		if t, err := time.Parse(time.RFC3339Nano, x); err == nil {
			return t
		}
	}
	return nil
}
func (d Doc) dataOu(k string, padrao time.Time) time.Time {
	if t, ok := d.data(k).(time.Time); ok {
		return t
	}
	return padrao
}
func (d Doc) lista(k string) []string {
	var l []any
	switch x := d[k].(type) {
	case []any:
		l = x
	case string:
		_ = json.Unmarshal([]byte(x), &l)
	}
	out := []string{}
	for _, v := range l {
		if s := strings.TrimSpace(comum.Texto(v)); s != "" {
			out = append(out, s)
		}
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

// ----------------------------------------------------------------- carga

// Fonte = coleções do Firestore já decodificadas.
type Fonte map[string][]Doc

// Relatorio: contagens origem -> destino por coleção, e avisos.
type Relatorio struct {
	Origem  map[string]int
	Destino map[string]int
	Avisos  []string
}

func (r *Relatorio) aviso(f string, a ...any) { r.Avisos = append(r.Avisos, fmt.Sprintf(f, a...)) }

var statusOS = map[string]string{"Pendente": "pendente", "Agendada": "agendada", "Em Andamento": "em_andamento", "Concluída": "concluida", "Recusada": "recusada"}
var statusPerd = map[string]string{"Em Pesquisa": "em_pesquisa", "Encontrado": "encontrado", "Esgotado": "esgotado", "Extraviado": "esgotado"}

// Andamento recebe mensagens de progresso da carga (o comando etl-firestore imprime na tela).
var Andamento = func(string) {}

// Carregar grava tudo em uma transação. substituir=true apaga os dados atuais antes (ensaio repetível).
func Carregar(ctx context.Context, db *sql.DB, f Fonte, substituir bool) (*Relatorio, error) {
	rel := &Relatorio{Origem: map[string]int{}, Destino: map[string]int{}}
	mapaPendencia = map[string]int64{}
	for k, v := range f {
		rel.Origem[k] = len(v)
	}
	err := database.Transacao(ctx, db, func(tx *sql.Tx) error {
		if substituir {
			if _, err := tx.ExecContext(ctx, `TRUNCATE perdido_verificacoes, perdido_plano_itens, perdido_plano_caixas, perdido_buscas,
				pendencia_pedidos, pendencias, processos, os_eventos, ordens_servico, os_recorrentes, notificacao_leituras, notificacoes,
				usuario_push, sessoes, login_bloqueios, usuarios RESTART IDENTITY CASCADE`); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `DELETE FROM cargos WHERE NOT sistema`); err != nil {
				return err
			}
		}
		etapas := []struct {
			nome string
			fn   func(context.Context, *sql.Tx, Fonte, *Relatorio) error
		}{{"cargos", cargos}, {"usuarios", usuarios}, {"processos", processos}, {"pendencias", pendenciasEtl},
			{"perdidos", perdidosEtl}, {"os_recorrentes", recorrentes}, {"ordens_servico", ordensEtl}}
		for _, e := range etapas {
			inicio := time.Now()
			Andamento(fmt.Sprintf("gravando %-15s ...", e.nome))
			if err := e.fn(ctx, tx, f, rel); err != nil {
				return fmt.Errorf("%s: %w", e.nome, err)
			}
			Andamento(fmt.Sprintf("gravado  %-15s em %s", e.nome, time.Since(inicio).Round(time.Second)))
		}
		for _, t := range []string{"usuarios", "cargos", "processos", "pendencias", "perdido_buscas", "perdido_verificacoes", "ordens_servico", "os_recorrentes"} {
			var n int
			if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM `+t).Scan(&n); err != nil {
				return err
			}
			rel.Destino[t] = n
		}
		return nil
	})
	return rel, err
}

func cargos(ctx context.Context, tx *sql.Tx, f Fonte, rel *Relatorio) error {
	for _, d := range f["cargos"] {
		nome := d.txt("nome")
		if nome == "" || nome == "ADM" || nome == "Operador" || nome == "Supervisor" {
			continue
		}
		peso := max(1, min(3, int(d.num("peso"))))
		if _, err := tx.ExecContext(ctx, `INSERT INTO cargos (nome, peso, criado_por) VALUES ($1,$2,$3) ON CONFLICT (nome) DO NOTHING`, nome, peso, d.txt("criadoPor")); err != nil {
			return err
		}
	}
	return nil
}

func usuarios(ctx context.Context, tx *sql.Tx, f Fonte, rel *Relatorio) error {
	for _, d := range f["usuarios"] {
		nome, cargo := d.txt("nome"), d.txt("cargo")
		if nome == "" {
			rel.aviso("usuário sem nome ignorado (%s)", d.txt("_id"))
			continue
		}
		if cargo == "Administrador" || cargo == "" {
			cargo = map[bool]string{true: "ADM", false: "Operador"}[cargo == "Administrador"]
		}
		alg, salt := "legado_sha256", any(nil)
		if s := d.txt("salt"); s != "" {
			alg, salt = "legado_sha256_salt", s
		}
		r, err := tx.ExecContext(ctx, `INSERT INTO usuarios (nome, cargo_id, senha_hash, senha_algoritmo, senha_salt_legado)
			SELECT $1, id, $2, $3, $4 FROM cargos WHERE nome = $5 ON CONFLICT (nome) DO NOTHING`, nome, d.txt("hash"), alg, salt, cargo)
		if err != nil {
			return err
		}
		if n, _ := r.RowsAffected(); n == 0 {
			rel.aviso("usuário %q não migrado (cargo %q inexistente ou nome repetido)", nome, cargo)
		}
	}
	return nil
}

func processoID(ctx context.Context, tx *sql.Tx, numero string, ano int64, caixa any) (int64, error) {
	n, err := strconv.ParseInt(comum.Norm(numero), 10, 64)
	if err != nil || n <= 0 || ano < 1900 || ano > 2100 {
		return 0, fmt.Errorf("processo inválido %q/%d", numero, ano)
	}
	var id int64
	err = tx.QueryRowContext(ctx, `INSERT INTO processos (numero, ano, caixa) VALUES ($1,$2,$3)
		ON CONFLICT (numero, ano) DO UPDATE SET caixa = COALESCE(EXCLUDED.caixa, processos.caixa) RETURNING id`, n, ano, caixa).Scan(&id)
	return id, err
}

func processos(ctx context.Context, tx *sql.Tx, f Fonte, rel *Relatorio) error {
	for _, d := range f["processos"] {
		if _, err := processoID(ctx, tx, d.txt("numero"), d.num("ano"), d.caixa("caixa")); err != nil {
			rel.aviso("índice ignorado: %v", err)
		}
	}
	return nil
}

var mapaPendencia = map[string]int64{} // id antigo -> novo (preenchido na carga)

func pendenciasEtl(ctx context.Context, tx *sql.Tx, f Fonte, rel *Relatorio) error {
	docs := append([]Doc(nil), f["pendencias"]...)
	sort.SliceStable(docs, func(i, j int) bool {
		return docs[i].dataOu("ts", time.Time{}).Before(docs[j].dataOu("ts", time.Time{}))
	})
	for i, d := range docs {
		if i > 0 && i%100 == 0 {
			Andamento(fmt.Sprintf("  pendências: %d de %d", i, len(docs)))
		}
		tipo, st := d.txt("tipo"), d.txt("status")
		if (tipo != "rearquivo" && tipo != "desarquivo") || (st != "pendente" && st != "concluido" && st != "perdido") {
			rel.aviso("pendência %s com tipo/status inválido (%s/%s)", d.txt("_id"), tipo, st)
			continue
		}
		pid, err := processoID(ctx, tx, d.txt("numero"), d.num("ano"), nil)
		if err != nil {
			rel.aviso("pendência %s: %v", d.txt("_id"), err)
			continue
		}
		ts := d.dataOu("ts", comum.Agora())
		at := d.data("atendidoEm")
		if st == "concluido" && at == nil {
			at = ts
		}
		vezes := max(1, d.num("pedidoVezes"))
		var id int64
		err = tx.QueryRowContext(ctx, `INSERT INTO pendencias (tipo, processo_id, caixa, status, pedido_vezes, registrado_por, criado_em, atendido_por, atendido_em)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)
			ON CONFLICT (processo_id, tipo) WHERE status = 'pendente' DO UPDATE SET pedido_vezes = pendencias.pedido_vezes + EXCLUDED.pedido_vezes
			RETURNING id`, tipo, pid, d.caixa("caixa"), st, vezes, nvl(d.txt("registradoPor"), "Sistema"), ts, nulo(d.txt("atendidoPor")), at).Scan(&id)
		if err != nil {
			return fmt.Errorf("pendência %s: %w", d.txt("_id"), err)
		}
		mapaPendencia[d.txt("_id")] = id
	}
	return nil
}

func nvl(s, p string) string {
	if s == "" {
		return p
	}
	return s
}
func nulo(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// planoDoGAS converte o JSON {"1":[[caixa,motivo,"manual"?],...]} em Plano.
func planoDoGAS(txt string) perdidos.Plano {
	var bruto map[string][][]any
	_ = json.Unmarshal([]byte(txt), &bruto)
	p := perdidos.Plano{1: {}, 2: {}, 3: {}, 4: {}}
	for k, itens := range bruto {
		pop, _ := strconv.Atoi(k)
		if pop < 1 || pop > 4 {
			continue
		}
		for _, it := range itens {
			if len(it) < 2 {
				continue
			}
			c, err := strconv.Atoi(comum.Texto(it[0]))
			if err != nil || c < 0 || c > comum.MaxCaixa {
				continue
			}
			p[pop] = append(p[pop], perdidos.ItemPlano{Caixa: c, Motivo: comum.Texto(it[1]), Manual: len(it) > 2 && it[2] == "manual" && pop == 4})
		}
	}
	return p
}

func perdidosEtl(ctx context.Context, tx *sql.Tx, f Fonte, rel *Relatorio) error {
	logs := map[string][]Doc{}
	for _, l := range f["logs"] {
		logs[l.txt("perdidoId")] = append(logs[l.txt("perdidoId")], l)
	}
	docs := append([]Doc(nil), f["perdidos"]...)
	sort.SliceStable(docs, func(i, j int) bool {
		return docs[i].dataOu("ts", time.Time{}).Before(docs[j].dataOu("ts", time.Time{}))
	})
	for _, d := range docs {
		antigo := d.txt("_id")
		pid, err := processoID(ctx, tx, d.txt("numero"), d.num("ano"), nil)
		if err != nil {
			rel.aviso("perdido %s: %v", antigo, err)
			continue
		}
		st, ok := statusPerd[d.txt("status")]
		if !ok {
			rel.aviso("perdido %s com status %q", antigo, d.txt("status"))
			continue
		}
		origem := d.caixa("caixaOrigem")
		if origem == nil {
			rel.aviso("perdido %s sem caixa de origem", antigo)
			continue
		}
		var id int64
		err = tx.QueryRowContext(ctx, `INSERT INTO perdido_buscas (codigo, processo_id, caixa_origem, raio, status, plano_versao, requisitado_vezes, registrado_por, criado_em)
			VALUES ($1,$2,$3,$4,'em_pesquisa',$5,$6,$7,$8) RETURNING id`, "GAS-"+antigo, pid, origem, max(1, min(50, d.num("raio"))),
			max(1, d.num("planoVersao")), max(1, d.num("requisitadoVezes")), nvl(d.txt("registradoPor"), "Sistema"), d.dataOu("ts", comum.Agora())).Scan(&id)
		if err != nil {
			return fmt.Errorf("perdido %s: %w", antigo, err)
		}
		plano := planoDoGAS(d.txt("plano"))
		for c := range plano.CaixasUnicas() {
			if _, err := tx.ExecContext(ctx, `INSERT INTO perdido_plano_caixas (busca_id, caixa) VALUES ($1,$2)`, id, c); err != nil {
				return err
			}
		}
		for pop := 1; pop <= 4; pop++ {
			for i, it := range plano[pop] {
				if _, err := tx.ExecContext(ctx, `INSERT INTO perdido_plano_itens (busca_id, caixa, pop, ordem, motivo, manual) VALUES ($1,$2,$3,$4,$5,$6)
					ON CONFLICT DO NOTHING`, id, it.Caixa, pop, i, it.Motivo, it.Manual); err != nil {
					return err
				}
			}
		}
		ls := logs[antigo]
		sort.SliceStable(ls, func(i, j int) bool { return ls[i].dataOu("ts", time.Time{}).Before(ls[j].dataOu("ts", time.Time{})) })
		for _, l := range ls {
			c := l.caixa("caixa")
			if c == nil {
				continue
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO perdido_plano_caixas (busca_id, caixa) VALUES ($1,$2) ON CONFLICT DO NOTHING`, id, c); err != nil {
				return err
			}
			etapa := max(1, min(4, l.num("etapa")))
			// savepoint: uma verificação recusada (ex.: depois do "encontrado") não invalida a carga inteira
			if _, err := tx.ExecContext(ctx, `SAVEPOINT verif`); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO perdido_verificacoes (busca_id, caixa, encontrado, etapa, operador, verificado_em) VALUES ($1,$2,$3,$4,$5,$6)
				ON CONFLICT DO NOTHING`, id, c, l.txt("resultado") == "Encontrado", etapa, nvl(l.txt("operador"), "Sistema"), l.dataOu("ts", comum.Agora())); err != nil {
				rel.aviso("verificação %s/caixa %v não migrada: %v", antigo, c, err)
				if _, err := tx.ExecContext(ctx, `ROLLBACK TO SAVEPOINT verif`); err != nil {
					return err
				}
			}
		}
		// estado final exatamente como no GAS
		fim := d.dataOu("encerradoEm", d.dataOu("atualizadoEm", d.dataOu("ts", comum.Agora())))
		var achada any
		if st == "encontrado" {
			achada = d.caixa("caixaEncontrada")
		}
		var enc any
		if st != "em_pesquisa" {
			enc = fim
		}
		if _, err := tx.ExecContext(ctx, `UPDATE perdido_buscas SET status=$2, caixa_encontrada=$3, encerrado_em=$4, atualizado_em=$5 WHERE id=$1`,
			id, st, achada, enc, d.dataOu("atualizadoEm", fim)); err != nil {
			return fmt.Errorf("perdido %s (estado final): %w", antigo, err)
		}
		if pend := d.txt("pendenciaId"); pend != "" {
			if nid, ok := mapaPendencia[pend]; ok {
				_, _ = tx.ExecContext(ctx, `UPDATE pendencias SET perdido_busca_id=$2 WHERE id=$1`, nid, id)
			}
		}
	}
	// busca anterior: a mais recente encerrada antes de cada busca do mesmo processo
	_, err := tx.ExecContext(ctx, `UPDATE perdido_buscas b SET busca_anterior_id = (SELECT a.id FROM perdido_buscas a
		WHERE a.processo_id = b.processo_id AND a.id <> b.id AND a.criado_em < b.criado_em ORDER BY a.criado_em DESC LIMIT 1)`)
	return err
}

func recorrentes(ctx context.Context, tx *sql.Tx, f Fonte, rel *Relatorio) error {
	for _, d := range f["os_recorrentes"] {
		dias := []string{}
		for _, x := range d.lista("dias") {
			dias = append(dias, x)
		}
		h, dd := d.lista("horarios"), dias
		if len(h) == 0 || len(dd) == 0 {
			rel.aviso("recorrente %q sem horários/dias", d.txt("nome"))
			continue
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO os_recorrentes (nome, classe_servico, descricao, prioridade, dias_semana, horarios, destinos, ativo, criado_por, criado_cargo, criado_em)
			VALUES ($1,$2,$3,$4,$5::smallint[],$6::text[],$7::text[],$8,$9,$10,$11)`, d.txt("nome"), d.txt("classeServico"), d.txt("descricao"),
			max(1, min(5, nvlInt(d.num("prioridadeValor"), 2))), "{"+strings.Join(dd, ",")+"}", arrayPG(h), arrayPG(d.lista("destinos")),
			d["ativo"] == true, nvl(d.txt("criadoPor"), "Sistema"), nvl(d.txt("criadoCargo"), "ADM"), d.dataOu("criadoEm", comum.Agora())); err != nil {
			return fmt.Errorf("recorrente %q: %w", d.txt("nome"), err)
		}
	}
	return nil
}

func nvlInt(n, p int64) int64 {
	if n == 0 {
		return p
	}
	return n
}

func ordensEtl(ctx context.Context, tx *sql.Tx, f Fonte, rel *Relatorio) error {
	maxSeq := int64(0)
	for _, d := range f["ordens_servico"] {
		st, ok := statusOS[d.txt("status")]
		if !ok {
			st = "pendente"
		}
		seq := d.num("sequencial")
		if seq <= 0 {
			rel.aviso("OS %s sem sequencial", d.txt("_id"))
			continue
		}
		maxSeq = max(maxSeq, seq)
		criado := d.dataOu("criadoEm", comum.Agora())
		just := nulo(d.txt("justificativaRecusa"))
		if st == "recusada" && just == nil {
			just = "(migrado sem justificativa)"
		}
		ag := d.data("agendadoPara")
		if st == "agendada" && ag == nil {
			st = "pendente"
		}
		conc := d.data("concluidoEm")
		if st == "concluida" && conc == nil {
			conc = d.dataOu("atualizadoEm", criado)
		}
		var id int64
		err := tx.QueryRowContext(ctx, `INSERT INTO ordens_servico (codigo, sequencial, classe_servico, descricao, prioridade, status, solicitante_nome, solicitante_cargo, destinos,
			atendido_por, atendido_em, agendado_para, agendado_por, agendado_obs, recusado_por, recusado_em, justificativa_recusa, concluido_por, concluido_em,
			recorrente_nome, ocorrencia, ocorrencia_chave, criado_em, atualizado_em)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9::text[],$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22,$23,$24) RETURNING id`,
			d.txt("codigo"), seq, d.txt("classeServico"), d.txt("descricao"), max(1, min(5, nvlInt(d.num("prioridadeValor"), 2))), st,
			nvl(d.txt("solicitanteNome"), "Operador"), nvl(d.txt("solicitanteCargo"), "Operador"), arrayPG(d.lista("destinos")),
			nulo(d.txt("atendidoPor")), d.data("atendidoEm"), ag, nulo(d.txt("agendadoPor")), nulo(d.txt("agendadoObs")),
			nulo(d.txt("recusadoPor")), d.data("recusadoEm"), just, nulo(d.txt("concluidoPor")), conc,
			nulo(d.txt("recorrenteNome")), nulo(d.txt("ocorrencia")), chaveRecorrente(d.txt("_id")), criado, d.dataOu("atualizadoEm", criado)).Scan(&id)
		if err != nil {
			return fmt.Errorf("OS %s: %w", d.txt("codigo"), err)
		}
		var hist []map[string]any
		_ = json.Unmarshal([]byte(d.txt("historico")), &hist)
		for _, h := range hist {
			ts, _ := time.Parse(time.RFC3339Nano, comum.Texto(h["ts"]))
			if ts.IsZero() {
				ts = criado
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO os_eventos (os_id, acao, status_de, status_para, usuario, observacao, criado_em) VALUES ($1,$2,$3,$4,$5,$6,$7)`,
				id, nvl(comum.Texto(h["acao"]), "—"), comum.Texto(h["de"]), comum.Texto(h["para"]), nvl(comum.Texto(h["usuario"]), "Sistema"), comum.Texto(h["obs"]), ts); err != nil {
				return err
			}
		}
	}
	_, err := tx.ExecContext(ctx, `UPDATE os_sequencias SET ultimo = GREATEST(ultimo, $1) WHERE chave = 0`, maxSeq)
	return err
}

// chaveRecorrente preserva a idempotência das OS recorrentes já abertas no GAS (id "OSR_<modelo>_<dia>_<hora>").
func chaveRecorrente(id string) any {
	if strings.HasPrefix(id, "OSR_") {
		return "GAS_" + id
	}
	return nil
}
