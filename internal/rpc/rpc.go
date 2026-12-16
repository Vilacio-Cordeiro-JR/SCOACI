// Package rpc é a CAMADA DE COMPATIBILIDADE com o front do Apps Script (roteamento dos Controllers).
//
// O front chama o servidor assim:  google.script.run.withSuccessHandler(..)[funcao](...args)
// O ScriptTransporte converte em:  POST /api/rpc/{funcao}  {"args":[...]}
//
// Funções públicas: login, sessaoAtual, logout, listarNomesLogin.
// Função "api": args = [token, rota, dados] -> tabela de rotas ("os.atender", "perdidos.listar"...), como o api() do Code.js.
package rpc

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync"

	"scoaci/internal/model/erros"
	"scoaci/internal/platform/httpx"
)

// Sessao é o usuário autenticado (resolvido no servidor, nunca vindo do cliente).
type Sessao struct {
	UsuarioID  int64
	Nome       string
	Cargo      string
	Admin      bool
	Peso       int
	Token      string // token real da sessão (do cookie HttpOnly); nunca vai para o front
	TrocaSenha bool   // sessão restrita: só a troca de senha é liberada (auditoria S2)
}

// MarcadorCookie é o que o front guarda e envia no lugar do token (auditoria S9): o token de verdade só
// existe no cookie HttpOnly, fora do alcance do JavaScript. Token vazio também significa "use o cookie".
const MarcadorCookie = "cookie"

// TrocaSenhaPendente é o código devolvido a uma sessão restrita que tenta outra rota.
const TrocaSenhaPendente = "TROCA_SENHA"

// TokenDa resolve o token de uma chamada: o argumento, se for um token de verdade (clientes antigos),
// ou o cookie de sessão, se o argumento for vazio ou o marcador.
func TokenDa(r *http.Request, arg, nomeCookie string) string {
	if arg = strings.TrimSpace(arg); arg != "" && arg != MarcadorCookie {
		return arg
	}
	if ck, err := r.Cookie(nomeCookie); err == nil {
		return ck.Value
	}
	return ""
}

// Chamada carrega tudo que um controller precisa de uma requisição.
type Chamada struct {
	W      http.ResponseWriter
	R      *http.Request
	Args   []json.RawMessage // funções públicas: argumentos posicionais
	Dados  json.RawMessage   // rotas da api(): o objeto "dados"
	Sessao *Sessao           // rotas da api(): sempre preenchida
}

func (c *Chamada) Ctx() context.Context { return c.R.Context() }

// Decodificar lê c.Dados no destino (objeto JSON do front).
func (c *Chamada) Decodificar(v any) error {
	if len(c.Dados) == 0 || string(c.Dados) == "null" {
		return nil
	}
	if err := json.Unmarshal(c.Dados, v); err != nil {
		return erros.Novo(erros.DadosInvalidos, "Dados inválidos.")
	}
	return nil
}

// Resultado vira { ok:true, data, message }.
type Resultado struct {
	Dados    any
	Mensagem string
}

type Handler func(c *Chamada) (Resultado, error)

type Rota struct {
	Fn      Handler
	SoAdmin bool
	// NaTrocaDeSenha: rota liberada mesmo para a sessão restrita à troca de senha.
	NaTrocaDeSenha bool
}

// ValidadorSessao resolve o token em sessão. (nil, nil) = token inválido/expirado.
type ValidadorSessao func(ctx context.Context, token string) (*Sessao, error)

type Servidor struct {
	mu        sync.RWMutex
	publicas  map[string]Handler
	rotas     map[string]Rota
	validador ValidadorSessao
	// NomeCookie: cookie de onde vem o token quando o front manda o marcador (definido pelo controller).
	NomeCookie string
}

func NovoServidor() *Servidor {
	return &Servidor{publicas: map[string]Handler{}, rotas: map[string]Rota{}}
}

func (s *Servidor) RegistrarPublica(nome string, fn Handler) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if nome == "api" {
		panic("rpc: 'api' é reservado ao despachante de rotas")
	}
	if _, existe := s.publicas[nome]; existe {
		panic("rpc: função pública duplicada: " + nome)
	}
	s.publicas[nome] = fn
}

func (s *Servidor) RegistrarRota(nome string, r Rota) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, existe := s.rotas[nome]; existe {
		panic("rpc: rota duplicada: " + nome)
	}
	s.rotas[nome] = r
}

