// Package whatsapp é o Model da integração com a Evolution API (bot de WhatsApp).
//
// Entrada (webhook): eventos guardados de forma idempotente; comandos de CONSULTA respondidos só para números
// cadastrados por um usuário do sistema (LGPD: estranhos não recebem dados).
// Saída: avisos do sino enviados como mensagem (canal "whatsapp" do usuario_push).
package whatsapp

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"time"

	"scoaci/internal/model/notificacoes"
	"scoaci/internal/platform/database"
)

// Cliente fala com a Evolution API (container na Oracle Cloud).
type Cliente struct {
	URL       string // ex.: https://evolution.exemplo.gov.br
	APIKey    string
	Instancia string
	HTTP      *http.Client
}

func (c *Cliente) configurado() bool {
	return c != nil && c.URL != "" && c.APIKey != "" && c.Instancia != ""
}

// EnviarTexto: POST /message/sendText/{instancia}.
func (c *Cliente) EnviarTexto(ctx context.Context, numero, texto string) error {
	if !c.configurado() {
		return fmt.Errorf("evolution não configurada")
	}
	b, _ := json.Marshal(map[string]any{"number": numero, "text": texto})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(c.URL, "/")+"/message/sendText/"+c.Instancia, bytes.NewReader(b))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("apikey", c.APIKey)
	cli := c.HTTP
	if cli == nil {
		cli = &http.Client{Timeout: 10 * time.Second}
	}
	resp, err := cli.Do(req)
	if err != nil {
		return err
	}
	resp.Body.Close()
	if resp.StatusCode >= 300 {
		return fmt.Errorf("evolution respondeu %d", resp.StatusCode)
	}
	return nil
}

// Enviador implementa notificacoes.Enviador (avisos do sino pelo WhatsApp).
type Enviador struct{ C *Cliente }

func (e *Enviador) Canal() string { return "whatsapp" }
func (e *Enviador) Enviar(ctx context.Context, numeros []string, ev notificacoes.Evento) int {
	ok := 0
	for _, n := range numeros {
		if e.C.EnviarTexto(ctx, n, "*"+ev.Titulo+"*\n"+ev.Corpo) == nil {
			ok++
		}
	}
	return ok
}

// Mensagem recebida (subconjunto do payload "messages.upsert" da Evolution).
type Mensagem struct {
	EventoID  string
	Remetente string // só dígitos
	Texto     string
	DeMim     bool
}

var reDigitos = regexp.MustCompile(`\D`)

