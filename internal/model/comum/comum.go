// Package comum reúne regras puras compartilhadas pelos models: validações, datas no fuso de Bertioga e relógio.
// Mesmas regras do Utils.js do Apps Script.
package comum

import (
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata"

	"scoaci/internal/model/erros"
)

const (
	MaxCaixa      = 999999 // limite do campo (6 dígitos); a existência da caixa é validada no banco (tabela caixas)
	RaioPadrao    = 5
	RaioMax       = 50
	LimiteLista   = 500
	Pop3Max       = 10
	Pop4Sugestoes = 5
)

// Fuso oficial do sistema.
var Fuso = func() *time.Location {
	l, err := time.LoadLocation("America/Sao_Paulo")
	if err != nil {
		panic(err)
	}
	return l
}()

// Agora é substituível nos testes (relógio controlado).
var Agora = time.Now

var reDigitos = regexp.MustCompile(`^\d+$`)

// Norm remove espaços e zeros à esquerda ("00123" -> "123"), como o norm_ do GAS.
func Norm(v string) string {
	s := strings.TrimSpace(v)
	t := strings.TrimLeft(s, "0")
	if t == "" && s != "" {
		return "0"
	}
	return t
}

// Processo valida número/ano. Número só dígitos; ano de 1900 até o ano seguinte ao atual.
func Processo(numero any, ano any) (int64, int, error) {
	n := Norm(Texto(numero))
	if !reDigitos.MatchString(n) {
		return 0, 0, erros.Novof(erros.DadosInvalidos, "Número de processo inválido: \"%s\".", n)
	}
	num, err := strconv.ParseInt(n, 10, 64)
	if err != nil || num <= 0 {
		return 0, 0, erros.Novof(erros.DadosInvalidos, "Número de processo inválido: \"%s\".", n)
	}
	a, err := strconv.Atoi(strings.TrimSpace(Texto(ano)))
	if err != nil || a < 1900 || a > Agora().In(Fuso).Year()+1 {
		return 0, 0, erros.Novof(erros.DadosInvalidos, "Ano de processo inválido: \"%s\".", Texto(ano))
	}
	return num, a, nil
}

// Caixa valida 0..MaxCaixa (0 = caixa sequencial). Aceita "12" e 12.0 (JSON), recusa número quebrado
// como "12.7" em vez de truncar em silêncio (auditoria S6).
func Caixa(v any) (int, error) {
	s := strings.TrimSpace(Texto(v))
	n, err := strconv.Atoi(s)
	if err != nil {
		if f, e2 := strconv.ParseFloat(s, 64); e2 == nil && f == math.Trunc(f) && math.Abs(f) <= MaxCaixa {
			n, err = int(f), nil
		}
	}
	if err != nil || n < 0 || n > MaxCaixa {
		return 0, erros.Novof(erros.DadosInvalidos, "Caixa inválida: \"%s\" (0 a %d).", s, MaxCaixa)
	}
	return n, nil
}

// CaixaOuNula: vazio -> nil; senão valida (preserva a caixa 0).
func CaixaOuNula(v any) (*int, error) {
	if !TemValor(v) {
		return nil, nil
	}
	c, err := Caixa(v)
	if err != nil {
		return nil, err
	}
	return &c, nil
}

// CaixaTolerante converte sem erro (registros antigos/TXT): inválida -> nil.
func CaixaTolerante(v string) *int {
	n, err := strconv.Atoi(strings.TrimSpace(v))
	if err != nil || n < 0 || n > MaxCaixa {
		return nil
	}
	return &n
}

func TemValor(v any) bool { return v != nil && strings.TrimSpace(Texto(v)) != "" }

// Texto converte valores vindos do JSON (string, número, bool) para texto.
func Texto(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	case int:
		return strconv.Itoa(x)
	case int64:
		return strconv.FormatInt(x, 10)
	case bool:
		return strconv.FormatBool(x)
	}
	return ""
}

// DataLocal lê "yyyy-MM-ddTHH:mm" (input datetime-local) no fuso do sistema.
func DataLocal(v string) (time.Time, error) {
	s := strings.TrimSpace(v)
	if len(s) > 16 {
		s = s[:16]
	}
	t, err := time.ParseInLocation("2006-01-02T15:04", s, Fuso)
	if err != nil {
		return time.Time{}, erros.Novo(erros.DadosInvalidos, "Data/hora inválida.")
	}
	return t, nil
}

// FmtTs = dd/MM/yyyy HH:mm ; FmtDia = dd/MM/yyyy ; ChaveDia = yyyyMMdd (todos no fuso do sistema).
func FmtTs(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.In(Fuso).Format("02/01/2006 15:04")
}
func FmtDia(t time.Time) string { return t.In(Fuso).Format("02/01/2006") }
func ChaveDia(t time.Time) int {
	n, _ := strconv.Atoi(t.In(Fuso).Format("20060102"))
	return n
}

// ISO como o toISOString do JS (UTC, milissegundos) ou "" para zero.
func ISO(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format("2006-01-02T15:04:05.000Z")
}

// TextoObrigatorio: aparado, não vazio e até max caracteres.
func TextoObrigatorio(v any, rotulo string, max int) (string, error) {
	t := strings.TrimSpace(Texto(v))
	if t == "" {
		return "", erros.Novof(erros.DadosInvalidos, "%s é obrigatório.", rotulo)
	}
	if len([]rune(t)) > max {
		return "", erros.Novof(erros.DadosInvalidos, "%s excede %d caracteres.", rotulo, max)
	}
	return t, nil
}

// NomeSeguro bloqueia injeção de fórmula em planilhas exportadas (=, +, -, @ no início).
func NomeSeguro(s string) bool { return s != "" && !strings.ContainsAny(s[:1], "=+-@") }

var reProcessoTexto = regexp.MustCompile(`^(\d+)\s*[-/.\s]\s*(\d{2,4})$`)

// ProcessoTexto interpreta "1234/2020", "1234 20", "1234-2020" (ano com 2 dígitos: >50 → 19xx, senão 20xx),
// igual ao parseProcessoEAno do front.
func ProcessoTexto(s string) (int64, int, error) {
	m := reProcessoTexto.FindStringSubmatch(strings.TrimSpace(s))
	if m == nil {
		return 0, 0, erros.Novo(erros.DadosInvalidos, "Formato inválido. Digite no padrão NÚMERO/ANO (ex: 8214/2022).")
	}
	ano := m[2]
	if len(ano) == 2 {
		if v, _ := strconv.Atoi(ano); v > 50 {
			ano = "19" + ano
		} else {
			ano = "20" + ano
		}
	}
	return Processo(m[1], ano)
}
