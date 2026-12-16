package httpx

import (
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"scoaci/internal/model/erros"
)

// SaltosProxy = quantos proxies confiáveis ficam na frente do servidor (Firebase Hosting + front-end do Google).
// 0 = usa o endereço da conexão. O cliente pode forjar o começo do X-Forwarded-For; por isso o IP é lido
// contando da DIREITA (entradas acrescentadas pelos proxies confiáveis). Configure PROXIES_CONFIAVEIS em produção.
var SaltosProxy = 0

// IPCliente devolve o IP real do visitante (base do limite de requisições e da auditoria).
func IPCliente(r *http.Request) string {
	if SaltosProxy > 0 {
		partes := strings.Split(r.Header.Get("X-Forwarded-For"), ",")
		if i := len(partes) - SaltosProxy; i >= 0 && i < len(partes) {
			if p := net.ParseIP(strings.TrimSpace(partes[i])); p != nil {
				return p.String()
			}
		}
	}
	h, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return h
}

// ExigirAJAX bloqueia CSRF: toda escrita em /api/ precisa do cabeçalho X-Requested-With, que um formulário
// de outro site não consegue enviar (e o servidor não libera CORS). Webhooks e cron têm autenticação própria.
func ExigirAJAX(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead && strings.HasPrefix(r.URL.Path, "/api/") &&
			!strings.HasPrefix(r.URL.Path, "/api/webhooks/") && r.Header.Get("X-Requested-With") != "scoaci" {
			EscreverJSON(w, http.StatusForbidden, Falha(erros.SemPermissao, "Requisição bloqueada (origem não confiável)."))
			return
		}
		next.ServeHTTP(w, r)
	})
}

// Limitador: balde de fichas por chave (IP), em memória. Protege login/captcha contra força bruta e o
// servidor contra laços no front. Em várias instâncias cada uma limita a sua parte (suficiente para o porte).
type Limitador struct {
	mu      sync.Mutex
	taxa    float64 // fichas por segundo
	rajada  float64
	baldes  map[string]*balde
	agora   func() time.Time
	ultimaL time.Time
}

type balde struct {
	fichas float64
	visto  time.Time
}

func NovoLimitador(porMinuto, rajada int) *Limitador {
	return &Limitador{taxa: float64(porMinuto) / 60, rajada: float64(rajada), baldes: map[string]*balde{}, agora: time.Now}
}

func (l *Limitador) Permitir(chave string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	agora := l.agora()
	if agora.Sub(l.ultimaL) > time.Minute { // limpeza periódica
		for k, b := range l.baldes {
			if agora.Sub(b.visto) > 10*time.Minute {
				delete(l.baldes, k)
			}
		}
		l.ultimaL = agora
	}
	b, ok := l.baldes[chave]
	if !ok {
		b = &balde{fichas: l.rajada, visto: agora}
		l.baldes[chave] = b
	}
	b.fichas = min(l.rajada, b.fichas+agora.Sub(b.visto).Seconds()*l.taxa)
	b.visto = agora
	if b.fichas < 1 {
		return false
	}
	b.fichas--
	return true
}

// Limitar aplica o limitador por IP nas rotas cujo caminho combina com o filtro.
func Limitar(l *Limitador, filtro func(r *http.Request) bool) Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if filtro(r) && !l.Permitir(IPCliente(r)) {
				w.Header().Set("Retry-After", "60")
				EscreverJSON(w, http.StatusTooManyRequests, Falha(erros.LimiteExcedido, "Muitas requisições. Aguarde um minuto e tente novamente."))
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// CSP para as páginas HTML. Libera só os CDNs que o front usa, as fontes da marca (Google Fonts) e o reCAPTCHA.
const PoliticaCSP = "default-src 'self'; " +
	"script-src 'self' 'unsafe-inline' 'unsafe-eval' https://cdn.tailwindcss.com https://cdn.jsdelivr.net https://www.google.com https://www.gstatic.com; " +
	"style-src 'self' 'unsafe-inline' https://cdnjs.cloudflare.com https://fonts.googleapis.com; " +
	"font-src 'self' https://cdnjs.cloudflare.com https://fonts.gstatic.com data:; " +
	"img-src 'self' data: blob:; " +
	"connect-src 'self'; " +
	"frame-src 'self' https://www.google.com; " +
	"object-src 'none'; base-uri 'self'; form-action 'self'; frame-ancestors 'self'"

// CabecalhoHTML aplica CSP e cabeçalhos de página.
func CabecalhoHTML(w http.ResponseWriter) {
	w.Header().Set("Content-Security-Policy", PoliticaCSP)
	w.Header().Set("Cross-Origin-Opener-Policy", "same-origin")
}
