// Package webpush envia notificações Web Push (RFC 8030) com VAPID (RFC 8292) e criptografia
// aes128gcm (RFC 8291 / RFC 8188). Só biblioteca padrão. Não conhece o banco: recebe a chave e as inscrições.
package webpush

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

var b64 = base64.RawURLEncoding

// Inscricao é o que o navegador devolve em PushSubscription.toJSON().
type Inscricao struct {
	Endpoint string
	P256dh   string // chave pública do navegador (base64url, 65 bytes)
	Auth     string // segredo de autenticação (base64url, 16 bytes)
}

// Remetente guarda o par de chaves VAPID do servidor.
type Remetente struct {
	priv    *ecdh.PrivateKey
	assin   *ecdsa.PrivateKey
	Assunto string // "mailto:..." ou URL do site (exigido por alguns serviços)
	Cliente *http.Client
}

// NovoRemetente cria o remetente a partir de 32 bytes (escalar P-256) guardados no banco.
func NovoRemetente(semente []byte, assunto string) (*Remetente, error) {
	priv, err := ecdh.P256().NewPrivateKey(semente)
	if err != nil {
		return nil, fmt.Errorf("chave VAPID inválida: %w", err)
	}
	pub := priv.PublicKey().Bytes()
	c := elliptic.P256()
	assin := &ecdsa.PrivateKey{
		PublicKey: ecdsa.PublicKey{Curve: c, X: new(big.Int).SetBytes(pub[1:33]), Y: new(big.Int).SetBytes(pub[33:65])},
		D:         new(big.Int).SetBytes(semente),
	}
	if assunto == "" {
		assunto = "mailto:scoaci@bertioga.sp.gov.br"
	}
	return &Remetente{priv: priv, assin: assin, Assunto: assunto, Cliente: &http.Client{Timeout: 8 * time.Second}}, nil
}

// ChavePublica é a applicationServerKey que o navegador usa em pushManager.subscribe (base64url).
func (r *Remetente) ChavePublica() string { return b64.EncodeToString(r.priv.PublicKey().Bytes()) }

// Hosts dos serviços de push dos navegadores. O endpoint vem do usuário: só aceitamos estes (evita SSRF).
var hostsPermitidos = []string{
	"fcm.googleapis.com", "android.googleapis.com", // Chrome, Edge (Android), Opera, Samsung
	".push.services.mozilla.com",                  // Firefox
	".notify.windows.com",                         // Edge (Windows)
	"web.push.apple.com", ".push.apple.com",       // Safari / iPhone (app na tela de início)
}

// ValidarEndpoint confere se o endpoint é https e de um serviço de push conhecido.
func ValidarEndpoint(endpoint string) error {
	u, err := url.Parse(endpoint)
	if err != nil || u.Scheme != "https" || u.Host == "" || len(endpoint) > 1000 || u.User != nil || u.Port() != "" {
		return errors.New("endpoint inválido")
	}
	h := strings.ToLower(u.Hostname())
	for _, p := range hostsPermitidos {
		if h == p || (strings.HasPrefix(p, ".") && strings.HasSuffix(h, p)) {
			return nil
		}
	}
	return errors.New("serviço de push não reconhecido")
}

// ValidarChaves confere o formato das chaves do navegador.
func ValidarChaves(p256dh, auth string) error {
	pub, err := b64.DecodeString(strings.TrimRight(p256dh, "="))
	if err != nil || len(pub) != 65 {
		return errors.New("chave p256dh inválida")
	}
	if _, err := ecdh.P256().NewPublicKey(pub); err != nil {
		return errors.New("chave p256dh inválida")
	}
	a, err := b64.DecodeString(strings.TrimRight(auth, "="))
	if err != nil || len(a) != 16 {
		return errors.New("chave auth inválida")
	}
	return nil
}

// Resultado de um envio. Expirada = o navegador cancelou a inscrição (404/410): apagar do banco.
type Resultado struct {
	Status   int
	Expirada bool
	Err      error
}

