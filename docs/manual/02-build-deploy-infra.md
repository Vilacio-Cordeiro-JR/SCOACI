# 2. Build, deploy e infraestrutura

Este capítulo cobre os arquivos da raiz e das pastas `scripts/`, `infra/` e `.github/`: tudo o que transforma o
código em um sistema no ar. A produção atual é **Vercel (servidor Go) + Neon (PostgreSQL)**. O caminho
**Cloud Run + Cloud SQL/Neon + Firebase Hosting** (Dockerfile, `cloudbuild.yaml`, `infra/terraform`,
`firebase.json`) foi o primeiro alvo de hospedagem e continua no repositório como alternativa documentada
(ver a auditoria, achado sobre infraestrutura legada).

> Convenção deste manual: **"Por quê"** explica a decisão; **"Trecho a trecho"** percorre o arquivo na ordem
> em que ele é lido, citando as linhas (`L12`) quando ajuda.

---

## 2.1 `go.mod`

```
module scoaci
go 1.24
```

- **Para que serve:** declara o *módulo* Go. Todo import interno começa com `scoaci/...`
  (ex.: `scoaci/internal/model/caixas`).
- **Por quê `go 1.24`:** a versão traz o roteador do `net/http` com método e curinga no padrão
  (`mux.HandleFunc("GET /app/{arquivo...}", ...)`, disponível desde o 1.22), `min`/`max` embutidos e
  `slog` estável. O projeto usa os três.
- **Por que não há `require`:** as únicas dependências externas são o driver **pgx** e o **goose**
  (migrações). Elas ficam isoladas em arquivos com *build tag* (ver `internal/platform/database/driver_pgx.go`
  e `migrar.go`) e são baixadas no build por **`scripts/dependencias.sh`**, em **versões fixas** escritas nesse
  script (`PGX_VERSAO`, `GOOSE_VERSAO`). As dependências delas vêm do `go.mod` de cada uma (determinístico), cada
  download é conferido no banco público de checksums do Go (`sum.golang.org`) e `go mod verify` confere o cache.
  Assim o código compila e os testes rodam sem rede com `-tags semdriver`, usando um driver mínimo próprio
  (`internal/testsupport/pgmini`), e o build de produção não muda sozinho (auditoria A1, corrigido).
  Para atualizar uma dependência: troque a versão no script, deixe o CI rodar e faça o commit.

## 2.2 `Makefile`

Atalhos para quem desenvolve. Cada alvo tem um comentário `##` dizendo o que faz.

| Alvo | O que roda | Por quê |
|---|---|---|
| `deps` | `bash scripts/dependencias.sh` | baixa pgx e goose nas versões fixas (precisa de internet) |
| `web` | `go run ./cmd/buildweb` | monta o front (`web/dist` + página protegida embutida) |
| `test` | `web` + `go test ./...` | os testes de arquitetura comparam o front montado, por isso `web` vem antes |
| `arquitetura` | `go test ./testes/arquitetura/...` | regras de MVC (ex.: SQL só em `model/`) |
| `seguranca` | testes `Seguranca\|Config` | captcha, sessão, CSRF, perfis, força bruta |
| `integracao` | testes dos models | precisam de PostgreSQL (`SCOACI_TEST_PG`) |
| `visual` | `testes/visual/test_visual.py` | navegador de verdade contra um servidor local |
| `run` / `migrar` | carrega `.env` e roda o servidor / as migrações | `set -a; . ./.env; set +a` exporta todas as variáveis do arquivo |
| `local` | `docker compose up --build` | ambiente completo em containers |
| `etl-ensaio` | ETL a partir de `./export` | ensaio da migração do Firestore |

## 2.3 `Dockerfile` (caminho Cloud Run)

Build em **duas etapas** (*multi-stage*):

1. `FROM golang:1.24-alpine AS build`: instala o `bash`, copia o código e, **em uma única camada**
   (`RUN ... && ... && ...`), monta o front, baixa as dependências fixas (`scripts/dependencias.sh`), roda
   **todos os testes** e compila.
   Se um teste falha, a imagem não é gerada: o deploy não avança.
   `CGO_ENABLED=0` gera binário estático; `-trimpath -ldflags="-s -w"` remove caminhos locais e símbolos de
   depuração (binário menor, sem vazar a estrutura de pastas da máquina de build).
