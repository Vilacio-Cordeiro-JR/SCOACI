#!/usr/bin/env bash
# Primeiro deploy (e os seguintes) do SCOACI na Vercel, a partir do Cloud Shell ou de qualquer terminal
# com Node.js. Idempotente: pode rodar de novo a cada atualização.
#
#   bash scripts/vercel-deploy.sh
#
# O que faz:
#   1. login na Vercel (você confirma no navegador; nenhuma senha passa pelo script);
#   2. cria/vincula o projeto "scoaci";
#   3. gera e grava os segredos que faltarem (SEGREDO_APP, CRON_SECRET, WEBHOOK_SEGREDO) direto na Vercel;
#   4. confere se o banco Neon está conectado (DATABASE_URL_UNPOOLED/DATABASE_URL);
#   5. publica em produção (o build roda testes e migração; se falhar, nada muda no ar).
set -euo pipefail
cd "$(dirname "$0")/.."

PROJETO="${PROJETO:-scoaci}"
VC=(npx --yes vercel@latest)

echo "== 1/5 Login na Vercel"
"${VC[@]}" whoami >/dev/null 2>&1 || "${VC[@]}" login

echo "== 2/5 Projeto \"$PROJETO\""
"${VC[@]}" link --yes --project "$PROJETO" >/dev/null

existentes="$("${VC[@]}" env ls production 2>/dev/null || true)"
tem() { grep -Eq "(^|[[:space:]])$1([[:space:]]|$)" <<<"$existentes"; }
gravar() { # nome valor
  if tem "$1"; then echo "   $1: já existe"; return; fi
  printf '%s' "$2" | "${VC[@]}" env add "$1" production >/dev/null
  echo "   $1: gravado"
}

echo "== 3/5 Variáveis e segredos (produção)"
gravar AMBIENTE producao
gravar COOKIE_SEGURO true
gravar CAPTCHA_PROVEDOR local
gravar SEGREDO_APP "$(openssl rand -hex 32)"
gravar CRON_SECRET "$(openssl rand -hex 32)"
gravar WEBHOOK_SEGREDO "$(openssl rand -hex 32)"

echo "== 4/5 Banco (Neon)"
if tem DATABASE_URL_UNPOOLED || tem DATABASE_URL; then
  echo "   banco conectado"
else
  echo "   Nenhuma DATABASE_URL no projeto."
  echo "   Opção A (recomendada): Vercel → Storage → seu banco Neon → Connect Project → \"$PROJETO\", e rode este script de novo."
  echo "   Opção B: cole a URL DIRETA do Neon (sem -pooler, com sslmode=require). Ela não aparece na tela."
  read -r -s -p "   URL (Enter para sair): " URL; echo
  [[ -z "$URL" ]] && exit 1
  printf '%s' "$URL" | "${VC[@]}" env add DATABASE_URL_UNPOOLED production >/dev/null
  echo "   DATABASE_URL_UNPOOLED: gravado"
fi

echo "== 5/5 Deploy de produção"
"${VC[@]}" deploy --prod --yes

echo
echo "Pronto. Primeiro acesso: usuário Administrador, senha 1234 — TROQUE na hora."
