// Package seguranca é o Model da proteção de entrada: captcha (local ou reCAPTCHA) e o "token de portão"
// que comprova que o visitante passou pelo captcha antes de ver a lista de usuários ou tentar o login.
package seguranca

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"math/big"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"scoaci/internal/model/erros"
	"scoaci/internal/platform/database"
)

const (
	ValidadePortao  = 2 * time.Hour
	ValidadeDesafio = 5 * time.Minute
	alfabeto        = "ABCDEFGHJKMNPQRSTUVWXYZ23456789" // sem 0/O, 1/I/L
	tamanhoDesafio  = 5
)

var b64 = base64.RawURLEncoding

// Assinador produz e confere tokens HMAC-SHA256 (sem estado no servidor; funciona com várias instâncias).
type Assinador struct{ chave []byte }

func NovoAssinador(chave []byte) (*Assinador, error) {
	if len(chave) < 32 {
		return nil, errors.New("segredo da aplicação deve ter ao menos 32 bytes")
	}
	return &Assinador{chave: append([]byte(nil), chave...)}, nil
}

func (a *Assinador) mac(partes ...[]byte) []byte {
	h := hmac.New(sha256.New, a.chave)
	for _, p := range partes {
		h.Write(p)
		h.Write([]byte{0})
	}
	return h.Sum(nil)
}

func nonce() []byte { b := make([]byte, 12); _, _ = rand.Read(b); return b }

func cabecalho(exp time.Time, n []byte) []byte {
	b := binary.BigEndian.AppendUint64(nil, uint64(exp.Unix()))
	return append(b, n...)
}

// ----------------------------------------------------------------- Portão

// EmitirPortao: token que libera a tela de login por ValidadePortao.
func (a *Assinador) EmitirPortao(agora time.Time) (string, time.Time) {
	exp := agora.Add(ValidadePortao)
	c := cabecalho(exp, nonce())
	return b64.EncodeToString(c) + "." + b64.EncodeToString(a.mac([]byte("portao"), c)), exp
}

func (a *Assinador) PortaoValido(token string, agora time.Time) bool {
	p1, p2, ok := strings.Cut(token, ".")
	if !ok {
		return false
	}
	c, err1 := b64.DecodeString(p1)
	m, err2 := b64.DecodeString(p2)
	if err1 != nil || err2 != nil || len(c) != 20 {
		return false
	}
	if !hmac.Equal(m, a.mac([]byte("portao"), c)) {
		return false
	}
	return agora.Unix() < int64(binary.BigEndian.Uint64(c[:8]))
}

// ----------------------------------------------------------------- Captcha

// Verificador é o contrato de um provedor de captcha.
type Verificador interface {
	Provedor() string
	// Verificar confere a resposta. id = desafio (local) ou vazio (reCAPTCHA).
	Verificar(ctx context.Context, id, resposta, ip string) error
}

var ErrCaptcha = erros.Novo(erros.DadosInvalidos, "Verificação incorreta ou expirada. Tente novamente.")

// Local: desafio de texto renderizado como imagem (SVG) pelo servidor; nada fica guardado além dos IDs já usados.
type Local struct {
	a       *Assinador
	agora   func() time.Time
	gerador func() string // substituível em testes
	mu      sync.Mutex
	usados  map[string]time.Time
	// Banco: quando definido, o anti-replay é guardado no banco e vale para todas as instâncias (auditoria S5).
	// Sem banco (testes de unidade), fica em memória.
	Banco database.Executor
}

func NovoLocal(a *Assinador, agora func() time.Time) *Local {
	return &Local{a: a, agora: agora, gerador: textoAleatorio, usados: map[string]time.Time{}}
}

// FixarResposta torna o desafio previsível. SOMENTE testes automatizados (bloqueado em produção pela config).
func (l *Local) FixarResposta(r string) { l.gerador = func() string { return strings.ToUpper(r) } }

