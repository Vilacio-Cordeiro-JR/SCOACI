// Package controller é a camada Controller (MVC): recebe as chamadas (RPC de compatibilidade e HTTP),
// valida entrada e permissão, aciona os Models e entrega o resultado formatado pelas Views.
// Nenhuma regra de negócio mora aqui; nenhum SQL mora aqui.
package controller

import (
	"context"
	"crypto/subtle"
	"database/sql"
	"net/http"
	"sync"
	"time"

	"scoaci/internal/model/acesso"
	"scoaci/internal/model/auditoria"
	"scoaci/internal/model/dashboard"
	"scoaci/internal/model/espelho"
	"scoaci/internal/model/notificacoes"
	"scoaci/internal/model/ordens"
	"scoaci/internal/model/seguranca"
	"scoaci/internal/model/temporalidade"
	"scoaci/internal/model/whatsapp"
	"scoaci/internal/platform/llm"
	"scoaci/internal/rpc"
	"scoaci/internal/view"
)

const NomeCookie = "__session" // único cookie que o Firebase Hosting repassa ao Cloud Run

type App struct {
	DB             *sql.DB
	Assinador      *seguranca.Assinador
	Captcha        seguranca.Verificador
	Local          *seguranca.Local // preenchido quando o provedor é "local"
	RecaptchaSite  string
	CookieSeguro   bool
	Notif          *notificacoes.Servico
	Ntfy           *notificacoes.Ntfy
	WhatsApp       *whatsapp.Cliente
	WebhookSegredo string
	CronSegredo    string
	PaginaApp      func() ([]byte, error) // HTML das telas internas (só com sessão)
	Espelho        *espelho.Cliente       // espelho no Google Sheets (nil/vazio = desligado)
	Agora          func() time.Time
	LLM            llm.Assistente // assistente da Tabela de Temporalidade: Gemini → Groq (sem chave = desligado)

	tt       moduloTT
	ttLimite temporalidade.Limite

	muRec     sync.Mutex
	ultimaRec time.Time
	desp      despachante
}

// Registrar liga todos os controllers. Único ponto de entrada (main.go chama só isto).
func (a *App) Registrar(api *rpc.Servidor, mux *http.ServeMux) {
	if a.Agora == nil {
		a.Agora = time.Now
	}
	api.DefinirValidador(a.validarSessao)
	api.NomeCookie = NomeCookie
	a.registrarAcesso(api)
	a.registrarPendencias(api)
	a.registrarPerdidos(api)
	a.registrarOS(api)
	a.registrarCaixas(api)
	a.registrarMapa(api)
	a.registrarTTCasos(api)
	a.registrarNotificacoes(api)
	a.registrarPortao(mux)
	a.registrarEspelho(mux)
	a.registrarPaginas(mux)
	a.registrarTemporalidade(mux)
	a.registrarWebhooks(mux)
	a.registrarCron(mux)
}

func (a *App) validarSessao(ctx context.Context, token string) (*rpc.Sessao, error) {
	s, err := acesso.ValidarSessao(ctx, a.DB, token)
	if err != nil || s == nil {
		return nil, err
	}
	return &rpc.Sessao{UsuarioID: s.UsuarioID, Nome: s.Nome, Cargo: s.Cargo, Admin: s.Admin, Peso: s.Peso, TrocaSenha: s.TrocaSenha}, nil
}

func modelSessao(s *rpc.Sessao) *acesso.Sessao {
	return &acesso.Sessao{UsuarioID: s.UsuarioID, Nome: s.Nome, Cargo: s.Cargo, Admin: s.Admin, Peso: s.Peso}
}

func (a *App) auditar(ctx context.Context, usuario, acao, detalhes string) {
	auditoria.Registrar(ctx, a.DB, usuario, acao, detalhes)
}

// auditarProcessos: igual a auditar, com a lista dos processos envolvidos (coluna "Processos" da AUDIT).
func (a *App) auditarProcessos(ctx context.Context, usuario, acao, detalhes string, processos ...string) {
	auditoria.RegistrarProcessos(ctx, a.DB, usuario, acao, detalhes, processos)
}

// mudou invalida os agregados após uma escrita.
func (a *App) mudou() { dashboard.Global.Invalidar() }

func (a *App) dashboardPara(ctx context.Context, s *rpc.Sessao) (view.M, error) {
	a.garantirRecorrentes(ctx)
	d, err := dashboard.Global.Obter(ctx, a.DB)
	if err != nil {
		return nil, err
	}
	return view.Dashboard(d, modelSessao(s)), nil
}

// garantirRecorrentes: rede de segurança se o Cloud Scheduler falhar (no máximo 1x/min, como no GAS).
func (a *App) garantirRecorrentes(ctx context.Context) {
	a.muRec.Lock()
	if a.Agora().Sub(a.ultimaRec) < time.Minute {
		a.muRec.Unlock()
		return
	}
	a.ultimaRec = a.Agora()
	a.muRec.Unlock()
	if criadas, err := ordens.GerarDevidas(ctx, a.DB); err == nil && len(criadas) > 0 {
		a.avisarRecorrentes(ctx, criadas)
		a.mudou()
	}
}

func iguais(a, b string) bool {
	return a != "" && subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}
