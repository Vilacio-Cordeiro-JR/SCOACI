package espelho

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"scoaci/internal/platform/database"
)

// TamanhoLote: itens da fila por requisição ao Apps Script (limite de tempo de 6 min por execução lá).
const TamanhoLote = 800

// TempoMinimoLote: tempo que um lote leva, no pior caso, para ir e voltar do Apps Script.
var TempoMinimoLote = 20 * time.Second

// Cliente envia lotes para o Web App do Apps Script.
type Cliente struct {
	URL     string
	Segredo string
	HTTP    *http.Client
}

// Ativo indica se o espelho está configurado.
func (c *Cliente) Ativo() bool { return c != nil && c.URL != "" && c.Segredo != "" }

// Enviar faz o POST do lote. O Web App responde {"ok":true} (o redirecionamento 302 do Google é seguido).
func (c *Cliente) Enviar(ctx context.Context, l Lote) error {
	l.Segredo = c.Segredo
	corpo, err := json.Marshal(l)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.URL, bytes.NewReader(corpo))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	h := c.HTTP
	if h == nil {
		h = &http.Client{Timeout: 90 * time.Second}
	}
	resp, err := h.Do(req)
	if err != nil {
		return fmt.Errorf("espelho: %w", err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	var r struct {
		OK   bool   `json:"ok"`
		Erro string `json:"erro"`
	}
	if resp.StatusCode != http.StatusOK || json.Unmarshal(b, &r) != nil || !r.OK {
		msg := r.Erro
		if msg == "" {
			msg = strings.TrimSpace(string(b))
			if len(msg) > 300 {
				msg = msg[:300]
			}
		}
		return fmt.Errorf("espelho: HTTP %d: %s", resp.StatusCode, msg)
	}
	return nil
}

// Ativar liga/desliga a gravação da fila pelos gatilhos (desligado = nada se acumula).
func Ativar(ctx context.Context, ex database.Executor, ativo bool) error {
	_, err := ex.ExecContext(ctx, `UPDATE espelho_config SET ativo = $1 WHERE ativo IS DISTINCT FROM $1`, ativo)
	return err
}

// Pendentes conta os itens na fila.
func Pendentes(ctx context.Context, ex database.Executor) (int, error) {
	var n int
	err := ex.QueryRowContext(ctx, `SELECT count(*) FROM espelho_fila`).Scan(&n)
	return n, err
}

// Despachar envia a fila em lotes até esvaziá-la ou até o prazo do contexto. Só um despachante por vez
// (trava consultiva): chamadas simultâneas, de outras instâncias inclusive, retornam sem fazer nada.
// Se o envio falhar, os itens continuam na fila para a próxima tentativa.
func Despachar(ctx context.Context, db *sql.DB, c *Cliente) (enviados int, err error) {
	if !c.Ativo() {
		return 0, nil
	}
	for ctx.Err() == nil {
		// Não começa um lote sem tempo para terminá-lo: quem chamou (planilha, cron) tem prazo próprio,
		// e o que sobrar continua na fila para a próxima chamada.
		if prazo, ok := ctx.Deadline(); ok && time.Until(prazo) < TempoMinimoLote {
			return enviados, nil
		}
		n, err := despacharLote(ctx, db, c)
		enviados += n
		if err != nil && ctx.Err() != nil {
			return enviados, nil // prazo estourado no meio do envio: o lote volta para a fila
		}
		if err != nil || n == 0 {
			return enviados, err
		}
	}
	return enviados, nil
}

var errOcupado = errors.New("ocupado")

func despacharLote(ctx context.Context, db *sql.DB, c *Cliente) (int, error) {
	n := 0
	err := database.Transacao(ctx, db, func(tx *sql.Tx) error {
		n = 0
		var livre bool
		if err := tx.QueryRowContext(ctx, `SELECT pg_try_advisory_xact_lock(hashtext('scoaci.espelho'))`).Scan(&livre); err != nil {
			return err
		}
		if !livre {
			return errOcupado
		}
		linhas, err := tx.QueryContext(ctx, `SELECT id, tabela, pk, op, coalesce(dados::text, '') FROM espelho_fila ORDER BY id LIMIT $1`, TamanhoLote)
		if err != nil {
			return err
		}
		var regs []registroFila
		var ids []int64
		for linhas.Next() {
			var r registroFila
			var dados string
			if err := linhas.Scan(&r.ID, &r.Tabela, &r.PK, &r.Op, &dados); err != nil {
				linhas.Close()
				return err
			}
			r.Dados = []byte(dados)
			regs = append(regs, r)
			ids = append(ids, r.ID)
		}
		linhas.Close()
		if err := linhas.Err(); err != nil {
			return err
		}
		if len(regs) == 0 {
			return nil
		}
		lote, err := montarLote(regs)
		if err != nil {
			return err
		}
		if len(lote.Itens) > 0 {
			if err := c.Enviar(ctx, lote); err != nil {
				return err
			}
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM espelho_fila WHERE id = ANY($1::bigint[])`, idsPG(ids)); err != nil {
			return err
		}
		n = len(regs)
		return nil
	})
	if errors.Is(err, errOcupado) {
		return 0, nil
	}
	return n, err
}

func idsPG(ids []int64) string {
	var b strings.Builder
	b.WriteByte('{')
	for i, id := range ids {
		if i > 0 {
			b.WriteByte(',')
		}
		fmt.Fprint(&b, id)
	}
	b.WriteByte('}')
	return b.String()
}

// Ressincronizar coloca na fila a cópia completa de todas as abas (cada uma é esvaziada e reescrita).
// Usado na primeira ativação e pelo menu "Ressincronizar tudo" da planilha.
func Ressincronizar(ctx context.Context, db *sql.DB) error {
	return database.Transacao(ctx, db, func(tx *sql.Tx) error {
		if err := Ativar(ctx, tx, true); err != nil {
			return err
		}
		// O que já estava na fila fica obsoleto: a cópia completa substitui tudo.
		if _, err := tx.ExecContext(ctx, `DELETE FROM espelho_fila`); err != nil {
			return err
		}
		for _, tb := range Tabelas {
			if _, err := tx.ExecContext(ctx, `INSERT INTO espelho_fila (tabela, op) VALUES ($1, 'T')`, tb.Nome); err != nil {
				return err
			}
			omitir := ""
			if len(tb.Omitir) > 0 {
				omitir = " - '{" + strings.Join(tb.Omitir, ",") + "}'::text[]"
			}
			q := fmt.Sprintf(`INSERT INTO espelho_fila (tabela, pk, op, dados)
				SELECT %s, %s, 'I', to_jsonb(x)%s FROM %s x ORDER BY %s`,
				"'"+tb.Nome+"'", tb.expressaoPK("x"), omitir, tb.Nome, strings.Join(prefixar("x.", tb.PK), ", "))
			if _, err := tx.ExecContext(ctx, q); err != nil {
				return fmt.Errorf("ressincronizar %s: %w", tb.Nome, err)
			}
		}
		return nil
	})
}

func prefixar(p string, l []string) []string {
	out := make([]string, len(l))
	for i, s := range l {
		out[i] = p + s
	}
	return out
}