func (s *Servidor) DefinirValidador(v ValidadorSessao) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.validador = v
}

// Rotas e Publicas listam o que está registrado (testes de paridade com o GAS).
func (s *Servidor) Rotas() []string    { return s.chaves(true) }
func (s *Servidor) Publicas() []string { return s.chaves(false) }

func (s *Servidor) chaves(rotas bool) []string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []string
	if rotas {
		for k := range s.rotas {
			out = append(out, k)
		}
	} else {
		for k := range s.publicas {
			out = append(out, k)
		}
	}
	slices.Sort(out)
	return out
}

// SoAdmin informa se a rota é restrita (teste de segurança).
func (s *Servidor) SoAdmin(rota string) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.rotas[rota].SoAdmin
}

func (s *Servidor) Registrar(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/rpc/{funcao}", s.servir)
}

type corpo struct {
	Args []json.RawMessage `json:"args"`
}

func (s *Servidor) servir(w http.ResponseWriter, r *http.Request) {
	var c corpo
	if err := json.NewDecoder(r.Body).Decode(&c); err != nil && !errors.Is(err, io.EOF) {
		httpx.EscreverJSON(w, http.StatusOK, httpx.Falha(erros.DadosInvalidos, "Requisição malformada."))
		return
	}
	ch := &Chamada{W: w, R: r, Args: c.Args}
	res, err := s.executar(ch, r.PathValue("funcao"))
	if err != nil {
		httpx.EscreverJSON(w, http.StatusOK, httpx.DeErro(r, err))
		return
	}
	httpx.EscreverJSON(w, http.StatusOK, httpx.Sucesso(res.Dados, res.Mensagem))
}

func (s *Servidor) executar(c *Chamada, funcao string) (Resultado, error) {
	if funcao == "api" {
		return s.despachar(c)
	}
	s.mu.RLock()
	fn, ok := s.publicas[funcao]
	s.mu.RUnlock()
	if !ok {
		return Resultado{}, erros.Novo(erros.RotaInvalida, "Operação desconhecida: "+funcao)
	}
	return fn(c)
}

// despachar replica api(token, rota, args) do Code.js: valida sessão, perfil e chama a rota.
func (s *Servidor) despachar(c *Chamada) (Resultado, error) {
	var token, nomeRota string
	if len(c.Args) < 2 || json.Unmarshal(c.Args[0], &token) != nil || json.Unmarshal(c.Args[1], &nomeRota) != nil {
		return Resultado{}, erros.Novo(erros.DadosInvalidos, "Chamada à API malformada.")
	}
	if len(c.Args) > 2 {
		c.Dados = c.Args[2]
	}
	s.mu.RLock()
	rota, ok := s.rotas[nomeRota]
	validador := s.validador
	s.mu.RUnlock()
	if !ok {
		return Resultado{}, erros.Novo(erros.RotaInvalida, "Operação desconhecida: "+nomeRota)
	}
	token = TokenDa(c.R, token, s.NomeCookie)
	if validador != nil && token != "" {
		sessao, err := validador(c.Ctx(), token)
		if err != nil {
			return Resultado{}, err
		}
		c.Sessao = sessao
	}
	if c.Sessao == nil {
		return Resultado{}, erros.Novo(erros.SessaoExpirada, "Sua sessão expirou.")
	}
	c.Sessao.Token = token
	if c.Sessao.TrocaSenha && !rota.NaTrocaDeSenha {
		return Resultado{}, erros.Novo(TrocaSenhaPendente, "Troque a sua senha para continuar.")
	}
	if rota.SoAdmin && !c.Sessao.Admin {
		return Resultado{}, erros.Novo(erros.SemPermissao, "Acesso restrito a administradores.")
	}
	return rota.Fn(c)
}

// Arg decodifica o argumento posicional i (ausente = valor zero).
func Arg[T any](args []json.RawMessage, i int) (T, error) {
	var v T
	if i >= len(args) || len(args[i]) == 0 || string(args[i]) == "null" {
		return v, nil
	}
	if err := json.Unmarshal(args[i], &v); err != nil {
		return v, erros.Novo(erros.DadosInvalidos, "Parâmetro inválido.")
	}
	return v, nil
}
