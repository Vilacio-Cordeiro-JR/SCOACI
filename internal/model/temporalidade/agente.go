// Package temporalidade: regras do assistente de classificação da Tabela de Temporalidade
// (Decreto n. 4.999/2025). A tabela em si é conteúdo estático (web/tt, sincronizado do repositório
// TabelaDeTemporalidade); aqui ficam só a montagem do pedido ao modelo e o limite de uso por usuário.
// Porta fiel de api/agente.js daquele repositório.
package temporalidade

import (
	"encoding/json"
	"regexp"
	"strings"
	"sync"
	"time"

	"scoaci/internal/platform/llm"
)

const (
	MaxMsg     = 1000
	MaxHist    = 6
	MaxCand    = 14
	MaxCandLen = 420
)

// Prompts vêm de web/tt/origem/agent/prompts.json (gerado na sincronização a partir dos prompts do repositório da tabela).
type Prompts struct {
	CHAT     string `json:"CHAT"`
	PESQUISA string `json:"PESQUISA"`
}

func LerPrompts(b []byte) (Prompts, error) {
	var p Prompts
	err := json.Unmarshal(b, &p)
	return p, err
}

// Pedido é o corpo enviado pelo painel do assistente (agente.js).
type Pedido struct {
	Modo       string         `json:"modo"` // "chat" (padrão) | "pesquisa"
	Consulta   string         `json:"consulta"`
	Mensagens  []llm.Mensagem `json:"mensagens"`
	Candidatas []any          `json:"candidatas"`
}

var (
	reEspacos   = regexp.MustCompile(`\s+`)
	reEspLinha  = regexp.MustCompile(`[ \t]+`)
	reMuitasLin = regexp.MustCompile(`\n{3,}`)
)

// texto normaliza espaços e corta em max caracteres (runas), como a função texto() do agente.js.
func texto(v any, max int, linhas bool) string {
	s, _ := v.(string)
	if s == "" && v != nil {
		if b, err := json.Marshal(v); err == nil && string(b) != "null" {
			s = strings.Trim(string(b), `"`)
		}
	}
	if linhas {
		s = reMuitasLin.ReplaceAllString(reEspLinha.ReplaceAllString(s, " "), "\n\n")
	} else {
		s = reEspacos.ReplaceAllString(s, " ")
	}
	s = strings.TrimSpace(s)
	if r := []rune(s); len(r) > max {
		s = strings.TrimSpace(string(r[:max]))
	}
	return s
}

// Montar devolve as mensagens para o modelo e se a resposta deve ser JSON. ok=false = pedido inválido.
func Montar(p Pedido, pr Prompts) (msgs []llm.Mensagem, comoJSON bool, ok bool) {
	var cand []string
	for _, c := range p.Candidatas {
		if len(cand) == MaxCand {
			break
		}
		if t := texto(c, MaxCandLen, false); t != "" {
			cand = append(cand, t)
		}
	}
	bloco := "CANDIDATAS\n(nenhuma encontrada pela busca local)"
	if len(cand) > 0 {
		bloco = "CANDIDATAS\n" + strings.Join(cand, "\n")
	}

	if p.Modo == "pesquisa" {
		consulta := texto(p.Consulta, 200, false)
		if consulta == "" {
			return nil, false, false
		}
		return []llm.Mensagem{
			{Role: "system", Content: pr.PESQUISA},
			{Role: "user", Content: "CONSULTA: " + consulta + "\n\n" + bloco},
		}, true, true
	}

	var hist []llm.Mensagem
	for _, m := range p.Mensagens {
		if m.Role != "user" && m.Role != "assistant" {
			continue
		}
		hist = append(hist, m)
	}
	if len(hist) > MaxHist {
		hist = hist[len(hist)-MaxHist:]
	}
	limpo := hist[:0]
	for _, m := range hist {
		max := 2000
		if m.Role == "user" {
			max = MaxMsg
		}
		if c := texto(m.Content, max, true); c != "" {
			limpo = append(limpo, llm.Mensagem{Role: m.Role, Content: c})
		}
	}
	if len(limpo) == 0 || limpo[len(limpo)-1].Role != "user" {
		return nil, false, false
	}
	ultima := limpo[len(limpo)-1]
	msgs = append([]llm.Mensagem{{Role: "system", Content: pr.CHAT}}, limpo[:len(limpo)-1]...)
	msgs = append(msgs, llm.Mensagem{Role: "user", Content: ultima.Content + "\n\n" + bloco})
	return msgs, false, true
}

// Limite: perguntas por usuário numa janela de 1 hora, em memória (cada instância conta a sua parte).
type Limite struct {
	Max   int
	Agora func() time.Time

	mu  sync.Mutex
	usu map[int64][]time.Time
}

// Permitir registra um uso se ainda houver saldo.
func (l *Limite) Permitir(usuario int64) bool {
	agora := time.Now
	if l.Agora != nil {
		agora = l.Agora
	}
	t := agora()
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.usu == nil || len(l.usu) > 5000 {
		l.usu = map[int64][]time.Time{}
	}
	lista := l.usu[usuario][:0:0]
	for _, x := range l.usu[usuario] {
		if t.Sub(x) < time.Hour {
			lista = append(lista, x)
		}
	}
	if l.Max > 0 && len(lista) >= l.Max {
		l.usu[usuario] = lista
		return false
	}
	l.usu[usuario] = append(lista, t)
	return true
}
