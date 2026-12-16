# SCOACI — atalhos de desenvolvimento.  PG de testes: SCOACI_TEST_PG="host=/tmp port=5432 user=postgres"
.PHONY: deps web test arquitetura seguranca integracao visual run migrar local fmt vet etl-ensaio

deps:          ## baixa pgx e goose nas versões fixadas em scripts/dependencias.sh (precisa de internet)
	bash scripts/dependencias.sh

web:           ## monta web/dist (pública) e a página protegida embutida, a partir de web/src (GAS)
	go run ./cmd/buildweb

test: web      ## TODAS as camadas: unidade, integração (com PostgreSQL), controller/e2e, segurança e arquitetura
	go test ./...

arquitetura:   ## regras do MVC e front original intocado
	go test ./testes/arquitetura/...

seguranca:     ## captcha, sessão, CSRF, perfis, força bruta, injeção, cabeçalhos, webhook/cron
	go test -run 'Seguranca|Config' -v ./internal/aplicacao/

integracao:    ## models contra PostgreSQL real (exige SCOACI_TEST_PG)
	go test -v ./internal/model/... ./internal/etl/...

visual:        ## navegador real: precisa do servidor rodando com CAPTCHA_RESPOSTA_TESTE=TESTE
	SCOACI_URL=$${SCOACI_URL:-http://localhost:8080} SCOACI_CAPTCHA=TESTE python3 testes/visual/test_visual.py

vet:
	go vet ./...

fmt:
	gofmt -w .

run: web       ## servidor local (variáveis do .env)
	set -a; . ./.env; set +a; go run ./cmd/server

migrar:
	set -a; . ./.env; set +a; go run ./cmd/server migrar up

local:         ## Postgres + migração + API em containers: http://localhost:8080
	docker compose up --build

etl-ensaio:    ## ensaio da migração a partir de um export local (pasta ./export)
	set -a; . ./.env; set +a; go run ./cmd/etl-firestore -pasta ./export -substituir
