package controller

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"sync"

	"scoaci/internal/model/acesso"
	"scoaci/internal/model/notificacoes"
	"scoaci/internal/model/ordens"
	"scoaci/internal/model/seguranca"
	"scoaci/internal/model/whatsapp"
	"scoaci/internal/platform/httpx"
	"scoaci/internal/view"
)

// ----------------------------------------------------------------- Portão (captcha)

func (a *App) registrarPortao(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/portao/config", a.portaoConfig)
	mux.HandleFunc("GET /api/portao/desafio", a.portaoDesafio)
	mux.HandleFunc("POST /api/portao/verificar", a.portaoVerificar)
}

func (a *App) portaoConfig(w http.ResponseWriter, r *http.Request) {
	httpx.EscreverJSON(w, http.StatusOK, httpx.Sucesso(view.M{"provedor": a.Captcha.Provedor(), "siteKey": a.RecaptchaSite}, ""))
}

func (a *App) portaoDesafio(w http.ResponseWriter, r *http.Request) {
	if a.Local == nil {
		httpx.EscreverJSON(w, http.StatusOK, httpx.Falha("ROTA_INVALIDA", "Desafio local desativado."))
		return
	}
	id, texto := a.Local.NovoDesafio()
	httpx.EscreverJSON(w, http.StatusOK, httpx.Sucesso(view.M{"id": id, "svg": view.CaptchaSVG(texto)}, ""))
}

