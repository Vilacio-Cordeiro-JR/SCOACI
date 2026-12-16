package httpx

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"log/slog"
	"net/http"
	"runtime/debug"
	"strings"
	"time"

	"scoaci/internal/model/erros"
)

type Middleware func(http.Handler) http.Handler

// Encadear aplica os middlewares na ordem em que aparecem (o primeiro é o mais externo).
func Encadear(h http.Handler, ms ...Middleware) http.Handler {
	for i := len(ms) - 1; i >= 0; i-- {
		h = ms[i](h)
	}
	return h
}

type chaveCtx int

const chaveRequestID chaveCtx = iota

func RequestID(ctx context.Context) string {
	v, _ := ctx.Value(chaveRequestID).(string)
	return v
}

// ComRequestID reaproveita o trace do Google (X-Cloud-Trace-Context) quando existir.
func ComRequestID(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := r.Header.Get("X-Request-Id")
		if id == "" {
			if t := r.Header.Get("X-Cloud-Trace-Context"); t != "" {
				id, _, _ = strings.Cut(t, "/")
			}
		}
		if id == "" {
			b := make([]byte, 8)
			_, _ = rand.Read(b)
			id = hex.EncodeToString(b)
		}
		w.Header().Set("X-Request-Id", id)
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), chaveRequestID, id)))
	})
}

// Recuperar impede que um panic derrube a instância; responde no envelope padrão.
func Recuperar(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if p := recover(); p != nil {
				slog.ErrorContext(r.Context(), "panic", "valor", p, "stack", string(debug.Stack()), "request_id", RequestID(r.Context()))
				EscreverJSON(w, http.StatusInternalServerError, Falha(erros.Interno, "Erro interno."))
			}
		}()
		next.ServeHTTP(w, r)
	})
}

type gravadorStatus struct {
	http.ResponseWriter
	status int
	bytes  int
}

func (g *gravadorStatus) WriteHeader(s int) { g.status = s; g.ResponseWriter.WriteHeader(s) }
func (g *gravadorStatus) Write(b []byte) (int, error) {
	if g.status == 0 {
		g.status = http.StatusOK
	}
	n, err := g.ResponseWriter.Write(b)
	g.bytes += n
	return n, err
}
func (g *gravadorStatus) Unwrap() http.ResponseWriter { return g.ResponseWriter } // mantém Flush (SSE)

// Registrar loga método, rota, status e duração de cada requisição (exceto health checks).
func Registrar(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/healthz" {
			next.ServeHTTP(w, r)
			return
		}
		ini := time.Now()
		g := &gravadorStatus{ResponseWriter: w}
		next.ServeHTTP(g, r)
		slog.InfoContext(r.Context(), "http",
			"metodo", r.Method, "rota", r.URL.Path, "status", g.status, "bytes", g.bytes,
			"ms", time.Since(ini).Milliseconds(), "request_id", RequestID(r.Context()))
	})
}

// CabecalhosSeguranca aplica cabeçalhos básicos. O CSP libera os CDNs que o front atual usa
// (Tailwind, Font Awesome, Chart.js) — manter a aparência idêntica exige isso nesta fase.
func CabecalhosSeguranca(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
		h.Set("X-Frame-Options", "SAMEORIGIN")
		h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
		// HSTS (auditoria S8): só em HTTPS (atrás do proxy da Vercel, X-Forwarded-Proto). Sem includeSubDomains,
		// para não afetar outros subdomínios da Prefeitura que ainda usem HTTP.
		if r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https" {
			h.Set("Strict-Transport-Security", "max-age=31536000")
		}
		next.ServeHTTP(w, r)
	})
}

// LimitarCorpo protege contra payloads gigantes (o GAS aceitava ~50 MB; aqui 2 MB basta,
// importação de TXT incluída).
func LimitarCorpo(max int64) Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			r.Body = http.MaxBytesReader(w, r.Body, max)
			next.ServeHTTP(w, r)
		})
	}
}