// LerPayload extrai a mensagem do webhook. Payloads de outros tipos devolvem ok=false.
func LerPayload(raw []byte) (tipo, instancia string, m Mensagem, ok bool) {
	var p struct {
		Event    string `json:"event"`
		Instance string `json:"instance"`
		Data     struct {
			Key struct {
				ID        string `json:"id"`
				RemoteJid string `json:"remoteJid"`
				FromMe    bool   `json:"fromMe"`
			} `json:"key"`
			Message struct {
				Conversation string `json:"conversation"`
				Extended     struct {
					Text string `json:"text"`
				} `json:"extendedTextMessage"`
			} `json:"message"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		return "", "", m, false
	}
	m.EventoID = p.Data.Key.ID
	jid, _, _ := strings.Cut(p.Data.Key.RemoteJid, "@")
	m.Remetente = reDigitos.ReplaceAllString(jid, "")
	m.Texto = strings.TrimSpace(p.Data.Message.Conversation)
	if m.Texto == "" {
		m.Texto = strings.TrimSpace(p.Data.Message.Extended.Text)
	}
	m.DeMim = p.Data.Key.FromMe
	return strings.ToLower(strings.ReplaceAll(p.Event, "_", ".")), p.Instance, m, m.EventoID != ""
}

// Guardar grava o evento; false = já recebido (reenvio da Evolution).
func Guardar(ctx context.Context, ex database.Executor, tipo, instancia string, m Mensagem, raw []byte) (bool, error) {
	r, err := ex.ExecContext(ctx, `INSERT INTO whatsapp_eventos (instancia, evento_id, tipo, remetente, payload) VALUES ($1,$2,$3,$4,$5::jsonb)
		ON CONFLICT (instancia, evento_id) DO NOTHING`, instancia, m.EventoID, tipo, m.Remetente, string(raw))
	if err != nil {
		return false, err
	}
	n, _ := r.RowsAffected()
	return n > 0, nil
}

var reConsulta = regexp.MustCompile(`(?i)^(status|processo|consulta)\s+0*(\d+)\s*/\s*(\d{4})$`)

// Responder interpreta o comando e devolve o texto da resposta ("" = não responder).
func Responder(ctx context.Context, ex database.Executor, m Mensagem) (string, error) {
	if m.DeMim || m.Texto == "" {
		return "", nil
	}
	var usuario string
	err := ex.QueryRowContext(ctx, `SELECT u.nome::text FROM usuario_push p JOIN usuarios u ON u.id = p.usuario_id
		WHERE p.canal = 'whatsapp' AND p.ativo AND u.ativo AND p.destino = $1`, m.Remetente).Scan(&usuario)
	if err == sql.ErrNoRows {
		return "", nil // número desconhecido: silêncio (não confirma que o sistema existe)
	}
	if err != nil {
		return "", err
	}
	mm := reConsulta.FindStringSubmatch(m.Texto)
	if mm == nil {
		return "Olá, " + usuario + "! Comandos disponíveis:\n• *status NUMERO/ANO* — situação de um processo no arquivo.", nil
	}
	return Situacao(ctx, ex, mm[2], mm[3])
}

// Situacao resume pendências e buscas de um processo.
func Situacao(ctx context.Context, ex database.Executor, numero, ano string) (string, error) {
	var linhas []string
	rows, err := ex.QueryContext(ctx, `SELECT p.tipo, p.status, p.pedido_vezes, p.caixa FROM pendencias p JOIN processos pr ON pr.id = p.processo_id
		WHERE pr.numero = $1 AND pr.ano = $2 AND p.status = 'pendente'`, numero, ano)
	if err != nil {
		return "", err
	}
	for rows.Next() {
		var tipo, st string
		var vezes int
		var cx sql.NullInt64
		if err := rows.Scan(&tipo, &st, &vezes, &cx); err != nil {
			rows.Close()
			return "", err
		}
		l := fmt.Sprintf("• Na fila de %s (pedido %dx)", tipo, vezes)
		if cx.Valid {
			l += fmt.Sprintf(", caixa %d", cx.Int64)
		}
		linhas = append(linhas, l)
	}
	rows.Close()
	var st string
	var cxEnc sql.NullInt64
	err = ex.QueryRowContext(ctx, `SELECT b.status, b.caixa_encontrada FROM perdido_buscas b JOIN processos pr ON pr.id = b.processo_id
		WHERE pr.numero = $1 AND pr.ano = $2 ORDER BY b.criado_em DESC LIMIT 1`, numero, ano).Scan(&st, &cxEnc)
	if err == nil {
		switch st {
		case "em_pesquisa":
			linhas = append(linhas, "• Em busca (processo perdido)")
		case "encontrado":
			linhas = append(linhas, fmt.Sprintf("• Encontrado na caixa %d", cxEnc.Int64))
		case "esgotado":
			linhas = append(linhas, "• Extraviado (todas as caixas verificadas)")
		}
	}
	if len(linhas) == 0 {
		return fmt.Sprintf("Processo %s/%s: nenhum pedido em aberto.", numero, ano), nil
	}
	return fmt.Sprintf("Processo %s/%s:\n%s", numero, ano, strings.Join(linhas, "\n")), nil
}

func MarcarProcessado(ctx context.Context, ex database.Executor, instancia, eventoID, erro string) {
	var e any
	if erro != "" {
		e = erro
	}
	_, _ = ex.ExecContext(ctx, `UPDATE whatsapp_eventos SET processado_em = now(), erro = $3 WHERE instancia = $1 AND evento_id = $2`, instancia, eventoID, e)
}

// CadastrarNumero liga um número de WhatsApp ao usuário (canal de avisos e consultas).
func CadastrarNumero(ctx context.Context, ex database.Executor, usuarioID int64, numero string) error {
	n := reDigitos.ReplaceAllString(numero, "")
	if n == "" {
		_, err := ex.ExecContext(ctx, `DELETE FROM usuario_push WHERE usuario_id = $1 AND canal = 'whatsapp'`, usuarioID)
		return err
	}
	_, err := ex.ExecContext(ctx, `INSERT INTO usuario_push (usuario_id, canal, destino) VALUES ($1, 'whatsapp', $2)
		ON CONFLICT (usuario_id, canal) DO UPDATE SET destino = EXCLUDED.destino, ativo = true, atualizado_em = now()`, usuarioID, n)
	return err
}
