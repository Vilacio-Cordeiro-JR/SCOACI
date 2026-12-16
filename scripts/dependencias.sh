#!/usr/bin/env bash
# Fixa as dependências externas do SCOACI em versões revisadas (auditoria A1).
#
# Por que não versionamos go.mod/go.sum completos: o driver pgx e o goose só entram no build de produção
# (os testes e o desenvolvimento sem internet usam -tags semdriver). Com "require" no go.mod, até o build
# offline precisaria baixar esses módulos. Então o go.mod fica enxuto e ESTE arquivo é a fonte da verdade:
#   - as versões abaixo são exatas (nada de "a mais nova do dia");
#   - as dependências delas são resolvidas pelo go.mod de cada uma (MVS), de forma determinística;
#   - cada módulo baixado é conferido contra o banco público de checksums do Go (sum.golang.org);
#   - "go mod verify" confere de novo o que ficou no cache antes do build.
#
# Para atualizar: troque a versão aqui, rode os testes (CI) e faça o commit. Nunca use @latest.
set -euo pipefail

PGX_VERSAO="v5.13.0"
GOOSE_VERSAO="v3.30.2"

export GOFLAGS="-mod=mod"
go get "github.com/jackc/pgx/v5@${PGX_VERSAO}" "github.com/pressly/goose/v3@${GOOSE_VERSAO}"
go mod tidy
go mod verify
