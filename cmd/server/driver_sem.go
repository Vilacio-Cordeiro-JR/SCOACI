//go:build semdriver

package main

// Compilação offline (sem baixar o pgx): usa o driver mínimo de testes. Nunca usar em produção.
import _ "scoaci/internal/testsupport/pgmini"
