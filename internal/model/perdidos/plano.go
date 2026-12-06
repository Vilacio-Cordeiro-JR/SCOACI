// Package perdidos é o Model de processos perdidos: plano de busca em POPs, verificações e histórico (Perdidos.js/Logs.js).
package perdidos

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	"scoaci/internal/model/comum"
)

// Plano de busca versão 2: POP 1 a 4.
//
//	POP 1 - caixas vizinhas (origem ±1..X). Caixa 0 (sequencial): 1..2X à frente.
//	POP 2 - permutações dos dígitos da caixa.             (desligado para caixa 0)
//	POP 3 - variação ±1 de cada dígito (sem repetir 1/2; máx. 10). (desligado para caixa 0)
//	POP 4 - até 5 sugestões do nº do processo + caixas manuais do operador.
const VersaoPlano = 2

var TitulosPOP = map[int]string{
	1: "POP 1 — Caixas vizinhas (incremento/decremento)",
	2: "POP 2 — Permutação dos dígitos da caixa",
	3: "POP 3 — Variação ±1 por dígito",
	4: "POP 4 — Personalizadas e correlatas ao processo",
}

// Títulos dos planos antigos (versão 1, migrados do Firestore).
var TitulosV1 = map[int]string{1: "Caixas vizinhas", 2: "Correlatas ao nº da caixa", 3: "Correlatas ao nº do processo"}

type ItemPlano struct {
	Caixa  int
	Motivo string
	Manual bool
}

type Plano map[int][]ItemPlano

// LimiteGAS: faixa de caixas do sistema antigo (planos idênticos ao GAS nos testes de paridade).
const LimiteGAS = 12500

func caixaValidaBusca(c int) bool { return c >= 1 && c <= LimiteGAS }

// Existe diz se uma caixa pode entrar num plano. Em produção vem do cadastro de caixas (CaixasExistentes);
// nil = faixa do GAS (1..12500).
type Existe func(int) bool

func (e Existe) ok(c int) bool {
	if e == nil {
		return caixaValidaBusca(c)
	}
	return c >= 1 && e(c)
}

// PermutacoesDigitos: permutações únicas (como número), sem a própria caixa, válidas, em ordem crescente.
func PermutacoesDigitos(n int) []int { return Existe(nil).Permutacoes(n) }

// Permutacoes: PermutacoesDigitos limitada às caixas existentes.
func (e Existe) Permutacoes(n int) []int {
	digitos := []byte(strconv.Itoa(n))
	vistos := map[int]bool{}
	var gerar func(restantes []byte, atual string)
	gerar = func(restantes []byte, atual string) {
		if len(restantes) == 0 {
			v, _ := strconv.Atoi(atual)
			vistos[v] = true
			return
		}
		usados := map[byte]bool{}
		for i, d := range restantes {
			if usados[d] {
				continue
			}
			usados[d] = true
			resto := append(append([]byte{}, restantes[:i]...), restantes[i+1:]...)
			gerar(resto, atual+string(d))
		}
	}
	gerar(digitos, "")
	var out []int
	for v := range vistos {
		if v != n && e.ok(v) {
			out = append(out, v)
		}
	}
	sort.Ints(out)
	return out
}

// VariacoesDigitos: ±1 em cada dígito, sem "dar a volta" (0-1 e 9+1 não existem).
func VariacoesDigitos(n int) []ItemPlano { return Existe(nil).Variacoes(n) }

// Variacoes: VariacoesDigitos limitada às caixas existentes.
func (e Existe) Variacoes(n int) []ItemPlano {
	s := strconv.Itoa(n)
	vistos := map[int]bool{}
	var out []ItemPlano
	for i := 0; i < len(s); i++ {
		for _, delta := range []int{-1, 1} {
			d := int(s[i]-'0') + delta
			if d < 0 || d > 9 {
				continue
			}
			v, _ := strconv.Atoi(s[:i] + strconv.Itoa(d) + s[i+1:])
			if v == n || !e.ok(v) || vistos[v] {
				continue
			}
			vistos[v] = true
			sinal := "+1"
			if delta < 0 {
				sinal = "−1"
			}
			out = append(out, ItemPlano{Caixa: v, Motivo: fmt.Sprintf("dígito %dº %s", i+1, sinal)})
		}
	}
	return out
}

// CandidatasDoProcesso: nº inteiro (até 5 díg.), finais (5..2) e iniciais (4..2). Ordem = prioridade.
func CandidatasDoProcesso(numero string) []ItemPlano { return Existe(nil).Candidatas(numero) }

