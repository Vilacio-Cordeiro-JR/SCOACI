package controller

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"scoaci/internal/model/erros"
	"scoaci/internal/model/espelho"
	"scoaci/internal/model/pendencias"
	"scoaci/internal/platform/httpx"
	"scoaci/internal/rpc"
	"scoaci/internal/view"
)

// despachante garante um envio por vez nesta instância e junta pedidos que chegam durante um envio.
type despachante struct {
	mu        sync.Mutex
	rodando   bool
	denovo    bool
	ultimoFim time.Time
}

// registrarEspelho: rotas chamadas pelo Apps Script da planilha (autenticadas por X-Espelho-Segredo).
func (a *App) registrarEspelho(mux *http.ServeMux) {
	mux.HandleFunc("POST /interno/espelho/sincronizar", a.espelhoAuth(a.espelhoSincronizar))
	mux.HandleFunc("POST /interno/espelho/ressincronizar", a.espelhoAuth(a.espelhoRessincronizar))
	mux.HandleFunc("POST /interno/espelho/editar", a.espelhoAuth(a.espelhoEditar))
	mux.HandleFunc("POST /interno/espelho/entrada", a.espelhoAuth(a.espelhoEntrada))
}

func (a *App) espelhoAuth(fn func(r *http.Request) (any, string, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !a.Espelho.Ativo() || !iguais(r.Header.Get("X-Espelho-Segredo"), a.Espelho.Segredo) {
			httpx.EscreverJSON(w, http.StatusUnauthorized, httpx.Falha("SEM_PERMISSAO", "espelho desativado ou segredo inválido"))
			return
		}
		dados, msg, err := fn(r)
		if err != nil {
			httpx.EscreverJSON(w, http.StatusOK, httpx.DeErro(r, err))
			return
		}
		httpx.EscreverJSON(w, http.StatusOK, httpx.Sucesso(dados, msg))
	}
}

func (a *App) espelhoSincronizar(r *http.Request) (any, string, error) {
	// O Apps Script desiste da chamada em 60 s: respondemos antes, com o que falta na fila.
	ctx, cancel := context.WithTimeout(r.Context(), 45*time.Second)
	defer cancel()
	n, err := espelho.Despachar(ctx, a.DB, a.Espelho)
	if err != nil {
		return nil, "", err
	}
	resto, _ := espelho.Pendentes(r.Context(), a.DB)
	return view.M{"enviados": n, "pendentes": resto}, "", nil
}

func (a *App) espelhoRessincronizar(r *http.Request) (any, string, error) {
	if err := espelho.Ressincronizar(r.Context(), a.DB); err != nil {
		return nil, "", err
	}
	return a.espelhoSincronizar(r)
}

type pedidoEdicao struct {
	Aba     string            `json:"aba"`
	PK      string            `json:"pk"`
	Valores map[string]string `json:"valores"`
	Autor   string            `json:"autor"`
}

func (a *App) espelhoEditar(r *http.Request) (any, string, error) {
	var p pedidoEdicao
	if err := json.NewDecoder(r.Body).Decode(&p); err != nil {
		return nil, "", espelhoInvalido()
	}
	delete(p.Valores, "pk")
	var res espelho.Resultado
	var err error
	if p.PK == "" {
		res, err = espelho.AplicarInsercao(r.Context(), a.DB, p.Aba, p.Valores, p.Autor)
	} else {
		res, err = espelho.AplicarEdicao(r.Context(), a.DB, p.Aba, p.PK, p.Valores, p.Autor)
	}
	if err != nil {
		return nil, "", err
	}
	a.mudou()
	return res, "Gravado no sistema.", nil
}

type pedidoEntrada struct {
	Tipo   string `json:"tipo"`
	Numero string `json:"numero"`
	Ano    string `json:"ano"`
	Caixa  string `json:"caixa"`
	Autor  string `json:"autor"`
}

func (a *App) espelhoEntrada(r *http.Request) (any, string, error) {
	var p pedidoEntrada
	if err := json.NewDecoder(r.Body).Decode(&p); err != nil {
		return nil, "", espelhoInvalido()
	}
	res, err := espelho.RegistrarPedido(r.Context(), a.DB, p.Tipo, p.Numero, p.Ano, p.Caixa, p.Autor)
	if err != nil {
		return nil, "", err
	}
	a.mudou()
	a.avisarLista(r.Context(), &rpc.Sessao{Nome: espelho.Autor(p.Autor)}, p.Tipo, 1, res)
	return view.M{"novos": res.Novos, "repetidos": res.Repetidos}, pendencias.MensagemPedidos(p.Tipo, res), nil
}

func espelhoInvalido() error { return erros.Novo(erros.DadosInvalidos, "corpo inválido") }

// Espelhar dispara o envio da fila em segundo plano (depois de escritas no site). Se um envio já está em
// curso nesta instância, agenda mais uma rodada ao final; no máximo uma rodada a cada 3 s.
func (a *App) Espelhar() {
	if !a.Espelho.Ativo() {
		return
	}
	d := &a.desp
	d.mu.Lock()
	if d.rodando {
		d.denovo = true
		d.mu.Unlock()
		return
	}
	if time.Since(d.ultimoFim) < 3*time.Second {
		d.mu.Unlock()
		return
	}
	d.rodando = true
	d.mu.Unlock()
	go func() {
		for {
			ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
			if _, err := espelho.Despachar(ctx, a.DB, a.Espelho); err != nil {
				slog.Warn("espelho: envio adiado", "erro", err.Error())
			}
			cancel()
			d.mu.Lock()
			if !d.denovo {
				d.rodando, d.ultimoFim = false, time.Now()
				d.mu.Unlock()
				return
			}
			d.denovo = false
			d.mu.Unlock()
		}
	}()
}

// espelharAgora envia a fila dentro da requisição (cron): garante a entrega mesmo sem tráfego no site.
func (a *App) espelharAgora(ctx context.Context) {
	if !a.Espelho.Ativo() {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 40*time.Second)
	defer cancel()
	if _, err := espelho.Despachar(ctx, a.DB, a.Espelho); err != nil {
		slog.WarnContext(ctx, "espelho: envio adiado", "erro", err.Error())
	}
}
