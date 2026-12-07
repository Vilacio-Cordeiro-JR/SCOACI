// Package erros define os erros de negócio do SCOACI (camada Model).
// Não conhece HTTP: o controller converte para o envelope { ok, code, message, data }.
package erros

import (
	"errors"
	"fmt"
	"strings"
)

// Códigos herdados do Apps Script (o front escolhe o modal pelo code).
const (
	DadosInvalidos    = "DADOS_INVALIDOS"
	Credenciais       = "CREDENCIAIS_INVALIDAS"
	Bloqueado         = "BLOQUEADO"
	SessaoExpirada    = "SESSAO_EXPIRADA"
	SemPermissao      = "SEM_PERMISSAO"
	RotaInvalida      = "ROTA_INVALIDA"
	NaoEncontrado     = "NAO_ENCONTRADO"
	Duplicado         = "DUPLICADO"
	Desatualizado     = "DESATUALIZADO"
	Ocupado           = "OCUPADO"
	RegraNegocio      = "REGRA_NEGOCIO"
	CaixaObrigatoria  = "CAIXA_OBRIGATORIA"
	PortaoObrigatorio = "PORTAO_OBRIGATORIO"
	LimiteExcedido    = "LIMITE_EXCEDIDO"
	ErroDB            = "ERRO_DB"
	CotaEsgotada      = "COTA_ESGOTADA"
	Interno           = "ERRO_INTERNO"
)

// Negocio é um erro esperado, com mensagem pronta para o usuário.
type Negocio struct {
	Codigo   string
	Mensagem string
	Dados    any
}

func (e *Negocio) Error() string { return e.Codigo + ": " + e.Mensagem }

func Novo(codigo, mensagem string) *Negocio { return &Negocio{Codigo: codigo, Mensagem: mensagem} }

func Novof(codigo, formato string, args ...any) *Negocio {
	return &Negocio{Codigo: codigo, Mensagem: fmt.Sprintf(formato, args...)}
}

// Como extrai um *Negocio (ou nil).
func Como(err error) *Negocio {
	var n *Negocio
	if errors.As(err, &n) {
		return n
	}
	return nil
}

// CodigoSQL devolve o SQLSTATE de um erro do PostgreSQL, independente do driver (pgx ou o de testes).
func CodigoSQL(err error) string {
	var e interface{ SQLState() string }
	if errors.As(err, &e) {
		return e.SQLState()
	}
	return ""
}

// ViolouUnicidade indica violação de UNIQUE (23505); restricao filtra pelo nome, se informado.
func ViolouUnicidade(err error, restricao string) bool {
	return CodigoSQL(err) == "23505" && (restricao == "" || strings.Contains(err.Error(), restricao))
}

// ViolouChaveEstrangeira indica referência a registro inexistente (23503).
func ViolouChaveEstrangeira(err error) bool { return CodigoSQL(err) == "23503" }

// Concorrencia indica conflito de transação (serialização/deadlock): pode repetir.
func Concorrencia(err error) bool {
	c := CodigoSQL(err)
	return c == "40001" || c == "40P01"
}

// CotaBanco indica que o provedor do banco (Neon, plano Free) suspendeu o acesso por cota
// mensal esgotada (tempo de compute ou transferência). O front mostra o modal universal de cota.
func CotaBanco(err error) bool {
	if err == nil {
		return false
	}
	m := strings.ToLower(err.Error())
	return strings.Contains(m, "exceeded") && strings.Contains(m, "quota")
}
