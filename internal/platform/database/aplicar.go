package database

import (
	"context"
	"database/sql"
	"fmt"
	"io/fs"
	"sort"
	"strings"

	"scoaci/migrations"
)

// AplicarMigracoes executa as seções "-- +goose Up" de cada migração embutida, uma instrução por vez,
// respeitando "StatementBegin/End". Mantém a tabela public.goose_versoes compatível com o goose.
// Usado pelos testes de integração e pela compilação offline; em produção o goose faz o mesmo.
func AplicarMigracoes(ctx context.Context, db *sql.DB) error {
	if _, err := db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS public.goose_versoes (
		id serial PRIMARY KEY, version_id bigint NOT NULL, is_applied boolean NOT NULL, tstamp timestamp DEFAULT now())`); err != nil {
		return err
	}
	nomes, err := fs.Glob(migrations.FS, "*.sql")
	if err != nil {
		return err
	}
	sort.Strings(nomes)
	for _, nome := range nomes {
		var versao int64
		if _, err := fmt.Sscanf(nome, "%d_", &versao); err != nil {
			return fmt.Errorf("migração sem número: %s", nome)
		}
		var aplicada bool
		if err := db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM public.goose_versoes WHERE version_id=$1 AND is_applied)`, versao).Scan(&aplicada); err != nil {
			return err
		}
		if aplicada {
			continue
		}
		b, _ := fs.ReadFile(migrations.FS, nome)
		instrucoes := InstrucoesUp(string(b))
		err := Transacao(ctx, db, func(tx *sql.Tx) error {
			for i, q := range instrucoes {
				if _, err := tx.ExecContext(ctx, q); err != nil {
					return fmt.Errorf("%s instrução %d: %w\n%s", nome, i+1, err, q)
				}
			}
			_, err := tx.ExecContext(ctx, `INSERT INTO public.goose_versoes (version_id, is_applied) VALUES ($1, true)`, versao)
			return err
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// InstrucoesUp separa as instruções da seção Up (formato goose).
func InstrucoesUp(sqlTexto string) []string {
	var out []string
	var atual strings.Builder
	emUp, emBloco := false, false
	for _, linha := range strings.Split(sqlTexto, "\n") {
		t := strings.TrimSpace(linha)
		switch {
		case strings.HasPrefix(t, "-- +goose Up"):
			emUp = true
			continue
		case strings.HasPrefix(t, "-- +goose Down"):
			emUp = false
			continue
		case strings.HasPrefix(t, "-- +goose StatementBegin"):
			emBloco = true
			continue
		case strings.HasPrefix(t, "-- +goose StatementEnd"):
			emBloco = false
			if s := strings.TrimSpace(atual.String()); s != "" {
				out = append(out, s)
			}
			atual.Reset()
			continue
		}
		if !emUp {
			continue
		}
		if !emBloco && (t == "" || strings.HasPrefix(t, "--")) {
			continue
		}
		atual.WriteString(linha)
		atual.WriteString("\n")
		if !emBloco && strings.HasSuffix(semComentario(t), ";") {
			out = append(out, strings.TrimSpace(atual.String()))
			atual.Reset()
		}
	}
	if s := strings.TrimSpace(atual.String()); s != "" {
		out = append(out, s)
	}
	return out
}

func semComentario(linha string) string {
	if i := strings.Index(linha, "--"); i >= 0 && !strings.Contains(linha[:i], "'") {
		return strings.TrimSpace(linha[:i])
	}
	return linha
}
