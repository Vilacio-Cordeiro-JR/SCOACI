//go:build !semdriver

package database

// Driver de produção: pgx (registra "pgx" no database/sql).
import _ "github.com/jackc/pgx/v5/stdlib"

const DriverPadrao = "pgx"
