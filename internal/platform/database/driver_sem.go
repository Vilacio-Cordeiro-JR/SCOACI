//go:build semdriver

package database

// Compilação offline (-tags semdriver): sem driver de produção. Os testes registram o "pgmini".
const DriverPadrao = "pgmini"