func (a *App) portaoVerificar(w http.ResponseWriter, r *http.Request) {
	var d struct {
		ID       string `json:"id"`
		Resposta string `json:"resposta"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 8<<10)).Decode(&d); err != nil {
		httpx.EscreverJSON(w, http.StatusOK, httpx.Falha("DADOS_INVALIDOS", "Requisição malformada."))
		return
	}
	if err := a.Captcha.Verificar(r.Context(), d.ID, d.Resposta, httpx.IPCliente(r)); err != nil {
		httpx.EscreverJSON(w, http.StatusOK, httpx.DeErro(r, err))
		return
	}
	token, exp := a.Assinador.EmitirPortao(a.Agora())
	httpx.EscreverJSON(w, http.StatusOK, httpx.Sucesso(view.M{"portao": token, "expiraEm": exp.UTC().Format("2006-01-02T15:04:05Z")}, "Verificação concluída."))
}

var _ seguranca.Verificador = (*seguranca.Local)(nil)

// ----------------------------------------------------------------- Páginas protegidas

// /app só é entregue com sessão válida (cookie HttpOnly). Sem sessão: volta para a entrada pública.
func (a *App) registrarPaginas(mux *http.ServeMux) {
	mux.HandleFunc("GET /app", a.paginaApp)
	mux.HandleFunc("GET /app/", a.paginaApp)
}

func (a *App) paginaApp(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	ck, err := r.Cookie(NomeCookie)
	if err != nil || ck.Value == "" {
		http.Redirect(w, r, "/", http.StatusFound)
		return
	}
	s, err := acesso.ValidarSessao(r.Context(), a.DB, ck.Value)
	if err != nil || s == nil {
		a.apagarCookie(w)
		http.Redirect(w, r, "/", http.StatusFound)
		return
	}
	html, err := a.PaginaApp()
	if err != nil {
		http.Error(w, "Front não compilado (go run ./cmd/buildweb).", http.StatusServiceUnavailable)
		return
	}
	httpx.CabecalhoHTML(w)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write(html)
}

// ----------------------------------------------------------------- Webhook WhatsApp (Evolution API)

func (a *App) registrarWebhooks(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/webhooks/evolution", a.webhookEvolution)
}

func (a *App) webhookEvolution(w http.ResponseWriter, r *http.Request) {
	segredo := r.Header.Get("X-Webhook-Segredo")
	if segredo == "" {
		// Compatibilidade: instâncias da Evolution configuradas com ?segredo= na URL continuam funcionando,
		// mas a URL pode ir para logs de proxies (auditoria S11). Prefira o cabeçalho X-Webhook-Segredo.
		segredo = r.URL.Query().Get("segredo")
		if segredo != "" {
			avisoSegredoNaURL.Do(func() {
				slog.Warn("webhook do WhatsApp com o segredo na URL; configure o cabeçalho X-Webhook-Segredo na Evolution")
			})
		}
	}
	if !iguais(segredo, a.WebhookSegredo) {
		http.Error(w, "não autorizado", http.StatusUnauthorized)
		return
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, 256<<10))
	if err != nil {
		http.Error(w, "corpo inválido", http.StatusBadRequest)
		return
	}
	tipo, inst, m, ok := whatsapp.LerPayload(raw)
	if !ok || !strings.HasPrefix(tipo, "messages.upsert") {
		w.WriteHeader(http.StatusNoContent) // outros eventos: aceita e ignora
		return
	}
	ctx := r.Context()
	novo, err := whatsapp.Guardar(ctx, a.DB, tipo, inst, m, raw)
	if err != nil {
		http.Error(w, "erro", http.StatusInternalServerError) // Evolution tenta de novo
		return
	}
	if !novo {
		w.WriteHeader(http.StatusNoContent) // reenvio: já tratado
		return
	}
	resp, err := whatsapp.Responder(ctx, a.DB, m)
	msgErro := ""
	if err != nil {
		msgErro = err.Error()
	} else if resp != "" && a.WhatsApp != nil {
		if err := a.WhatsApp.EnviarTexto(ctx, m.Remetente, resp); err != nil {
			msgErro = err.Error()
			slog.WarnContext(ctx, "resposta WhatsApp não enviada", "erro", err.Error())
		}
	}
	whatsapp.MarcarProcessado(ctx, a.DB, inst, m.EventoID, msgErro)
	w.WriteHeader(http.StatusNoContent)
}

// ----------------------------------------------------------------- Cron (Cloud Scheduler)

func (a *App) registrarCron(mux *http.ServeMux) {
	mux.HandleFunc("POST /interno/cron/recorrentes", a.cron(a.cronRecorrentes))
	mux.HandleFunc("POST /interno/cron/limpeza", a.cron(a.cronLimpeza))
	// Vercel Cron Jobs chamam com GET e "Authorization: Bearer <CRON_SECRET>".
	mux.HandleFunc("GET /interno/cron/recorrentes", a.cron(a.cronRecorrentes))
	mux.HandleFunc("GET /interno/cron/limpeza", a.cron(a.cronLimpeza))
}

func (a *App) cron(fn func(r *http.Request) (any, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		segredo := r.Header.Get("X-Cron-Segredo")
		if b, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer "); ok && segredo == "" {
			segredo = b
		}
		if a.CronSegredo == "" || !iguais(segredo, a.CronSegredo) {
			http.Error(w, "não autorizado", http.StatusUnauthorized)
			return
		}
		out, err := fn(r)
		if err != nil {
			slog.ErrorContext(r.Context(), "cron falhou", "rota", r.URL.Path, "erro", err.Error())
			httpx.EscreverJSON(w, http.StatusInternalServerError, httpx.Falha("ERRO_INTERNO", "falha"))
			return
		}
		httpx.EscreverJSON(w, http.StatusOK, httpx.Sucesso(out, ""))
	}
}

func (a *App) cronRecorrentes(r *http.Request) (any, error) {
	defer a.espelharAgora(r.Context())
	criadas, err := ordens.GerarDevidas(r.Context(), a.DB)
	if len(criadas) > 0 {
		a.avisarRecorrentes(r.Context(), criadas)
		a.mudou()
	}
	return view.M{"criadas": len(criadas)}, err
}

func (a *App) cronLimpeza(r *http.Request) (any, error) {
	defer a.espelharAgora(r.Context())
	n1, err := notificacoes.LimparAntigas(r.Context(), a.DB)
	if err != nil {
		return nil, err
	}
	n2, err := acesso.LimparSessoesExpiradas(r.Context(), a.DB)
	if err != nil {
		return nil, err
	}
	n3, err := seguranca.LimparCaptchasUsados(r.Context(), a.DB)
	return view.M{"notificacoes": n1, "sessoes": n2, "captchas": n3}, err
}

var avisoSegredoNaURL sync.Once
