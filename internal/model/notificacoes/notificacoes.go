// Package notificacoes é o Model do sino do site e dos avisos fora do site (ntfy e WhatsApp) — Notificacoes.js do GAS.
// Os textos enviados para fora NUNCA incluem números de processo nem a descrição das OS (LGPD).
package notificacoes

import (
	"bytes"
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"log/slog"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"scoaci/internal/model/acesso"
	"scoaci/internal/model/erros"
	"scoaci/internal/platform/database"
)

const (
	RetencaoDias = 14
	MaxPendentes = 50
	limiteBusca  = 80
)

type Evento struct {
	Tipo       string
	Titulo     string
	Corpo      string
	Autor      string
	Destinos   []string // cargos; vazio = todos
	Prioridade int      // 1-5 (ntfy)
	Tags       []string
}

type Notificacao struct {
	ID       int64
	Tipo     string
	Titulo   string
	Corpo    string
	Autor    string
	Destinos []string
	CriadoEm time.Time
}

// Enviador entrega avisos fora do site (implementações: ntfy, WhatsApp/Evolution). Falhas não interrompem nada.
type Enviador interface {
	Canal() string
	Enviar(ctx context.Context, destinos []string, e Evento) int
}

// Servico grava eventos e dispara os canais externos.
type Servico struct {
	DB         *sql.DB
	Enviadores []Enviador
	WebPush    *WebPush // avisos no aparelho (nil = desligado)
}

func arrayPG(l []string) string {
	q := make([]string, len(l))
	for i, s := range l {
		q[i] = `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s) + `"`
	}
	return "{" + strings.Join(q, ",") + "}"
}

func corta(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		return string(r[:n])
	}
	return s
}

// Notificar registra o evento e avisa os canais. NUNCA devolve erro (aviso não pode derrubar a operação principal).
func (s *Servico) Notificar(ctx context.Context, e Evento) {
	if s == nil || s.DB == nil {
		return
	}
	if _, err := s.DB.ExecContext(ctx, `INSERT INTO notificacoes (tipo, titulo, corpo, autor, destinos) VALUES ($1,$2,$3,$4,$5::text[])`,
		e.Tipo, corta(e.Titulo, 120), corta(e.Corpo, 300), e.Autor, arrayPG(e.Destinos)); err != nil {
		slog.WarnContext(ctx, "notificação não gravada", "erro", err.Error())
		return
	}
	// Canais externos EM PARALELO e com prazo único (auditoria N1): antes eram em sequência (ntfy até 8 s,
	// WhatsApp até 10 s, Web Push até 8 s), e um provedor lento deixava a ação do usuário lenta. O aviso no
	// sino já está gravado; o que não sair dentro do prazo é perdido só naquele canal.
	ctxCanais, cancel := context.WithTimeout(ctx, PrazoCanais)
	defer cancel()
	var wg sync.WaitGroup
	for _, env := range s.Enviadores {
		wg.Add(1)
		go func(env Enviador) {
			defer wg.Done()
			destinos, err := s.destinatarios(ctxCanais, env.Canal(), e)
			if err != nil || len(destinos) == 0 {
				return
			}
			env.Enviar(ctxCanais, destinos, e)
		}(env)
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		s.enviarWebPush(ctxCanais, e, 0)
	}()
	wg.Wait()
}

// PrazoCanais é o tempo máximo que uma ação do usuário espera pelos avisos externos.
var PrazoCanais = 5 * time.Second

