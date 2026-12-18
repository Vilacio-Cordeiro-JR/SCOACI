// Package aplicacao é a raiz de composição: liga configuração, banco, Models, Controllers e middlewares.
// Usado pelo cmd/server e pelos testes ponta a ponta (mesma montagem que vai para produção).
package aplicacao

import (
	"database/sql"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"time"

	"scoaci/internal/config"
	"scoaci/internal/controller"
	"scoaci/internal/health"
	"scoaci/internal/model/espelho"
	"scoaci/internal/model/notificacoes"
	"scoaci/internal/model/seguranca"
	"scoaci/internal/model/whatsapp"
	"scoaci/internal/platform/httpx"
	"scoaci/internal/platform/llm"
	"scoaci/internal/rpc"
	"scoaci/internal/view/paginas"
	"scoaci/internal/webapp"
	"scoaci/web"
)

// Construir cria o App (controllers) com todas as dependências.
func Construir(cfg config.Config, db *sql.DB) (*controller.App, error) {
	assinador, err := seguranca.NovoAssinador(cfg.SegredoApp)
	if err != nil {
		return nil, err
	}
	app := &controller.App{
		DB: db, Assinador: assinador, CookieSeguro: cfg.CookieSeguro, CronSegredo: cfg.CronSegredo, WebhookSegredo: cfg.WebhookSegredo,
		PaginaApp: paginas.App, RecaptchaSite: cfg.RecaptchaSite,
		Ntfy:    &notificacoes.Ntfy{Servidor: cfg.NtfyURL, LinkSite: cfg.LinkSite},
		Espelho: &espelho.Cliente{URL: cfg.EspelhoURL, Segredo: cfg.EspelhoSegredo},
	}
	if cfg.CaptchaProvedor == "recaptcha" {
		app.Captcha = &seguranca.ReCaptcha{SiteKey: cfg.RecaptchaSite, Segredo: cfg.RecaptchaSegredo}
	} else {
		app.Local = seguranca.NovoLocal(assinador, time.Now)
		if db != nil {
			app.Local.Banco = db // anti-replay compartilhado entre instâncias (auditoria S5)
		}
		if cfg.CaptchaRespostaTeste != "" {
			app.Local.FixarResposta(cfg.CaptchaRespostaTeste)
			slog.Warn("captcha com resposta fixa (modo de teste) — nunca usar em produção")
		}
		app.Captcha = app.Local
	}
	// Assistente: Gemini primeiro (flash, depois flash-lite), Groq como reserva. Nenhum espera por cota.
	app.LLM = &llm.Cadeia{Provedores: []*llm.Cliente{
		{Nome: "gemini", URL: cfg.GeminiURL, Chave: cfg.GeminiChave, Modelo: cfg.GeminiModelo, Reserva: cfg.GeminiReserva,
			Raciocinio: cfg.GeminiRaciocinio, RaciocinioMinimo: "low", MaxTokens: 4096, MaxTokensJSON: 2048,
			Tempo: 20 * time.Second, Cota: llm.NovaCota(llm.LimitesGemini)},
		{Nome: "groq", URL: cfg.LLMURL, Chave: cfg.LLMChave, Modelo: cfg.LLMModelo, Reserva: cfg.LLMReserva, Raciocinio: cfg.LLMRaciocinio},
	}}
	app.ConfigurarTemporalidade(cfg.LLMLimiteHora)
	enviadores := []notificacoes.Enviador{app.Ntfy}
	if cfg.EvolutionURL != "" {
		app.WhatsApp = &whatsapp.Cliente{URL: cfg.EvolutionURL, APIKey: cfg.EvolutionAPIKey, Instancia: cfg.EvolutionInstancia}
		enviadores = append(enviadores, &whatsapp.Enviador{C: app.WhatsApp})
	}
	app.Notif = &notificacoes.Servico{DB: db, Enviadores: enviadores, WebPush: &notificacoes.WebPush{Assunto: cfg.LinkSite}}
	return app, nil
}

// Handler monta rotas + middlewares (ordem importa: o primeiro é o mais externo).
func Handler(cfg config.Config, app *controller.App) http.Handler {
	httpx.SaltosProxy = cfg.ProxiesConfiaveis
	mux := http.NewServeMux()
	health.Handler{Banco: app.DB, Versao: cfg.VersaoBuild}.Registrar(mux)
	api := rpc.NovoServidor()
	app.Registrar(api, mux)
	api.Registrar(mux)
	webapp.Registrar(mux, siteEstatico(cfg.DirWeb))

	geral := httpx.NovoLimitador(600, 120)  // 10 req/s por IP, rajada 120
	sensivel := httpx.NovoLimitador(20, 10) // captcha e login: 20/min por IP
	return httpx.Encadear(mux,
		httpx.ComRequestID,
		httpx.Recuperar,
		httpx.Registrar,
		httpx.CabecalhosSeguranca,
		httpx.Limitar(geral, func(*http.Request) bool { return true }),
		httpx.Limitar(sensivel, func(r *http.Request) bool {
			return strings.HasPrefix(r.URL.Path, "/api/portao/") || r.URL.Path == "/api/rpc/login"
		}),
		httpx.ExigirAJAX,
		httpx.LimitarCorpo(2<<20),
		espelharAposEscrita(app),
	)
}

// Rotas expõe a tabela RPC montada (testes de paridade/segurança).
func Rotas(app *controller.App) *rpc.Servidor {
	api := rpc.NovoServidor()
	app.Registrar(api, http.NewServeMux())
	return api
}

// siteEstatico escolhe a página pública: pasta no disco (WEB_DIR) ou a cópia embutida no binário.
func siteEstatico(dir string) fs.FS {
	if dir != "" {
		return os.DirFS(dir)
	}
	sub, err := fs.Sub(web.Dist, "dist")
	if err != nil {
		return nil
	}
	return sub
}

// espelharAposEscrita: depois de cada escrita (RPC/interno), envia a fila do espelho em segundo plano.
// O banco já está acordado nessa hora; o espelho nunca acorda o Neon por conta própria.
func espelharAposEscrita(app *controller.App) httpx.Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			next.ServeHTTP(w, r)
			if r.Method == http.MethodPost && (strings.HasPrefix(r.URL.Path, "/api/rpc/") || strings.HasPrefix(r.URL.Path, "/interno/")) {
				app.Espelhar()
			}
		})
	}
}
