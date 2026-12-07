package notificacoes

import (
	"context"
	"encoding/json"
	"log/slog"
	"strconv"
	"strings"
	"sync"
	"time"

	"scoaci/internal/model/acesso"
	"scoaci/internal/model/erros"
	"scoaci/internal/model/seguranca"
	"scoaci/internal/platform/database"
	"scoaci/internal/platform/webpush"
)

// ----------------------------------------------------------------- Avisos no aparelho (Web Push)
// Notificação do sistema operacional (celular/computador) mesmo com o site fechado, sem app extra.
// A chave VAPID é gerada uma vez e guardada no banco (segredos_sistema): não precisa de variável de ambiente.

const (
	segredoVAPID   = "vapid_p256"
	ttlPush        = 24 * time.Hour
	paralelismo    = 8
	tempoEnvioPush = 8 * time.Second
)

// MensagemPush é o JSON que o service worker recebe (mesmas regras de LGPD do ntfy: sem processos nem descrições).
type MensagemPush struct {
	Titulo string `json:"titulo"`
	Corpo  string `json:"corpo"`
	Tipo   string `json:"tipo"`
	Tag    string `json:"tag"`
	URL    string `json:"url"`
}

// WebPush entrega os avisos aos aparelhos inscritos.
type WebPush struct {
	Assunto string // mailto: ou URL do site, enviado no VAPID
	Cliente func(*webpush.Remetente)
	mu      sync.Mutex
	rem     *webpush.Remetente
}

// Remetente carrega (ou cria, na 1ª vez) a chave VAPID do banco. Falha não fica em cache: tenta de novo depois.
func (w *WebPush) Remetente(ctx context.Context, ex database.Executor) (*webpush.Remetente, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.rem != nil {
		return w.rem, nil
	}
	sem, err := seguranca.SegredoPersistente(ctx, ex, segredoVAPID)
	if err != nil {
		return nil, err
	}
	r, err := webpush.NovoRemetente(sem[:32], w.Assunto)
	if err != nil {
		return nil, err
	}
	if w.Cliente != nil {
		w.Cliente(r)
	}
	w.rem = r
	return r, nil
}

// Aparelho é uma inscrição gravada.
type Aparelho struct {
	ID        int64
	UsuarioID int64
	Ins       webpush.Inscricao
}

// InscreverAparelho grava (ou transfere para este usuário) a inscrição do navegador.
func InscreverAparelho(ctx context.Context, ex database.Executor, usuarioID int64, ins webpush.Inscricao, aparelho string) error {
	ins.P256dh, ins.Auth = strings.TrimRight(ins.P256dh, "="), strings.TrimRight(ins.Auth, "=")
	if err := webpush.ValidarEndpoint(ins.Endpoint); err != nil {
		return erros.Novo(erros.DadosInvalidos, "Este navegador usa um serviço de avisos não suportado.")
	}
	if err := webpush.ValidarChaves(ins.P256dh, ins.Auth); err != nil {
		return erros.Novo(erros.DadosInvalidos, "Inscrição de avisos inválida. Desative e ative de novo.")
	}
	_, err := ex.ExecContext(ctx, `INSERT INTO usuario_webpush (usuario_id, endpoint, p256dh, auth, aparelho) VALUES ($1,$2,$3,$4,$5)
		ON CONFLICT (endpoint) DO UPDATE SET usuario_id = EXCLUDED.usuario_id, p256dh = EXCLUDED.p256dh, auth = EXCLUDED.auth, aparelho = EXCLUDED.aparelho`,
		usuarioID, ins.Endpoint, ins.P256dh, ins.Auth, corta(aparelho, 120))
	return err
}

// RemoverAparelho apaga a inscrição (só se for deste usuário).
func RemoverAparelho(ctx context.Context, ex database.Executor, usuarioID int64, endpoint string) error {
	_, err := ex.ExecContext(ctx, `DELETE FROM usuario_webpush WHERE usuario_id = $1 AND endpoint = $2`, usuarioID, endpoint)
	return err
}

// QuantosAparelhos: quantos aparelhos do usuário recebem avisos.
func QuantosAparelhos(ctx context.Context, ex database.Executor, usuarioID int64) (int, error) {
	var n int
	err := ex.QueryRowContext(ctx, `SELECT count(*) FROM usuario_webpush WHERE usuario_id = $1`, usuarioID).Scan(&n)
	return n, err
}