2. `FROM gcr.io/distroless/static-debian12:nonroot`: imagem final **sem shell nem gerenciador de pacotes**,
   com usuário não-root. Menos coisa instalada = menos superfície de ataque.
   `ENV ... WEB_DIR=/web/dist` faz o servidor servir o front do disco (ver `config.DirWeb`).

O fuso horário não depende do sistema operacional da imagem: `cmd/server/main.go` importa `time/tzdata`.


## 2.4 `docker-compose.yml`

Sobe três serviços: `banco` (PostgreSQL 16, o mesmo major do Neon), `migrar` (a própria imagem com o comando
`migrar up`) e `api`. As dependências usam `condition: service_healthy` (espera o `pg_isready`) e
`service_completed_successfully` (a API só sobe depois que a migração terminou bem). As variáveis ficam num
*anchor* YAML (`&ambiente` / `*ambiente`) para não repetir. Os segredos ali são **fixos e só locais**.

## 2.5 `.env.example`

Modelo do `.env` local (o `.env` real é ignorado pelo Git). Mostra o formato da URL do Neon em produção,
o `search_path=scoaci,public` (todas as tabelas ficam no schema `scoaci`) e que `CAPTCHA_RESPOSTA_TESTE`
só existe para testes automatizados: o `config` recusa essa variável em produção.

## 2.6 `.gitignore`, `.dockerignore`, `.vercelignore`

- `.gitignore`: nunca versiona `web/dist/` e `internal/view/paginas/gerado/app.html` (são **gerados** pelo
  `buildweb`), `.env`, estado do Terraform e as capturas dos testes visuais.
- `.dockerignore`: não manda `.git`, `.env*` nem `web/dist` para o contexto do Docker (o build gera de novo).
- `.vercelignore`: idem para a Vercel; também corta `infra/`, `integracoes/` e `testes/visual/`, que não
  participam do build.

## 2.7 `vercel.json`

- `"framework": "go"` + `"buildCommand": "bash scripts/vercel-build.sh"`: a Vercel roda nosso script e executa o
  binário `server` gerado por ele como **servidor HTTP** (não como funções separadas por arquivo).
- `"regions": ["gru1"]`: São Paulo, perto do Neon `sa-east-1` (menos latência entre servidor e banco).
- `"crons"`: a Vercel chama `GET /interno/cron/recorrentes` a cada hora cheia das 10h às 22h UTC
  (7h às 19h em Brasília), de segunda a sábado, e `/interno/cron/limpeza` às 15h30 UTC nos dias úteis.
  A Vercel envia `Authorization: Bearer <CRON_SECRET>`; o controller confere esse segredo.
  Por que tantas entradas iguais em vez de `0 10-22 * * 1-6`: cada entrada é um agendamento separado no painel
  (achado A2 sobre os limites do plano Hobby).

## 2.8 `scripts/vercel-build.sh`

O **pipeline de produção**. `set -euo pipefail` faz o script parar no primeiro erro (`-e`), tratar variável
não definida como erro (`-u`) e propagar falhas dentro de `|` (`pipefail`). A ordem importa:

1. `go run ./cmd/buildweb`: precisa vir **antes** das dependências, porque gera o `app.html` que é embutido
   com `//go:embed`; sem ele o pacote `paginas` não compila.
2. `bash scripts/dependencias.sh`: pgx e goose nas versões fixas, com conferência de checksums.
3. `go vet ./... && go test ./...`: análise estática e **todos** os testes. Falhou, o deploy é abortado e a
   versão anterior continua no ar.
4. Migração **só em produção** (`VERCEL_ENV=production`): prévias (*preview deployments*) nunca alteram o banco.
   Sem URL de banco, o script explica como conectar o Neon e falha.
5. Compila `./server` com as mesmas flags do Dockerfile (`-buildvcs=false` porque a Vercel não entrega o `.git`).

## 2.9 `scripts/vercel-deploy.sh`

Primeiro deploy pelo terminal (Cloud Shell ou qualquer máquina com Node). É **idempotente**: a função
`gravar` só cria a variável se ela não existe (`tem` consulta `vercel env ls`). Segredos são gerados com
`openssl rand -hex 32` e enviados por `stdin` (`printf ... | vercel env add`), sem passar pela tela nem pelo
histórico do shell; a URL do banco é lida com `read -s` (sem eco).