func textoAleatorio() string {
	var sb strings.Builder
	for i := 0; i < tamanhoDesafio; i++ {
		n, _ := rand.Int(rand.Reader, big.NewInt(int64(len(alfabeto))))
		sb.WriteByte(alfabeto[n.Int64()])
	}
	return sb.String()
}

// NovoDesafio devolve (id, texto). O texto vai para a View (SVG); o id carrega o HMAC da resposta.
func (l *Local) NovoDesafio() (string, string) {
	texto := l.gerador()
	c := cabecalho(l.agora().Add(ValidadeDesafio), nonce())
	return b64.EncodeToString(c) + "." + b64.EncodeToString(l.a.mac([]byte("captcha"), c, []byte(texto))), texto
}

func (l *Local) Provedor() string { return "local" }

func (l *Local) Verificar(ctx context.Context, id, resposta, _ string) error {
	p1, p2, ok := strings.Cut(id, ".")
	c, err1 := b64.DecodeString(p1)
	m, err2 := b64.DecodeString(p2)
	if !ok || err1 != nil || err2 != nil || len(c) != 20 {
		return ErrCaptcha
	}
	agora := l.agora()
	if agora.Unix() >= int64(binary.BigEndian.Uint64(c[:8])) {
		return ErrCaptcha
	}
	normal := strings.ToUpper(strings.Join(strings.Fields(resposta), ""))
	if !hmac.Equal(m, l.a.mac([]byte("captcha"), c, []byte(normal))) {
		return ErrCaptcha
	}
	if l.Banco != nil {
		r, err := l.Banco.ExecContext(ctx, `INSERT INTO captcha_usados (id, expira_em) VALUES ($1, $2) ON CONFLICT (id) DO NOTHING`,
			p1, agora.Add(ValidadeDesafio))
		if err != nil {
			return err
		}
		if n, _ := r.RowsAffected(); n == 0 { // anti-replay: cada desafio vale uma vez
			return ErrCaptcha
		}
		return nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	for k, exp := range l.usados { // limpeza preguiçosa
		if agora.After(exp) {
			delete(l.usados, k)
		}
	}
	if _, ja := l.usados[p1]; ja { // anti-replay: cada desafio vale uma vez
		return ErrCaptcha
	}
	l.usados[p1] = agora.Add(ValidadeDesafio)
	return nil
}

// ReCaptcha: Google reCAPTCHA (v2 caixa de seleção). Chaves no console do Google (conta da Prefeitura).
type ReCaptcha struct {
	SiteKey  string
	Segredo  string
	Cliente  *http.Client
	Endereco string // padrão: https://www.google.com/recaptcha/api/siteverify
}

func (r *ReCaptcha) Provedor() string { return "recaptcha" }

func (r *ReCaptcha) Verificar(ctx context.Context, _, resposta, ip string) error {
	if strings.TrimSpace(resposta) == "" {
		return ErrCaptcha
	}
	end := r.Endereco
	if end == "" {
		end = "https://www.google.com/recaptcha/api/siteverify"
	}
	form := url.Values{"secret": {r.Segredo}, "response": {resposta}}
	if ip != "" {
		form.Set("remoteip", ip)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, end, strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	cli := r.Cliente
	if cli == nil {
		cli = &http.Client{Timeout: 8 * time.Second}
	}
	resp, err := cli.Do(req)
	if err != nil {
		return erros.Novo(erros.Ocupado, "Não foi possível validar o captcha agora. Tente novamente.")
	}
	defer resp.Body.Close()
	var out struct {
		Success bool `json:"success"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil || !out.Success {
		return ErrCaptcha
	}
	return nil
}

// LimparCaptchasUsados apaga os desafios de captcha vencidos (cron de limpeza).
func LimparCaptchasUsados(ctx context.Context, ex database.Executor) (int64, error) {
	r, err := ex.ExecContext(ctx, `DELETE FROM captcha_usados WHERE expira_em <= now()`)
	if err != nil {
		return 0, err
	}
	return r.RowsAffected()
}
