package seguranca

import (
	"context"
	"crypto/rand"
	"fmt"

	"scoaci/internal/platform/database"
)

// SegredoPersistente devolve o segredo "nome" guardado no banco; na primeira chamada gera 32 bytes
// aleatórios e grava. Concorrência segura: várias instâncias subindo juntas recebem o mesmo valor.
func SegredoPersistente(ctx context.Context, ex database.Executor, nome string) ([]byte, error) {
	novo := make([]byte, 32)
	if _, err := rand.Read(novo); err != nil {
		return nil, err
	}
	if _, err := ex.ExecContext(ctx, `INSERT INTO segredos_sistema (nome, valor) VALUES ($1, $2) ON CONFLICT (nome) DO NOTHING`, nome, novo); err != nil {
		return nil, fmt.Errorf("gravar segredo %s: %w", nome, err)
	}
	var valor []byte
	if err := ex.QueryRowContext(ctx, `SELECT valor FROM segredos_sistema WHERE nome = $1`, nome).Scan(&valor); err != nil {
		return nil, fmt.Errorf("ler segredo %s: %w", nome, err)
	}
	return valor, nil
}
