// Package health expõe as sondas do Cloud Run:
//
//	/healthz — o processo está vivo (não toca no banco; barato).
//	/readyz  — o processo consegue atender (faz ping no banco com tempo limite curto).
package health

import (
	"context"
	"net/http"
	"time"

	"scoaci/internal/platform/httpx"
)

type Handler struct {
	Banco  interface{ PingContext(context.Context) error }
	Versao string
}

func (h Handler) Registrar(mux *http.ServeMux) {
	mux.HandleFunc("GET /healthz", h.vivo)
	mux.HandleFunc("GET /readyz", h.pronto)
}

func (h Handler) vivo(w http.ResponseWriter, _ *http.Request) {
	httpx.EscreverJSON(w, http.StatusOK, httpx.Sucesso(map[string]string{"versao": h.Versao}, ""))
}

func (h Handler) pronto(w http.ResponseWriter, r *http.Request) {
	if h.Banco == nil {
		httpx.EscreverJSON(w, http.StatusServiceUnavailable, httpx.Falha("OCUPADO", "Banco não configurado."))
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	if err := h.Banco.PingContext(ctx); err != nil {
		httpx.EscreverJSON(w, http.StatusServiceUnavailable, httpx.Falha("OCUPADO", "Banco indisponível."))
		return
	}
	httpx.EscreverJSON(w, http.StatusOK, httpx.Sucesso(map[string]string{"versao": h.Versao, "banco": "ok"}, ""))
}
