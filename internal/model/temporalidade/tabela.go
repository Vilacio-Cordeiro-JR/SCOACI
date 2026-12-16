package temporalidade

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"unicode"
)

// Tabela: índice das tipologias (folhas com "documento") da árvore da Tabela de Temporalidade.
// É a fonte oficial: a memória do assistente só aceita códigos que existem aqui, com o nome daqui.
type Tabela struct {
	docs map[string]Doc
}

type Doc struct {
	Cod           string
	Descricao     string
	Corrente      string // prazo na fase corrente (prazo_vigencia)
	Intermediaria string // prazo na fase intermediária (unidade_atribuicao_arquivistica)
	Destino       string // Eliminação | Guarda permanente | conforme observação
	Obs           string
	Caminho       string // "001 organização administrativa > subfunção > atividade"
}

type noArvore struct {
	Cod       string     `json:"cod"`
	Descricao string     `json:"descricao"`
	Documento *docArvore `json:"documento"`
	Filhos    []noArvore `json:"filhos"`
}

type docArvore struct {
	Vigencia      any   `json:"prazo_vigencia"`
	Intermediaria any   `json:"unidade_atribuicao_arquivistica"`
	Eliminacao    *bool `json:"eliminacao"`
	Obs           any   `json:"obs"`
}

var ReCodigo = regexp.MustCompile(`^\d{3}\.\d{2}\.\d{2}\.\d{3}$`)

// CarregarTabela lê o arvore_temporalidade.json.
func CarregarTabela(b []byte) (*Tabela, error) {
	var raiz noArvore
	if err := json.Unmarshal(b, &raiz); err != nil {
		return nil, err
	}
	t := &Tabela{docs: map[string]Doc{}}
	var andar func(n noArvore, caminho []noArvore)
	andar = func(n noArvore, caminho []noArvore) {
		if n.Documento != nil && ReCodigo.MatchString(n.Cod) {
			t.docs[n.Cod] = Doc{
				Cod: n.Cod, Descricao: strings.TrimSpace(n.Descricao),
				Corrente: valorTexto(n.Documento.Vigencia), Intermediaria: valorTexto(n.Documento.Intermediaria),
				Destino: destinoTexto(n.Documento.Eliminacao), Obs: valorTexto(n.Documento.Obs),
				Caminho: caminhoTexto(caminho),
			}
		}
		for _, f := range n.Filhos {
			andar(f, append(caminho[:len(caminho):len(caminho)], n))
		}
	}
	andar(raiz, nil)
	if len(t.docs) == 0 {
		return nil, errors.New("tabela sem tipologias")
	}
	return t, nil
}

func valorTexto(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return strings.TrimSpace(x)
	case float64:
		return strings.TrimSuffix(fmt.Sprintf("%g", x), ".0")
	default:
		return fmt.Sprint(x)
	}
}

func destinoTexto(elim *bool) string {
	switch {
	case elim == nil:
		return "conforme observação"
	case *elim:
		return "Eliminação"
	default:
		return "Guarda permanente"
	}
}

// caminho como no agente.js: [raiz, área, função, subfunção, atividade] → função (minúsculas) > subfunção > atividade.
func caminhoTexto(c []noArvore) string {
	var partes []string
	if len(c) > 2 {
		partes = append(partes, c[2].Cod+" "+strings.ToLower(c[2].Descricao))
	}
	for i := 3; i <= 4 && i < len(c); i++ {
		partes = append(partes, c[i].Descricao)
	}
	return strings.Join(partes, " > ")
}

func (t *Tabela) Doc(cod string) (Doc, bool) {
	if t == nil {
		return Doc{}, false
	}
	d, ok := t.docs[strings.TrimSpace(cod)]
	return d, ok
}

func (t *Tabela) Total() int { return len(t.docs) }

// LinhaCandidata no mesmo formato das candidatas montadas pelo navegador (agente.js, linhaCandidata).
func (d Doc) LinhaCandidata() string {
	obs := strings.Join(strings.Fields(d.Obs), " ")
	if r := []rune(obs); len(r) > 180 {
		obs = string(r[:180])
	}
	if obs == "" {
		obs = "-"
	}
	return strings.Join([]string{d.Cod, d.Descricao, d.Corrente, d.Intermediaria, d.Destino, obs, d.Caminho}, " | ")
}

// ---------------------------------------------------------------- texto e semelhança

var paradas = map[string]bool{
	"a": true, "o": true, "as": true, "os": true, "e": true, "de": true, "da": true, "do": true, "das": true, "dos": true,
	"em": true, "no": true, "na": true, "nos": true, "nas": true, "um": true, "uma": true, "para": true, "pra": true,
	"com": true, "por": true, "que": true, "se": true, "ao": true, "aos": true, "ou": true, "sobre": true, "como": true,
	"onde": true, "qual": true, "quanto": true, "tempo": true, "guardo": true, "arquivo": true, "classifico": true,
	"documento": true, "documentos": true, "eu": true, "meu": true, "minha": true, "isso": true, "esse": true, "essa": true,
}

var semAcento = map[rune]rune{
	'á': 'a', 'à': 'a', 'â': 'a', 'ã': 'a', 'ä': 'a', 'é': 'e', 'è': 'e', 'ê': 'e', 'ë': 'e',
	'í': 'i', 'ì': 'i', 'î': 'i', 'ï': 'i', 'ó': 'o', 'ò': 'o', 'ô': 'o', 'õ': 'o', 'ö': 'o',
	'ú': 'u', 'ù': 'u', 'û': 'u', 'ü': 'u', 'ç': 'c', 'ñ': 'n', 'º': 'o', 'ª': 'a',
}

// Normalizar: minúsculas, sem acento, só letras e números separados por espaço.
func Normalizar(s string) string {
	var b strings.Builder
	espaco := true
	for _, r := range strings.ToLower(s) {
		if sem, ok := semAcento[r]; ok {
			r = sem
		}
		switch {
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			b.WriteRune(r)
			espaco = false
		default:
			if !espaco {
				b.WriteByte(' ')
				espaco = true
			}
		}
	}
	return strings.TrimSpace(b.String())
}

// Termos: palavras relevantes (sem as muito comuns), com plural simples reduzido.
func Termos(s string) map[string]bool {
	out := map[string]bool{}
	for _, p := range strings.Fields(Normalizar(s)) {
		if paradas[p] || len(p) < 2 {
			continue
		}
		if len(p) > 4 && strings.HasSuffix(p, "s") {
			p = strings.TrimSuffix(p, "s")
		}
		out[p] = true
	}
	return out
}

// Semelhanca (Dice) entre dois textos: 2·|A∩B| / (|A|+|B|), de 0 a 1.
func Semelhanca(a, b string) float64 { return semTermos(Termos(a), Termos(b)) }

func semTermos(a, b map[string]bool) float64 {
	if len(a) == 0 || len(b) == 0 {
		return 0
	}
	n := 0
	for t := range a {
		if b[t] {
			n++
		}
	}
	return 2 * float64(n) / float64(len(a)+len(b))
}

// Obvio: a descrição já contém o nome da tipologia (todas as palavras relevantes) ou é quase igual a ele.
func Obvio(descricao, tipologia string) bool {
	d, t := Termos(descricao), Termos(tipologia)
	if len(t) == 0 {
		return false
	}
	todas := true
	for p := range t {
		if !d[p] {
			todas = false
			break
		}
	}
	return todas || semTermos(d, t) >= 0.7
}