// destinatarios: usuários com o canal ativo que enxergariam o evento (exceto o autor).
func (s *Servico) destinatarios(ctx context.Context, canal string, e Evento) ([]string, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT p.destino, u.nome::text, c.nome::text, c.administrativo FROM usuario_push p
		JOIN usuarios u ON u.id = p.usuario_id JOIN cargos c ON c.id = u.cargo_id WHERE p.canal = $1 AND p.ativo AND u.ativo`, canal)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var dest, nome, cargo string
		var admin bool
		if err := rows.Scan(&dest, &nome, &cargo, &admin); err != nil {
			return nil, err
		}
		if Visivel(e.Autor, e.Destinos, &acesso.Sessao{Nome: nome, Cargo: cargo, Admin: admin}) {
			out = append(out, dest)
		}
	}
	return out, rows.Err()
}

// Visivel: quem fez a ação não é avisado; destinos vazios = todos. Destino "@Nome" é aviso pessoal
// (só aquela pessoa); os demais destinos são cargos, e ADM vê todos os avisos de cargo.
func Visivel(autor string, destinos []string, s *acesso.Sessao) bool {
	if autor != "" && autor == s.Nome {
		return false
	}
	if len(destinos) == 0 {
		return true
	}
	porCargo := false
	for _, d := range destinos {
		if nome, pessoal := strings.CutPrefix(d, "@"); pessoal {
			if nome == s.Nome {
				return true
			}
			continue
		}
		porCargo = true
		if d == s.Cargo {
			return true
		}
	}
	return porCargo && s.Admin
}

func Pendentes(ctx context.Context, ex database.Executor, s *acesso.Sessao) ([]Notificacao, error) {
	rows, err := ex.QueryContext(ctx, `SELECT n.id, n.tipo, n.titulo, n.corpo, n.autor, array_to_json(n.destinos)::text, n.criado_em
		FROM notificacoes n, usuarios u
		WHERE u.id = $1 AND n.criado_em > u.notif_lido_ate
		  AND NOT EXISTS (SELECT 1 FROM notificacao_leituras l WHERE l.usuario_id = u.id AND l.notificacao_id = n.id)
		ORDER BY n.criado_em DESC LIMIT $2`, s.UsuarioID, limiteBusca)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Notificacao
	for rows.Next() {
		var n Notificacao
		var dest string
		if err := rows.Scan(&n.ID, &n.Tipo, &n.Titulo, &n.Corpo, &n.Autor, &dest, &n.CriadoEm); err != nil {
			return nil, err
		}
		n.Destinos = jsonLista(dest)
		if Visivel(n.Autor, n.Destinos, s) && len(out) < MaxPendentes {
			out = append(out, n)
		}
	}
	return out, rows.Err()
}

var reItem = regexp.MustCompile(`"((?:[^"\\]|\\.)*)"`)

func jsonLista(s string) []string {
	out := []string{}
	for _, m := range reItem.FindAllStringSubmatch(s, -1) {
		if v, err := strconv.Unquote(`"` + m[1] + `"`); err == nil {
			out = append(out, v)
		}
	}
	return out
}

var reID = regexp.MustCompile(`^NT_(\d+)$`)

// MarcarLidas: todas = avança a marca "lido até"; senão marca os ids "NT_<n>" informados.
func MarcarLidas(ctx context.Context, ex database.Executor, usuarioID int64, todas bool, ids []string) error {
	if todas {
		_, err := ex.ExecContext(ctx, `UPDATE usuarios SET notif_lido_ate = now() WHERE id = $1`, usuarioID)
		if err == nil {
			_, err = ex.ExecContext(ctx, `DELETE FROM notificacao_leituras WHERE usuario_id = $1`, usuarioID)
		}
		return err
	}
	for _, id := range ids {
		m := reID.FindStringSubmatch(id)
		if m == nil {
			continue
		}
		if _, err := ex.ExecContext(ctx, `INSERT INTO notificacao_leituras (notificacao_id, usuario_id) SELECT id, $2 FROM notificacoes WHERE id = $1
			ON CONFLICT DO NOTHING`, m[1], usuarioID); err != nil {
			return err
		}
	}
	return nil
}

func LimparAntigas(ctx context.Context, ex database.Executor) (int64, error) {
	r, err := ex.ExecContext(ctx, `DELETE FROM notificacoes WHERE criado_em < now() - make_interval(days => $1)`, RetencaoDias)
	if err != nil {
		return 0, err
	}
	return r.RowsAffected()
}

// ----------------------------------------------------------------- Push (ntfy)

type InfoPush struct {
	Ativo    bool
	Topico   string
	Servidor string
}

