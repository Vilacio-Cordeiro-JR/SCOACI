#!/usr/bin/env bash
# Build do SCOACI na Vercel (vercel.json → buildCommand). Se qualquer etapa falhar, o deploy é
# abortado e a versão anterior continua no ar — mesma garantia do pipeline do Cloud Build.
set -euo pipefail

echo "▶ front (buildweb)";  go run ./cmd/buildweb   # antes do tidy: gera web/dist e app.html (go:embed)
echo "▶ dependências";      bash scripts/dependencias.sh   # versões fixas + conferência de checksums
echo "▶ vet + testes";      go vet ./... && go test ./...

# Migração só no deploy de produção (prévias não mexem no banco).
if [[ "${VERCEL_ENV:-}" == "production" ]]; then
  if [[ -z "${DATABASE_URL_UNPOOLED:-}${DATABASE_URL:-}" ]]; then
    echo "✖ Banco não conectado. Na Vercel: Storage → banco Neon → Connect Project → este projeto; depois Deployments → Redeploy."
    exit 1
  fi
  echo "▶ migração do banco"; go run ./cmd/server migrar up
else
  echo "▶ migração pulada (VERCEL_ENV=${VERCEL_ENV:-local})"
fi

echo "▶ binário"
CGO_ENABLED=0 go build -buildvcs=false -trimpath -ldflags="-s -w" -o server ./cmd/server
