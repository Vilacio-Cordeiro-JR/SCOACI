//go:build !semdriver

package database

import (
	"context"
	"database/sql"

	"github.com/pressly/goose/v3"

	"scoaci/migrations"
)

// Migrar aplica as migrações embutidas (goose). comando: up | down | status | version.
func Migrar(ctx context.Context, db *sql.DB, comando string) error {
	goose.SetBaseFS(migrations.FS)
	if err := goose.SetDialect("postgres"); err != nil {
		return err
	}
	goose.SetTableName("public.goose_versoes")
	return goose.RunContext(ctx, comando, db, ".")
}
