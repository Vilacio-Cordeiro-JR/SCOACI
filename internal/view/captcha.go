// Package view é a camada View do servidor: transforma Models em exatamente o formato JSON que o front
// do Apps Script espera (presenters) e renderiza as páginas/imagens servidas pelo back-end.
package view

import (
	"crypto/rand"
	"fmt"
	"html"
	"math/big"
	"strings"
)

func aleatorio(max int) int {
	n, _ := rand.Int(rand.Reader, big.NewInt(int64(max)))
	return int(n.Int64())
}

// CaptchaSVG desenha o texto do desafio com rotação, deslocamento e ruído (dificulta OCR simples).
// Cores neutras que funcionam no tema escuro do SCOACI.
func CaptchaSVG(texto string) string {
	var sb strings.Builder
	sb.WriteString(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 220 70" width="220" height="70" role="img" aria-label="Código de verificação">`)
	sb.WriteString(`<rect width="220" height="70" rx="8" fill="#0f1e3a"/>`)
	for i := 0; i < 7; i++ { // linhas de ruído
		fmt.Fprintf(&sb, `<path d="M%d %d Q %d %d %d %d" stroke="#%s" stroke-width="%d" fill="none" opacity=".55"/>`,
			aleatorio(40), 10+aleatorio(50), 60+aleatorio(100), aleatorio(70), 180+aleatorio(40), 10+aleatorio(50),
			[]string{"5eead4", "d4af37", "94a3b8"}[aleatorio(3)], 1+aleatorio(2))
	}
	for i := 0; i < 40; i++ {
		fmt.Fprintf(&sb, `<circle cx="%d" cy="%d" r="1" fill="#94a3b8" opacity=".5"/>`, aleatorio(220), aleatorio(70))
	}
	for i, r := range texto {
		x := 22 + i*38 + aleatorio(8)
		y := 46 + aleatorio(12) - 6
		fmt.Fprintf(&sb, `<text x="%d" y="%d" font-family="monospace" font-size="%d" font-weight="700" fill="#%s" transform="rotate(%d %d %d)">%s</text>`,
			x, y, 30+aleatorio(8), []string{"f8fafc", "5eead4", "fcd34d"}[aleatorio(3)], aleatorio(50)-25, x, y, html.EscapeString(string(r)))
	}
	sb.WriteString(`</svg>`)
	return sb.String()
}