// Candidatas: CandidatasDoProcesso limitada às caixas existentes.
func (e Existe) Candidatas(numero string) []ItemPlano {
	var sb strings.Builder
	for _, r := range comum.Norm(numero) {
		if r >= '0' && r <= '9' {
			sb.WriteRune(r)
		}
	}
	s := sb.String()
	var out []ItemPlano
	add := func(txt, motivo string) {
		if v, err := strconv.Atoi(txt); err == nil && e.ok(v) {
			out = append(out, ItemPlano{Caixa: v, Motivo: motivo})
		}
	}
	if s == "" {
		return out
	}
	if len(s) <= 5 {
		add(s, "nº do processo")
	}
	for _, k := range []int{5, 4, 3, 2} {
		if len(s) > k {
			add(s[len(s)-k:], fmt.Sprintf("final do nº do processo (%d díg.)", k))
		}
	}
	for _, k := range []int{4, 3, 2} {
		if len(s) > k {
			add(s[:k], fmt.Sprintf("início do nº do processo (%d díg.)", k))
		}
	}
	return out
}

// CaixasUnicas: conjunto de todas as caixas do plano.
func (p Plano) CaixasUnicas() map[int]bool {
	m := map[int]bool{}
	for e := 1; e <= 4; e++ {
		for _, c := range p[e] {
			m[c.Caixa] = true
		}
	}
	return m
}

func (p Plano) Total() int { return len(p.CaixasUnicas()) }

// EtapaDaCaixa: primeiro POP em que a caixa aparece (0 = fora do plano).
func (p Plano) EtapaDaCaixa(caixa int) int {
	for e := 1; e <= 4; e++ {
		for _, c := range p[e] {
			if c.Caixa == caixa {
				return e
			}
		}
	}
	return 0
}

// GerarPlano monta o plano completo (porta fiel do gerarPlano_ do GAS), na faixa do GAS.
func GerarPlano(origem, raio int, numero string, manuais []ItemPlano) Plano {
	return Existe(nil).Plano(origem, raio, numero, manuais)
}

// Plano: GerarPlano considerando só as caixas existentes (cadastro de caixas).
func (e Existe) Plano(origem, raio int, numero string, manuais []ItemPlano) Plano {
	p := Plano{1: {}, 2: {}, 3: {}, 4: {}}
	ok := func(c int) bool { return e.ok(c) && c != origem }
	if origem == 0 {
		for i := 1; i <= 2*raio; i++ {
			if ok(i) {
				p[1] = append(p[1], ItemPlano{Caixa: i, Motivo: fmt.Sprintf("sequencial +%d", i)})
			}
		}
	} else {
		for i := 1; i <= raio; i++ {
			if ok(origem - i) {
				p[1] = append(p[1], ItemPlano{Caixa: origem - i, Motivo: fmt.Sprintf("-%d", i)})
			}
			if ok(origem + i) {
				p[1] = append(p[1], ItemPlano{Caixa: origem + i, Motivo: fmt.Sprintf("+%d", i)})
			}
		}
		for _, v := range e.Permutacoes(origem) {
			p[2] = append(p[2], ItemPlano{Caixa: v, Motivo: "permutação dos dígitos"})
		}
		ja := map[int]bool{}
		for _, c := range append(append([]ItemPlano{}, p[1]...), p[2]...) {
			ja[c.Caixa] = true
		}
		for _, c := range e.Variacoes(origem) {
			if !ja[c.Caixa] && len(p[3]) < comum.Pop3Max {
				p[3] = append(p[3], c)
			}
		}
	}
	todas := p.CaixasUnicas()
	todas[origem] = true
	for _, c := range e.Candidatas(numero) {
		if len(p[4]) >= comum.Pop4Sugestoes || todas[c.Caixa] {
			continue
		}
		todas[c.Caixa] = true
		p[4] = append(p[4], c)
	}
	for _, c := range manuais {
		if todas[c.Caixa] {
			continue
		}
		todas[c.Caixa] = true
		c.Manual = true
		p[4] = append(p[4], c)
	}
	return p
}

// RaioValido: 1..50 (padrão 5).
func RaioValido(v string) int {
	n, err := strconv.Atoi(strings.TrimSpace(v))
	if err != nil || n == 0 {
		n = comum.RaioPadrao
	}
	return min(comum.RaioMax, max(1, n))
}
