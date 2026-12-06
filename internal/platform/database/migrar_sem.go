//go:build semdriver

package database

import (
	"context"
	"database/sql"
)

// Migrar (offline): aplica as migrações "Up" com o executor próprio (mesmo formato do goose).
func Migrar(ctx context.Context, db *sql.DB, comando string) error {
	return AplicarMigracoes(ctx, db)
}