## 2.10 `scripts/importar-firestore.sh`

Roda o ETL do Firestore direto da API, com token do `gcloud`. Explica de onde copiar a `DATABASE_URL_UNPOOLED`
(conexão **direta**, sem o pooler do Neon, porque o ETL usa uma transação longa) e chama
`go run ./cmd/etl-firestore -projeto ... -substituir`. Detalhes do ETL no capítulo 14.

## 2.11 `scripts/sincronizar-temporalidade.sh`

Copia a Tabela de Temporalidade do repositório dela para `web/tt/origem/`. Aceita os dois formatos do outro
repositório (arquivos na raiz ou camadas `view/`, `content/`, `agent/`), troca o endereço do assistente
`'/api/agente'` por `'/app/temporalidade/agente'` (o do SCOACI, que exige login) e gera
`agent/prompts.json` com o Node a partir dos prompts do repositório. Grava a origem e o commit em `ORIGEM.txt`.
Por que copiar em vez de buscar no build: o build fica reprodutível e uma mudança no outro repositório nunca
quebra o SCOACI de surpresa; a atualização entra por um commit revisável.

## 2.12 Caminho Google Cloud (alternativo): `cloudbuild.yaml`, `infra/terraform/`, `firebase.json`

- **`cloudbuild.yaml`:** a cada push, monta a imagem (o Dockerfile já roda os testes), publica no Artifact
  Registry, **executa a migração como Cloud Run Job e espera** (`--wait`), só então publica a nova revisão do
  serviço e por fim o front no Firebase Hosting. Se a migração falhar, nada muda no ar.
- **`infra/terraform/`:** recria o projeto inteiro: APIs, repositório de imagens (mantém as 5 últimas, dentro da
  cota gratuita), conta de serviço com papéis mínimos, segredos no Secret Manager (a URL do banco entra por
  `TF_VAR_database_url`, nunca em arquivo), serviço e job do Cloud Run, Cloud Scheduler para o cron e um
  **orçamento** com alerta. `versions.tf` fixa as versões dos *providers*; o estado remoto em bucket está
  comentado para ser ligado na entrega.
- **`firebase.json`:** o Hosting serve `web/dist` e reescreve `/api/**`, `/app/**`, `/readyz` e `/interno/**`
  para o Cloud Run, com cabeçalhos de segurança próprios.

## 2.13 `.github/`

Modelos de *issue* (erro, sugestão) e de *pull request*. O `config.yml` desliga issues em branco e manda
relatos de segurança para o canal privado do GitHub (Security Advisories), como pede o `SECURITY.md`.
O checklist do PR lembra as regras que os testes não pegam sozinhos: permissões conferidas **no servidor**,
nenhum dado real, `SET LOCAL search_path` nas migrações e manifesto de hashes do front.

### `.github/workflows/ci.yml` (integração contínua)

Roda em todo push na `main` e em todo pull request:

1. sobe um **PostgreSQL 16** descartável como *service container* do GitHub Actions;
2. monta o front, baixa as dependências fixas, confere `gofmt` e roda `go vet`;
3. roda `go test ./...` com `SCOACI_TEST_EXIGIR_PG=1`. Com essa variável, a falta do banco **reprova** o teste
   em vez de pulá-lo, então os testes de integração e ponta a ponta rodam de verdade;
4. roda a suíte de novo com `-tags semdriver`, garantindo que o caminho sem rede continua compilando.

**Por quê:** o build da Vercel não tem banco de testes, então lá os testes de integração são pulados (auditoria
T1). O CI é o lugar onde eles rodam sempre. Veja o resultado na aba **Actions** do GitHub; um ✗ no commit indica
teste quebrado.

## 2.14 `scripts/dependencias.sh`

Fonte da verdade das dependências externas (ver 2.1): fixa o pgx e o goose em versões exatas, baixa com
conferência no `sum.golang.org` e roda `go mod verify`. Usado pelo build da Vercel, pelo `Dockerfile`, pelo
`make deps`, pelo CI e pelo `importar-firestore.sh`.
