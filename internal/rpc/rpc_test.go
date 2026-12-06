package rpc

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"scoaci/internal/model/erros"
	"scoaci/internal/platform/httpx"
)

func chamar(t *testing.T, s *Servidor, funcao, corpo string) httpx.Envelope {
	t.Helper()
	mux := http.NewServeMux()
	s.Registrar(mux)
	req := httptest.NewRequest(http.MethodPost, "/api/rpc/"+funcao, strings.NewReader(corpo))
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	var env httpx.Envelope
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatalf("resposta não é envelope: %s", rec.Body.String())
	}
	return env
}

func servidorTeste() *Servidor {
	s := NovoServidor()
	s.DefinirValidador(func(_ context.Context, token string) (*Sessao, error) {
		switch token {
		case "adm":
			return &Sessao{Nome: "Administrador", Cargo: "ADM", Admin: true}, nil
		case "op":
			return &Sessao{Nome: "Ana", Cargo: "Operador"}, nil
		}
		return nil, nil
	})
	s.RegistrarRota("eco", Rota{Fn: func(c *Chamada) (Resultado, error) {
		return Resultado{Dados: map[string]any{"quem": c.Sessao.Nome, "dados": c.Dados}, Mensagem: "ok"}, nil
	}})
	s.RegistrarRota("usuarios.excluir", Rota{SoAdmin: true, Fn: func(*Chamada) (Resultado, error) {
		return Resultado{Mensagem: "excluído"}, nil
	}})
	s.RegistrarRota("falha", Rota{Fn: func(*Chamada) (Resultado, error) {
		return Resultado{}, erros.Novo(erros.RegraNegocio, "Regra violada.")
	}})
	s.RegistrarPublica("listarNomesLogin", func(*Chamada) (Resultado, error) {
		return Resultado{Dados: []string{"Administrador", "Ana"}}, nil
	})
	return s
}

func TestFuncaoPublica(t *testing.T) {
	env := chamar(t, servidorTeste(), "listarNomesLogin", `{"args":[]}`)
	if !env.OK || env.Code != "OK" {
		t.Fatalf("esperava sucesso: %+v", env)
	}
}

func TestFuncaoDesconhecida(t *testing.T) {
	env := chamar(t, servidorTeste(), "naoExiste", `{"args":[]}`)
	if env.OK || env.Code != erros.RotaInvalida {
		t.Fatalf("esperava ROTA_INVALIDA: %+v", env)
	}
}

func TestApiSemSessao(t *testing.T) {
	env := chamar(t, servidorTeste(), "api", `{"args":["token-ruim","eco",{}]}`)
	if env.Code != erros.SessaoExpirada {
		t.Fatalf("esperava SESSAO_EXPIRADA: %+v", env)
	}
}

func TestApiRotaAdmin(t *testing.T) {
	s := servidorTeste()
	if env := chamar(t, s, "api", `{"args":["op","usuarios.excluir",{}]}`); env.Code != erros.SemPermissao {
		t.Fatalf("operador não pode: %+v", env)
	}
	if env := chamar(t, s, "api", `{"args":["adm","usuarios.excluir",{}]}`); !env.OK {
		t.Fatalf("ADM pode: %+v", env)
	}
}

func TestApiSucessoEErroNegocio(t *testing.T) {
	s := servidorTeste()
	env := chamar(t, s, "api", `{"args":["op","eco",{"x":1}]}`)
	if !env.OK || env.Message != "ok" {
		t.Fatalf("eco: %+v", env)
	}
	env = chamar(t, s, "api", `{"args":["op","falha",null]}`)
	if env.OK || env.Code != erros.RegraNegocio || env.Message != "Regra violada." {
		t.Fatalf("erro de negócio deve chegar intacto: %+v", env)
	}
}

func TestApiMalformada(t *testing.T) {
	s := servidorTeste()
	for _, c := range []string{`{"args":[1]}`, `{"args":[]}`, `nao-json`} {
		if env := chamar(t, s, "api", c); env.Code != erros.DadosInvalidos {
			t.Fatalf("%s: esperava DADOS_INVALIDOS: %+v", c, env)
		}
	}
}

func TestRotaInexistenteNaApi(t *testing.T) {
	if env := chamar(t, servidorTeste(), "api", `{"args":["op","nada.aqui",{}]}`); env.Code != erros.RotaInvalida {
		t.Fatalf("esperava ROTA_INVALIDA: %+v", env)
	}
}

func TestRegistroDuplicadoPanica(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("registro duplicado deveria entrar em pânico na inicialização")
		}
	}()
	s := NovoServidor()
	s.RegistrarRota("a", Rota{})
	s.RegistrarRota("a", Rota{})
}