func LerPush(ctx context.Context, ex database.Executor, usuarioID int64, servidor string) (InfoPush, error) {
	i := InfoPush{Servidor: servidor}
	err := ex.QueryRowContext(ctx, `SELECT ativo, destino FROM usuario_push WHERE usuario_id = $1 AND canal = 'ntfy'`, usuarioID).Scan(&i.Ativo, &i.Topico)
	if err == sql.ErrNoRows {
		return i, nil
	}
	if !i.Ativo {
		i.Topico = ""
	}
	return i, err
}

// ConfigurarPush: ativar gera (ou mantém) um tópico secreto; desativar o descarta.
func ConfigurarPush(ctx context.Context, ex database.Executor, usuarioID int64, ativar bool, servidor string) (InfoPush, error) {
	if !ativar {
		_, err := ex.ExecContext(ctx, `DELETE FROM usuario_push WHERE usuario_id = $1 AND canal = 'ntfy'`, usuarioID)
		return InfoPush{Servidor: servidor}, err
	}
	atual, err := LerPush(ctx, ex, usuarioID, servidor)
	if err != nil {
		return atual, err
	}
	topico := atual.Topico
	if topico == "" {
		b := make([]byte, 16)
		_, _ = rand.Read(b)
		topico = "scoaci-" + hex.EncodeToString(b)
	}
	_, err = ex.ExecContext(ctx, `INSERT INTO usuario_push (usuario_id, canal, destino, ativo) VALUES ($1, 'ntfy', $2, true)
		ON CONFLICT (usuario_id, canal) DO UPDATE SET destino = EXCLUDED.destino, ativo = true, atualizado_em = now()`, usuarioID, topico)
	return InfoPush{Ativo: true, Topico: topico, Servidor: servidor}, err
}

// Ntfy publica no ntfy.sh (ou servidor próprio).
type Ntfy struct {
	Servidor string
	Cliente  *http.Client
	LinkSite string
}

func (n *Ntfy) Canal() string { return "ntfy" }

func (n *Ntfy) Enviar(ctx context.Context, topicos []string, e Evento) int {
	cli := n.Cliente
	if cli == nil {
		cli = &http.Client{Timeout: 8 * time.Second}
	}
	ok := 0
	for _, t := range topicos {
		corpo := e.Corpo
		if corpo == "" {
			corpo = " "
		}
		tags := e.Tags
		if len(tags) == 0 {
			tags = []string{"bell"}
		}
		p := map[string]any{"topic": t, "title": e.Titulo, "message": corpo, "priority": max(1, min(5, e.Prioridade)), "tags": tags}
		if n.LinkSite != "" {
			p["click"] = n.LinkSite
		}
		b, _ := json.Marshal(p)
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(n.Servidor, "/"), bytes.NewReader(b))
		if err != nil {
			continue
		}
		req.Header.Set("Content-Type", "application/json; charset=utf-8")
		resp, err := cli.Do(req)
		if err != nil {
			continue
		}
		resp.Body.Close()
		if resp.StatusCode == http.StatusOK {
			ok++
		}
	}
	return ok
}

// TestarPush envia uma mensagem de teste ao próprio usuário.
func TestarPush(ctx context.Context, ex database.Executor, n *Ntfy, usuarioID int64) error {
	i, err := LerPush(ctx, ex, usuarioID, n.Servidor)
	if err != nil {
		return err
	}
	if !i.Ativo || i.Topico == "" {
		return erros.Novo(erros.RegraNegocio, "Ative os avisos no celular primeiro.")
	}
	if n.Enviar(ctx, []string{i.Topico}, Evento{Titulo: "SCOACI — teste", Corpo: "Se você está vendo isto, os avisos no celular estão funcionando.", Prioridade: 3, Tags: []string{"white_check_mark"}}) == 0 {
		return erros.Novo(erros.ErroDB, "O servidor de notificações não aceitou o envio. Tente novamente em instantes.")
	}
	return nil
}

// PrioridadePush: OS 1-5 -> ntfy 2-5.
func PrioridadePush(p int) int { return max(2, min(5, p)) }
