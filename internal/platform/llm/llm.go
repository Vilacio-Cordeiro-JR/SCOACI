// Package llm fala com provedores de modelos compatíveis com a API de chat da OpenAI.
//
// O assistente usa uma CADEIA de provedores (Cadeia): o Gemini (Google AI Studio, plano grátis) é o principal e a
// Groq é a reserva. A cadeia NUNCA espera por cota: se um provedor está sem cota, pede para esperar (429) ou
// falha, o mesmo pedido vai na hora para o próximo.
//
// As chaves só existem no servidor (variáveis GEMINI_API_KEY e LLM_API_KEY); o navegador nunca as vê, e elas
// nunca vão para o log.
package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"
)

// Assistente é o que o controller usa: um provedor só (Cliente) ou a cadeia de provedores (Cadeia).
type Assistente interface {
	Ativo() bool
	Completar(ctx context.Context, msgs []Mensagem, comoJSON bool) (texto, modelo string, err error)
}

// Cliente é UM provedor. Modelo é o principal; Reserva, um segundo modelo do mesmo provedor.
type Cliente struct {
	Nome       string // "gemini", "groq"... (só para o log)
	URL        string // ex.: https://api.groq.com/openai/v1
	Chave      string
	Modelo     string
	Reserva    string
	Raciocinio string // low | medium | high | off
	// RaciocinioMinimo: o provedor não aceita desligar o raciocínio (Gemini 3: o mínimo é "low").
	RaciocinioMinimo string
	// MaxTokens/MaxTokensJSON: teto da resposta (0 = 900/500). No Gemini o raciocínio conta nesse teto,
	// por isso ele usa valores maiores.
	MaxTokens, MaxTokensJSON int
	Tempo                    time.Duration // tempo máximo de cada chamada (0 = 25 s)
	// Cota: controle local de pedidos por minuto e por dia (nil = sem controle; o 429 do provedor manda).
	Cota *Cota
	HTTP *http.Client
}

type Mensagem struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

// ErroProvedor guarda o status HTTP devolvido pelo provedor (0 = falha de rede ou resposta inválida).
type ErroProvedor struct {
	Status int
	Motivo string
}

func (e *ErroProvedor) Error() string { return fmt.Sprintf("provedor %d: %s", e.Status, e.Motivo) }

// Ativo diz se há chave configurada.
func (c *Cliente) Ativo() bool { return c != nil && strings.TrimSpace(c.Chave) != "" }

// Completar envia a conversa e devolve o texto da resposta e o modelo que respondeu.
// comoJSON=true pede saída em objeto JSON (modo pesquisa); a resposta é conferida e limpa (sem cercas ```).
func (c *Cliente) Completar(ctx context.Context, msgs []Mensagem, comoJSON bool) (string, string, error) {
	if !c.Ativo() {
		return "", "", errors.New("llm: sem chave")
	}
	var ultimo error
	for _, m := range []string{c.Modelo, c.Reserva} {
		if m == "" {
			continue
		}
		if motivo := c.Cota.Livre(m); motivo != "" { // sem esperar: pula para o próximo
			ultimo = &ErroProvedor{Status: http.StatusTooManyRequests, Motivo: motivo}
			slog.InfoContext(ctx, "llm: modelo pulado", "provedor", c.Nome, "modelo", m, "motivo", motivo)
			continue
		}
		txt, tokens, err := c.chamar(ctx, m, msgs, comoJSON)
		if err == nil {
			c.Cota.Registrar(m, tokens)
			return txt, m, nil
		}
		ultimo = err
		slog.InfoContext(ctx, "llm: modelo falhou", "provedor", c.Nome, "modelo", m, "motivo", err.Error())
		var ep *ErroProvedor
		if errors.As(err, &ep) && ep.Status != 0 && ep.Status != 429 && ep.Status < 500 && ep.Status != http.StatusNotFound {
			break // erro do pedido ou da chave: o outro modelo do mesmo provedor falharia igual
		}
	}
	return "", "", ultimo
}