// Enviar cifra a mensagem e entrega no serviço de push. urgente = Urgency: high.
func (r *Remetente) Enviar(ctx context.Context, ins Inscricao, mensagem []byte, ttl time.Duration, urgente bool) Resultado {
	if err := ValidarEndpoint(ins.Endpoint); err != nil {
		return Resultado{Err: err, Expirada: true}
	}
	return r.enviar(ctx, ins, mensagem, ttl, urgente)
}

func (r *Remetente) enviar(ctx context.Context, ins Inscricao, mensagem []byte, ttl time.Duration, urgente bool) Resultado {
	corpo, err := Cifrar(ins, mensagem)
	if err != nil {
		return Resultado{Err: err, Expirada: true}
	}
	jwt, err := r.vapid(ins.Endpoint)
	if err != nil {
		return Resultado{Err: err}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, ins.Endpoint, bytes.NewReader(corpo))
	if err != nil {
		return Resultado{Err: err}
	}
	req.Header.Set("Content-Encoding", "aes128gcm")
	req.Header.Set("Content-Type", "application/octet-stream")
	req.Header.Set("TTL", strconv.Itoa(int(ttl.Seconds())))
	if urgente {
		req.Header.Set("Urgency", "high")
	} else {
		req.Header.Set("Urgency", "normal")
	}
	req.Header.Set("Authorization", "vapid t="+jwt+", k="+r.ChavePublica())
	resp, err := r.Cliente.Do(req)
	if err != nil {
		return Resultado{Err: err}
	}
	resp.Body.Close()
	res := Resultado{Status: resp.StatusCode}
	switch {
	case resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusGone:
		res.Expirada = true
		res.Err = fmt.Errorf("inscrição expirada (%d)", resp.StatusCode)
	case resp.StatusCode >= 300:
		res.Err = fmt.Errorf("serviço de push respondeu %d", resp.StatusCode)
	}
	return res
}

// vapid gera o JWT ES256 com aud = origem do endpoint, válido por 12 h.
func (r *Remetente) vapid(endpoint string) (string, error) {
	u, err := url.Parse(endpoint)
	if err != nil {
		return "", err
	}
	cab := b64.EncodeToString([]byte(`{"typ":"JWT","alg":"ES256"}`))
	cl, _ := json.Marshal(map[string]any{"aud": u.Scheme + "://" + u.Host, "exp": time.Now().Add(12 * time.Hour).Unix(), "sub": r.Assunto})
	entrada := cab + "." + b64.EncodeToString(cl)
	h := sha256.Sum256([]byte(entrada))
	rr, ss, err := ecdsa.Sign(rand.Reader, r.assin, h[:])
	if err != nil {
		return "", err
	}
	sig := make([]byte, 64)
	rr.FillBytes(sig[:32])
	ss.FillBytes(sig[32:])
	return entrada + "." + b64.EncodeToString(sig), nil
}

// TamanhoRegistro do aes128gcm (um único registro; a mensagem é pequena).
const TamanhoRegistro = 4096

// Cifrar aplica RFC 8291 (chaves) + RFC 8188 (aes128gcm, registro único).
func Cifrar(ins Inscricao, mensagem []byte) ([]byte, error) {
	if len(mensagem) > TamanhoRegistro-16-1-86 {
		return nil, errors.New("mensagem grande demais para push")
	}
	uaPubB, err := b64.DecodeString(strings.TrimRight(ins.P256dh, "="))
	if err != nil {
		return nil, err
	}
	uaPub, err := ecdh.P256().NewPublicKey(uaPubB)
	if err != nil {
		return nil, err
	}
	auth, err := b64.DecodeString(strings.TrimRight(ins.Auth, "="))
	if err != nil || len(auth) != 16 {
		return nil, errors.New("auth inválido")
	}
	efemera, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	sal := make([]byte, 16)
	if _, err := rand.Read(sal); err != nil {
		return nil, err
	}
	asPub := efemera.PublicKey().Bytes()
	segredo, err := efemera.ECDH(uaPub)
	if err != nil {
		return nil, err
	}
	cek, nonce, err := derivar(segredo, auth, sal, uaPubB, asPub)
	if err != nil {
		return nil, err
	}
	bloco, err := aes.NewCipher(cek)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(bloco)
	if err != nil {
		return nil, err
	}
	claro := append(append([]byte{}, mensagem...), 0x02) // delimitador do último registro
	cab := make([]byte, 0, 16+4+1+len(asPub))
	cab = append(cab, sal...)
	cab = binary.BigEndian.AppendUint32(cab, TamanhoRegistro)
	cab = append(cab, byte(len(asPub)))
	cab = append(cab, asPub...)
	return gcm.Seal(cab, nonce, claro, nil), nil
}

