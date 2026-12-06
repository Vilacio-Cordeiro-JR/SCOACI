// Package auditoria grava o registro histórico de ações (substitui a aba "Auditoria_Logs" do Sheets).
// A tabela é somente-inserção; falhas de auditoria nunca derrubam a operação principal.
package auditoria

import (
	"context"
	"log/slog"

	"scoaci/internal/platform/database"
)

func Registrar(ctx context.Context, ex database.Executor, usuario, acao, detalhes string) {
	if usuario == "" {
		usuario = "Sistema"
	}
	if _, err := ex.ExecContext(ctx, `INSERT INTO auditoria (usuario, acao, detalhes) VALUES ($1, $2, $3)`, usuario, acao, detalhes); err != nil {
		slog.WarnContext(ctx, "auditoria não gravada", "acao", acao, "erro", err.Error())
	}
}

type Registro struct {
	DataHora string `json:"dataHora"`
	Usuario  string `json:"usuario"`
	Acao     string `json:"acao"`
	Detalhes string `json:"detalhes"`
}