func (c *Cliente) chamar(ctx context.Context, modelo string, msgs []Mensagem, comoJSON bool) (string, int, error) {
	maxTok, maxJSON := c.MaxTokens, c.MaxTokensJSON
	if maxTok <= 0 {
		maxTok = 900
	}
	if maxJSON <= 0 {
		maxJSON = 500
	}
	corpo := map[string]any{"model": modelo, "messages": msgs, "temperature": 0.2, "max_tokens": maxTok}
	if comoJSON {
		corpo["max_tokens"] = maxJSON
		corpo["response_format"] = map[string]string{"type": "json_object"}
	}
	r := strings.TrimSpace(c.Raciocinio)
	if (r == "" || r == "off" || r == "none") && c.RaciocinioMinimo != "" {
		r = c.RaciocinioMinimo
	}
	if r != "" && r != "off" && r != "none" {
		corpo["reasoning_effort"] = r
	}
	b, _ := json.Marshal(corpo)
	tempo := c.Tempo
	if tempo <= 0 {
		tempo = 25 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, tempo)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(c.URL, "/")+"/chat/completions", bytes.NewReader(b))
	if err != nil {
		return "", 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+c.Chave)
	hc := c.HTTP
	if hc == nil {
		hc = http.DefaultClient // o prazo vem do contexto (Tempo); nenhuma repetição automática
	}
	resp, err := hc.Do(req)
	if err != nil {
		return "", 0, &ErroProvedor{Motivo: "rede ou tempo esgotado"}
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode == http.StatusTooManyRequests {
		// Cota do dia (texto fala em "PerDay"/"daily") fica marcada até a virada; a do minuto só pula este pedido.
		if limiteDiario(raw) {
			c.Cota.Esgotar(modelo)
			return "", 0, &ErroProvedor{Status: 429, Motivo: "cota do dia esgotada"}
		}
		return "", 0, &ErroProvedor{Status: 429, Motivo: "limite por minuto"}
	}
	if resp.StatusCode != http.StatusOK {
		return "", 0, &ErroProvedor{Status: resp.StatusCode, Motivo: motivoStatus(resp.StatusCode)}
	}
	var out struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
		Usage struct {
			Total int `json:"total_tokens"`
		} `json:"usage"`
	}
	if json.Unmarshal(raw, &out) != nil || len(out.Choices) == 0 {
		return "", 0, &ErroProvedor{Status: 502, Motivo: "resposta inválida"}
	}
	txt := strings.TrimSpace(out.Choices[0].Message.Content)
	if comoJSON {
		txt = limparJSON(txt)
		var obj map[string]any
		if json.Unmarshal([]byte(txt), &obj) != nil || obj == nil {
			return "", 0, &ErroProvedor{Status: 502, Motivo: "JSON inválido"}
		}
	}
	if respostaQuebrada(txt) {
		return "", 0, &ErroProvedor{Status: 502, Motivo: "resposta vazia ou quebrada"}
	}
	return txt, out.Usage.Total, nil
}

// limiteDiario: o Google escreve "PerDay" na cota diária (ex.: GenerateRequestsPerDayPerProjectPerModel).
func limiteDiario(corpo []byte) bool {
	s := strings.ToLower(string(corpo))
	return strings.Contains(s, "perday") || strings.Contains(s, "per day") || strings.Contains(s, "daily")
}

func motivoStatus(st int) string {
	switch {
	case st == http.StatusBadRequest:
		return "pedido recusado"
	case st == http.StatusUnauthorized || st == http.StatusForbidden:
		return "chave recusada"
	case st == http.StatusNotFound:
		return "modelo inexistente"
	case st >= 500:
		return "erro do provedor"
	}
	return "status inesperado"
}

// limparJSON tira as cercas de código (```json ... ```) que alguns modelos põem em volta do JSON.
func limparJSON(s string) string {
	s = strings.TrimSpace(s)
	if strings.HasPrefix(s, "```") {
		s = strings.TrimPrefix(s, "```json")
		s = strings.TrimPrefix(s, "```JSON")
		s = strings.TrimPrefix(s, "```")
		s = strings.TrimSuffix(strings.TrimSpace(s), "```")
	}
	return strings.TrimSpace(s)
}

// respostaQuebrada: modelo que travou devolve vazio, reticências ou "Oops"; vale tentar o próximo.
func respostaQuebrada(s string) bool {
	t := strings.Trim(strings.TrimSpace(s), ".… ")
	return t == "" || strings.EqualFold(t, "oops")
}

// Cadeia tenta os provedores na ordem (Gemini → Groq), sem esperar por cota.
type Cadeia struct {
	Provedores []*Cliente
	// Prazo total de um pedido somando as tentativas (0 = 55 s).
	Prazo time.Duration
}

// Ativo: algum provedor tem chave.
func (c *Cadeia) Ativo() bool {
	if c == nil {
		return false
	}
	for _, p := range c.Provedores {
		if p.Ativo() {
			return true
		}
	}
	return false
}

// Completar tenta cada provedor ativo; o primeiro que responder vence. Se todos falharam por cota (429),
// devolve 429 (a tela avisa que o limite gratuito acabou); senão, o último erro.
func (c *Cadeia) Completar(ctx context.Context, msgs []Mensagem, comoJSON bool) (string, string, error) {
	if !c.Ativo() {
		return "", "", errors.New("llm: sem chave")
	}
	prazo := c.Prazo
	if prazo <= 0 {
		prazo = 55 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, prazo)
	defer cancel()
	var ultimo error
	soCota := true
	for i, p := range c.Provedores {
		if !p.Ativo() {
			continue
		}
		txt, modelo, err := p.Completar(ctx, msgs, comoJSON)
		if err == nil {
			if i > 0 {
				slog.InfoContext(ctx, "llm: respondeu a reserva", "provedor", p.Nome, "modelo", modelo)
			}
			return txt, modelo, nil
		}
		ultimo = err
		var ep *ErroProvedor
		if !errors.As(err, &ep) || ep.Status != http.StatusTooManyRequests {
			soCota = false
		}
		if ctx.Err() != nil {
			break
		}
	}
	if soCota && ultimo != nil {
		return "", "", &ErroProvedor{Status: http.StatusTooManyRequests, Motivo: "cota esgotada em todos os provedores"}
	}
	return "", "", ultimo
}
