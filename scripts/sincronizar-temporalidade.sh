#!/usr/bin/env bash
# Copia a Tabela de Temporalidade (repositório próprio) para dentro do SCOACI, em web/temporalidade/.
# O repositório da tabela continua sendo a fonte: ao mudar algo lá, rode este script e faça commit aqui.
#   uso: scripts/sincronizar-temporalidade.sh [ref]          (ref padrão: main)
#   ou:  TT_DIR=/caminho/checkout scripts/sincronizar-temporalidade.sh
# Aceita os dois formatos do repositório: o atual (arquivos na raiz) e o em camadas (view/, content/, agent/).
# Precisa de git e node (o node só gera os prompts do assistente em JSON).
set -euo pipefail
cd "$(dirname "$0")/.."
REF="${1:-main}"
REPO="https://github.com/Vilacio-Cordeiro-JR/TabelaDeTemporalidade"
DEST="web/tt/origem"   # web/tt/ponte (adaptação ao SCOACI) não é tocada

if [ -n "${TT_DIR:-}" ]; then
  SRC="$TT_DIR"
else
  SRC="$(mktemp -d)"; trap 'rm -rf "$SRC"' EXIT
  git clone -q --depth 1 --branch "$REF" "$REPO" "$SRC" 2>/dev/null || { git clone -q "$REPO" "$SRC" && git -C "$SRC" checkout -q "$REF"; }
fi
COMMIT="$(git -C "$SRC" rev-parse HEAD)"

# onde está cada camada
if [ -d "$SRC/view" ]; then
  VIEW="$SRC/view"; DADOS="$SRC/content/data"; AGUI="$SRC/agent/ui"; PROMPTS="$SRC/agent/server/prompts.js"
else
  VIEW="$SRC"; DADOS="$SRC"; AGUI=""; PROMPTS="$SRC/api/_prompts.js"
fi

rm -rf "$DEST.novo"; mkdir -p "$DEST.novo/data" "$DEST.novo/agent"
cp "$VIEW/index.html" "$VIEW"/*.css "$DEST.novo/"
for f in "$VIEW"/*.js; do cp "$f" "$DEST.novo/"; done
# os JSONs ficam no caminho relativo que o app.js da versão sincronizada pede
if [ -d "$SRC/view" ]; then JS_DADOS="$DEST.novo/data"; else JS_DADOS="$DEST.novo"; rmdir "$DEST.novo/data"; fi
cp "$DADOS/arvore_temporalidade.json" "$DADOS/glossario.json" "$JS_DADOS/"
[ -n "$AGUI" ] && cp "$AGUI"/* "$DEST.novo/agent/"
[ -f "$SRC/agente.js" ] && cp "$SRC/agente.js" "$DEST.novo/"
node -e 'const p=require(process.argv[1]); process.stdout.write(JSON.stringify({CHAT:p.CHAT,PESQUISA:p.PESQUISA},null,1))' "$PROMPTS" > "$DEST.novo/agent/prompts.json"
# o assistente passa a falar com o backend do SCOACI (exige sessão), não com a função pública
grep -rl "'/api/agente'" "$DEST.novo" --include=*.js | xargs -r sed -i "s#'/api/agente'#'/app/temporalidade/agente'#g"
printf 'Origem: %s\nCommit: %s\nSincronizado em: %s\n' "$REPO" "$COMMIT" "$(date -u +%Y-%m-%dT%H:%MZ)" > "$DEST.novo/ORIGEM.txt"
rm -rf "$DEST"; mv "$DEST.novo" "$DEST"
echo "Tabela de Temporalidade sincronizada ($COMMIT) em $DEST"
