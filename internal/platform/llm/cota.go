package llm

import (
	"strings"
	"sync"
	"time"
)

// Limite de um modelo no plano grátis: pedidos por minuto e por dia.
type Limite struct{ PorMinuto, PorDia int }

// LimitesGemini: plano grátis do Google AI Studio, por modelo e por PROJETO (várias chaves do mesmo projeto
// dividem a mesma cota). Números de referência de out–nov/2026; confira os do seu projeto no AI Studio.
// O 429 do Google é quem manda de verdade: esta conta só serve para não gastar uma chamada que já vai falhar.
func LimitesGemini(modelo string) Limite {
	if strings.Contains(modelo, "flash-lite") {
		return Limite{PorMinuto: 15, PorDia: 500}
	}
	return Limite{PorMinuto: 5, PorDia: 20}
}

// Cota conta os pedidos de cada modelo nesta instância do servidor. Na Vercel cada instância tem a sua conta,
// por isso ela é só um freio; quando o Google responde 429 de cota diária, o modelo fica marcado como esgotado
// até a virada do dia do Pacífico (a cota do Google vira à meia-noite de lá: 4h ou 5h em Brasília).
type Cota struct {
	Limites func(modelo string) Limite
	Agora   func() time.Time // substituível em testes

	mu      sync.Mutex
	modelos map[string]*usoModelo
}

type usoModelo struct {
	minuto   []time.Time // pedidos dos últimos 60 s
	dia      string      // AAAA-MM-DD no fuso do Pacífico
	pedidos  int
	tokens   int
	esgotado bool
}

// NovaCota cria a conta com os limites dados.
func NovaCota(limites func(string) Limite) *Cota {
	return &Cota{Limites: limites, Agora: time.Now, modelos: map[string]*usoModelo{}}
}

var fusoPacifico = func() *time.Location {
	if l, err := time.LoadLocation("America/Los_Angeles"); err == nil {
		return l
	}
	return time.FixedZone("PST", -8*3600)
}()

// uso devolve o estado do modelo já com o dia e a janela de 1 minuto atualizados. Chamar com mu travado.
func (c *Cota) uso(modelo string) (*usoModelo, time.Time) {
	agora := c.Agora()
	u := c.modelos[modelo]
	if u == nil {
		u = &usoModelo{}
		c.modelos[modelo] = u
	}
	if dia := agora.In(fusoPacifico).Format("2006-01-02"); u.dia != dia {
		*u = usoModelo{dia: dia} // virou o dia: a conta zera sozinha
	}
	i := 0
	for i < len(u.minuto) && agora.Sub(u.minuto[i]) >= time.Minute {
		i++
	}
	u.minuto = u.minuto[i:]
	return u, agora
}

// Livre diz se o modelo pode ser chamado agora. "" = pode; senão, o motivo para pular (sem esperar).
func (c *Cota) Livre(modelo string) string {
	if c == nil {
		return ""
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	u, agora := c.uso(modelo)
	lim := c.Limites(modelo)
	if u.esgotado || (lim.PorDia > 0 && u.pedidos >= lim.PorDia) {
		return "cota do dia esgotada"
	}
	if lim.PorMinuto > 0 && len(u.minuto) >= lim.PorMinuto {
		espera := time.Minute - agora.Sub(u.minuto[0])
		return "limite por minuto (mandaria esperar " + espera.Round(time.Second).String() + ")"
	}
	return ""
}

// Registrar conta um pedido que deu certo.
func (c *Cota) Registrar(modelo string, tokens int) {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	u, agora := c.uso(modelo)
	u.minuto = append(u.minuto, agora)
	u.pedidos++
	u.tokens += tokens
}

// Esgotar marca o modelo sem cota até a virada do dia (429 de cota diária).
func (c *Cota) Esgotar(modelo string) {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	u, _ := c.uso(modelo)
	u.esgotado = true
}

// UsoHoje: pedidos e tokens do dia por modelo (para diagnóstico; nada de conteúdo).
func (c *Cota) UsoHoje() map[string]map[string]any {
	out := map[string]map[string]any{}
	if c == nil {
		return out
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for m := range c.modelos {
		u, _ := c.uso(m)
		lim := c.Limites(m)
		out[m] = map[string]any{"pedidos": u.pedidos, "limiteDia": lim.PorDia, "tokens": u.tokens, "esgotado": u.esgotado}
	}
	return out
}
