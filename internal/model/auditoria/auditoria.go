// Package auditoria grava o registro histórico de ações (substitui a aba "Auditoria_Logs" do Sheets).
// A tabela é somente-inserção; falhas de auditoria nunca derrubam a operação principal.
package auditoria

import (
	"context"
	"log/slog"
	"strings"

	"scoaci/internal/platform/database"
)

func Registrar(ctx context.Context, ex database.Executor, usuario, acao, detalhes string) {
	RegistrarProcessos(ctx, ex, usuario, acao, detalhes, nil)
}

// RegistrarProcessos grava a ação com a lista dos processos envolvidos (ex.: "123/2020 · cx 5 · novo"),
// para que a AUDIT mostre não só quantos, mas quais processos o usuário subiu/alterou.
func RegistrarProcessos(ctx context.Context, ex database.Executor, usuario, acao, detalhes string, processos []string) {
	if usuario == "" {
		usuario = "Sistema"
	}
	if _, err := ex.ExecContext(ctx, `INSERT INTO auditoria (usuario, acao, detalhes, processos) VALUES ($1, $2, $3, $4::text[])`,
		usuario, acao, detalhes, arrayPG(processos)); err != nil {
		slog.WarnContext(ctx, "auditoria não gravada", "acao", acao, "erro", err.Error())
	}
}

func arrayPG(l []string) string {
	q := make([]string, len(l))
	for i, s := range l {
		q[i] = `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s) + `"`
	}
	return "{" + strings.Join(q, ",") + "}"
}

type Registro struct {
	DataHora string `json:"dataHora"`
	Usuario  string `json:"usuario"`
	Acao     string `json:"acao"`
	Detalhes string `json:"detalhes"`
}