// derivar: IKM = HKDF(auth, ecdh, "WebPush: info\0"||ua||as); CEK/NONCE = HKDF(sal, IKM, ...).
func derivar(segredo, auth, sal, uaPub, asPub []byte) (cek, nonce []byte, err error) {
	prkAuth, err := hkdf.Extract(sha256.New, segredo, auth)
	if err != nil {
		return nil, nil, err
	}
	info := append(append([]byte("WebPush: info\x00"), uaPub...), asPub...)
	ikm, err := hkdf.Expand(sha256.New, prkAuth, string(info), 32)
	if err != nil {
		return nil, nil, err
	}
	prk, err := hkdf.Extract(sha256.New, ikm, sal)
	if err != nil {
		return nil, nil, err
	}
	if cek, err = hkdf.Expand(sha256.New, prk, "Content-Encoding: aes128gcm\x00", 16); err != nil {
		return nil, nil, err
	}
	nonce, err = hkdf.Expand(sha256.New, prk, "Content-Encoding: nonce\x00", 12)
	return cek, nonce, err
}

// Decifrar é o lado do navegador (usado nos testes para provar que o envio é legível).
func Decifrar(uaPriv *ecdh.PrivateKey, auth, corpo []byte) ([]byte, error) {
	if len(corpo) < 21 {
		return nil, errors.New("corpo curto")
	}
	sal, idlen := corpo[:16], int(corpo[20])
	if len(corpo) < 21+idlen {
		return nil, errors.New("corpo curto")
	}
	asPubB := corpo[21 : 21+idlen]
	asPub, err := ecdh.P256().NewPublicKey(asPubB)
	if err != nil {
		return nil, err
	}
	segredo, err := uaPriv.ECDH(asPub)
	if err != nil {
		return nil, err
	}
	cek, nonce, err := derivar(segredo, auth, sal, uaPriv.PublicKey().Bytes(), asPubB)
	if err != nil {
		return nil, err
	}
	bloco, _ := aes.NewCipher(cek)
	gcm, _ := cipher.NewGCM(bloco)
	claro, err := gcm.Open(nil, nonce, corpo[21+idlen:], nil)
	if err != nil {
		return nil, err
	}
	if len(claro) == 0 || claro[len(claro)-1] != 0x02 {
		return nil, errors.New("delimitador ausente")
	}
	return claro[:len(claro)-1], nil
}

// VerificarVAPID confere a assinatura do JWT com a chave pública (testes).
func VerificarVAPID(jwt, chavePublica string) bool {
	p := strings.Split(jwt, ".")
	if len(p) != 3 {
		return false
	}
	pub, err := b64.DecodeString(chavePublica)
	if err != nil || len(pub) != 65 {
		return false
	}
	sig, err := b64.DecodeString(p[2])
	if err != nil || len(sig) != 64 {
		return false
	}
	k := &ecdsa.PublicKey{Curve: elliptic.P256(), X: new(big.Int).SetBytes(pub[1:33]), Y: new(big.Int).SetBytes(pub[33:65])}
	h := sha256.Sum256([]byte(p[0] + "." + p[1]))
	return ecdsa.Verify(k, h[:], new(big.Int).SetBytes(sig[:32]), new(big.Int).SetBytes(sig[32:]))
}