func (s *Servico) aparelhosVisiveis(ctx context.Context, e Evento, soUsuario int64) ([]Aparelho, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT w.id, w.usuario_id, w.endpoint, w.p256dh, w.auth, u.nome::text, c.nome::text, c.administrativo
		FROM usuario_webpush w JOIN usuarios u ON u.id = w.usuario_id JOIN cargos c ON c.id = u.cargo_id
		WHERE u.ativo AND ($1 = 0 OR w.usuario_id = $1)`, soUsuario)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Aparelho
	for rows.Next() {
		var a Aparelho
		var nome, cargo string
		var admin bool
		if err := rows.Scan(&a.ID, &a.UsuarioID, &a.Ins.Endpoint, &a.Ins.P256dh, &a.Ins.Auth, &nome, &cargo, &admin); err != nil {
			return nil, err
		}
		if soUsuario != 0 || Visivel(e.Autor, e.Destinos, &acesso.Sessao{Nome: nome, Cargo: cargo, Admin: admin}) {
			out = append(out, a)
		}
	}
	return out, rows.Err()
}

// enviarWebPush: entrega em paralelo; inscrições canceladas pelo navegador são apagadas. Devolve quantos aceitaram.
func (s *Servico) enviarWebPush(ctx context.Context, e Evento, soUsuario int64) int {
	if s.WebPush == nil {
		return 0
	}
	aps, err := s.aparelhosVisiveis(ctx, e, soUsuario)
	if err != nil || len(aps) == 0 {
		return 0
	}
	rem, err := s.WebPush.Remetente(ctx, s.DB)
	if err != nil {
		slog.WarnContext(ctx, "web push: chave VAPID indisponível", "erro", err.Error())
		return 0
	}
	tag := e.Tipo
	if tag == "" {
		tag = "scoaci"
	}
	msg, _ := json.Marshal(MensagemPush{Titulo: corta(e.Titulo, 120), Corpo: corta(e.Corpo, 300), Tipo: e.Tipo, Tag: tag + "-" + time.Now().Format("150405.000"), URL: "/app"})
	urgente := e.Prioridade >= 4
	ctxEnvio, cancel := context.WithTimeout(ctx, tempoEnvioPush)
	defer cancel()

	var (
		wg                sync.WaitGroup
		mu                sync.Mutex
		ok                int
		expiradas, usados []int64
		vagas             = make(chan struct{}, paralelismo)
	)
	for _, a := range aps {
		wg.Add(1)
		vagas <- struct{}{}
		go func(a Aparelho) {
			defer func() { <-vagas; wg.Done() }()
			r := rem.Enviar(ctxEnvio, a.Ins, msg, ttlPush, urgente)
			mu.Lock()
			defer mu.Unlock()
			switch {
			case r.Err == nil:
				ok++
				usados = append(usados, a.ID)
			case r.Expirada:
				expiradas = append(expiradas, a.ID)
			default:
				slog.WarnContext(ctx, "web push: envio falhou", "erro", r.Err.Error())
			}
		}(a)
	}
	wg.Wait()
	if len(expiradas) > 0 {
		_, _ = s.DB.ExecContext(ctx, `DELETE FROM usuario_webpush WHERE id = ANY($1::bigint[])`, arrayIDs(expiradas))
	}
	if len(usados) > 0 {
		_, _ = s.DB.ExecContext(ctx, `UPDATE usuario_webpush SET usado_em = now() WHERE id = ANY($1::bigint[])`, arrayIDs(usados))
	}
	return ok
}

func arrayIDs(ids []int64) string {
	q := make([]string, len(ids))
	for i, id := range ids {
		q[i] = strconv.FormatInt(id, 10)
	}
	return "{" + strings.Join(q, ",") + "}"
}

// TestarAparelhos envia um aviso de teste a todos os aparelhos do usuário.
func (s *Servico) TestarAparelhos(ctx context.Context, usuarioID int64) (int, error) {
	n, err := QuantosAparelhos(ctx, s.DB, usuarioID)
	if err != nil {
		return 0, err
	}
	if n == 0 {
		return 0, erros.Novo(erros.RegraNegocio, "Ative os avisos neste aparelho primeiro.")
	}
	ok := s.enviarWebPush(ctx, Evento{Tipo: "teste", Titulo: "SCOACI — teste", Corpo: "Se você está vendo isto, os avisos neste aparelho estão funcionando.", Prioridade: 3}, usuarioID)
	if ok == 0 {
		return 0, erros.Novo(erros.ErroDB, "O serviço de avisos do navegador não aceitou o envio. Desative e ative de novo neste aparelho.")
	}
	return ok, nil
}
