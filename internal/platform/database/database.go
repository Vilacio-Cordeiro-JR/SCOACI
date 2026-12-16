// Package database isola o acesso ao PostgreSQL (Neon em produção; Cloud SQL no caminho alternativo) via database/sql.
// O driver é registrado à parte: pgx em produção (driver_pgx.go), pgmini nos testes.
package database

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"scoaci/internal/model/erros"
)

// Executor é o que os repositórios precisam: funciona com *sql.DB e *sql.Tx.
type Executor interface {
	ExecContext(ctx context.Context, q string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, q string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, q string, args ...any) *sql.Row
}

// Abrir cria o pool. Limite baixo de propósito (DB_MAX_CONEXOES, padrão 5 por instância): o Neon Free e o
// db-f1-micro do Cloud SQL aceitam poucas conexões, e o serverless pode abrir várias instâncias.
func Abrir(ctx context.Context, nomeDriver, url string, maxConexoes int) (*sql.DB, error) {
	db, err := sql.Open(nomeDriver, url)
	if err != nil {
		return nil, fmt.Errorf("abrir banco: %w", err)
	}
	db.SetMaxOpenConns(maxConexoes)
	db.SetMaxIdleConns(2)
	// Conexão ociosa fecha em 1 min: o Neon (plano Free) só dorme sem conexões abertas,
	// e cada minuto acordado consome CU-hora da cota mensal.
	db.SetConnMaxIdleTime(1 * time.Minute)
	db.SetConnMaxLifetime(30 * time.Minute)
	return db, nil
}

// Transacao executa fn numa transação; repete até 3 vezes em conflito de concorrência (40001/40P01).
func Transacao(ctx context.Context, db *sql.DB, fn func(tx *sql.Tx) error) error {
	var err error
	for tentativa := 0; tentativa < 3; tentativa++ {
		err = umaTransacao(ctx, db, fn)
		if err == nil || !erros.Concorrencia(err) {
			return err
		}
		time.Sleep(time.Duration(20*(tentativa+1)) * time.Millisecond)
	}
	return err
}

func umaTransacao(ctx context.Context, db *sql.DB, fn func(tx *sql.Tx) error) (err error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() {
		if p := recover(); p != nil {
			_ = tx.Rollback()
			panic(p)
		}
		if err != nil {
			_ = tx.Rollback()
		}
	}()
	if err = fn(tx); err != nil {
		return err
	}
	return tx.Commit()
}

// Bloquear obtém um advisory lock da transação (equivalente ao LockService do GAS, mas por chave).
func Bloquear(ctx context.Context, tx *sql.Tx, chave string) error {
	_, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtext($1))`, chave)
	return err
}
