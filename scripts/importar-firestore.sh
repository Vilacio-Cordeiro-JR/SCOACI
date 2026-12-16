#!/usr/bin/env bash
# Importa os dados do Firestore (sistema antigo) para o Neon (sistema novo). Rode no Cloud Shell,
# logado com a conta Google dona do projeto Firebase:
#
#   bash scripts/importar-firestore.sh [ID_DO_PROJETO_FIREBASE]
#
# - Lê todas as coleções pela API (conta como leituras do Firestore: rode logo após as 05:00 BRT).
# - Grava tudo numa única transação: se algo falhar, o banco novo fica como estava.
# - -substituir: apaga os dados atuais do sistema novo antes (pode repetir quantas vezes quiser).
set -euo pipefail
cd "$(dirname "$0")/.."

PROJETO="${1:-sca-513520}"
if [[ -z "${DATABASE_URL:-}" ]]; then
  echo "URL do banco: Vercel → Storage → scoaci → Show secret → DATABASE_URL_UNPOOLED."
  read -r -s -p "Cole a URL (não aparece na tela) e Enter: " DATABASE_URL; echo
  export DATABASE_URL
fi
FIRESTORE_TOKEN="$(gcloud auth print-access-token)"
export FIRESTORE_TOKEN

echo "== preparando (1ª vez demora ~1 min)"
bash scripts/dependencias.sh >/dev/null 2>&1
echo "== importando do projeto $PROJETO"
go run ./cmd/etl-firestore -projeto "$PROJETO" -substituir
