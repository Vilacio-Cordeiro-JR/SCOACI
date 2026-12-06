// Package httpx reúne o contrato HTTP comum: envelope de resposta e middlewares.
//
// O envelope é IDÊNTICO ao do sistema em Apps Script: { ok, code, message, data }.
// Assim o front atual (Api.rpc / Modal / tratarErro) funciona sem alterações.
package httpx

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"scoaci/internal/model/erros"
)

const CodigoOK = "OK"

type Envelope struct {
	OK      bool   `json:"ok"`
	Code    string `json:"code"`
	Message string `json:"message"`
	Data    any    `json:"data"`
}

func Sucesso(dados any, mensagem string) Envelope {
	return Envelope{OK: true, Code: CodigoOK, Message: mensagem, Data: dados}
}

func Falha(codigo, mensagem string) Envelope {
	return Envelope{OK: false, Code: codigo, Message: mensagem}
}

// DeErro converte qualquer erro em envelope. Erros inesperados viram ERRO_INTERNO genérico
// (detalhe só no log, nunca para o usuário) — mesmo comportamento do tratarExcecao_ do GAS.
func DeErro(r *http.Request, err error) Envelope {
	if n := erros.Como(err); n != nil {
		return Envelope{OK: false, Code: n.Codigo, Message: n.Mensagem, Data: n.Dados}
	}
	if erros.Concorrencia(err) {
		return Falha(erros.Ocupado, "O sistema está ocupado. Tente novamente em instantes.")
	}
	if erros.CodigoSQL(err) == "23503" && strings.Contains(err.Error(), "caixa") {
		return Falha(erros.DadosInvalidos, "Caixa não cadastrada. Cadastre a caixa na tela Caixas antes de usá-la.")
	}
	if erros.CotaBanco(err) {
		slog.ErrorContext(r.Context(), "cota do banco esgotada", "erro", err.Error())
		return CotaEsgotada(time.Now())
	}
	slog.ErrorContext(r.Context(), "erro inesperado", "erro", err.Error(), "rota", r.URL.Path, "request_id", RequestID(r.Context()))
	return Falha(erros.Interno, "Erro interno. Tente novamente; se persistir, avise o administrador.")
}

// EscreverJSON grava o envelope. Erros de negócio respondem HTTP 200 (como no GAS: o front lê o "ok");
// só falhas de infraestrutura usam 5xx, que o transporte do front trata como erro de rede.
func EscreverJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// CotaEsgotada monta o envelope que aciona o modal universal de cota do front.
// A cota do Neon Free renova no início do ciclo mensal: estimamos o dia 1º às 00:00 UTC.
func CotaEsgotada(agora time.Time) Envelope {
	u := agora.UTC()
	reset := time.Date(u.Year(), u.Month()+1, 1, 0, 0, 0, 0, time.UTC)
	local := reset.In(time.FixedZone("BRT", -3*3600))
	return Envelope{
		OK:   false,
		Code: erros.CotaEsgotada,
		Message: "A cota mensal gratuita do banco de dados foi atingida. O sistema volta a funcionar " +
			"automaticamente na renovação do ciclo (" + local.Format("02/01") + ").",
		Data: map[string]string{
			"resetIso":  reset.Format(time.RFC3339),
			"resetHora": local.Format("02/01 15:04"),
			"resetDia":  local.Format("02/01/2006"),
		},
	}
}
