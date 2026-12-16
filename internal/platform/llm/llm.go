// Package llm fala com um provedor de modelos compatível com a API de chat da OpenAI (Groq por padrão).
// A chave só existe no servidor (variável LLM_API_KEY); o navegador nunca a vê.
package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// Cliente: Modelo é o principal; Reserva entra quando o principal falha por limite (429) ou erro do provedor.
type Cliente struct {
	URL        string // ex.: https://api.groq.com/openai/v1
	Chave      string
	Modelo     string
	Reserva    string
	Raciocinio string // low | medium | high | off
	HTTP       *http.Client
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
// json=true pede saída em objeto JSON (modo pesquisa).
func (c *Cliente) Completar(ctx context.Context, msgs []Mensagem, json bool) (string, string, error) {
	if !c.Ativo() {
		return "", "", errors.New("llm: sem chave")
	}
	var ultimo error
	for _, m := range []string{c.Modelo, c.Reserva} {
		if m == "" {
			continue
		}
		txt, err := c.chamar(ctx, m, msgs, json)
		if err == nil {
			return txt, m, nil
		}
		ultimo = err
		var ep *ErroProvedor
		if errors.As(err, &ep) && ep.Status != 0 && ep.Status != 429 && ep.Status < 500 {
			break // erro do pedido: a reserva falharia igual
		}
	}
	return "", "", ultimo
}

func (c *Cliente) chamar(ctx context.Context, modelo string, msgs []Mensagem, comoJSON bool) (string, error) {
	corpo := map[string]any{"model": modelo, "messages": msgs, "temperature": 0.2, "max_tokens": 900}
	if comoJSON {
		corpo["max_tokens"] = 500
		corpo["response_format"] = map[string]string{"type": "json_object"}
	}
	if r := strings.TrimSpace(c.Raciocinio); r != "" && r != "off" {
		corpo["reasoning_effort"] = r
	}
	b, _ := json.Marshal(corpo)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(c.URL, "/")+"/chat/completions", bytes.NewReader(b))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+c.Chave)
	hc := c.HTTP
	if hc == nil {
		hc = &http.Client{Timeout: 25 * time.Second}
	}
	resp, err := hc.Do(req)
	if err != nil {
		return "", &ErroProvedor{Motivo: "rede"}
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != http.StatusOK {
		return "", &ErroProvedor{Status: resp.StatusCode, Motivo: "status"}
	}
	var out struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if json.Unmarshal(raw, &out) != nil || len(out.Choices) == 0 || strings.TrimSpace(out.Choices[0].Message.Content) == "" {
		return "", &ErroProvedor{Status: 502, Motivo: "resposta vazia"}
	}
	return out.Choices[0].Message.Content, nil
}
