# SCOACI — Go + PostgreSQL no Google Cloud (MVC)

Sistema de Controle Operacional do Arquivo Corrente e Intermediário — Prefeitura de Bertioga (SEAD/SPTA).
Migração completa do Apps Script + Firestore para **Go (Vercel, runtime Go) + PostgreSQL (Neon, plano Free)** — custo zero, sem cartão. Alternativa pronta: Google Cloud (Cloud Run + Firebase Hosting, `infra/terraform`),
com **a mesma aparência e o mesmo funcionamento** do sistema original.

## Arquitetura

```
Navegador ──► Firebase Hosting ── /            página PÚBLICA: captcha + login (sem as telas internas)
                               ── /app         ─┐
                               ── /api/**      ─┴─► Cloud Run "scoaci-api" (Go) ──► Neon PostgreSQL 16 (aws-sa-east-1)
Cloud Scheduler ──► /interno/cron/* (recorrentes a cada 5 min, limpeza diária)
Evolution API (WhatsApp) ──► /api/webhooks/evolution        ntfy / WhatsApp ◄── avisos
```

### MVC

| Camada | Pasta | Regra (verificada em `testes/arquitetura`) |
|---|---|---|
| **Model** | `internal/model/<domínio>` | Regras de negócio + SQL parametrizado. Não conhece HTTP, controllers nem views. |
| **View** | `internal/view` | Presenters: Model → JSON **idêntico** ao do GAS; SVG do captcha; páginas embutidas. Sem SQL. |
| **Controller** | `internal/controller` | Recebe RPC/HTTP, valida entrada e permissão, chama Models, devolve Views. Sem SQL. |
| Roteamento | `internal/rpc` | Compatibilidade `google.script.run` → `POST /api/rpc/{funcao}` e tabela `api(token, rota, dados)`. |
| Plataforma | `internal/platform/*` | `httpx` (envelope, middlewares, CSRF, limite), `database` (pool, transação, migrações), `logging`. |
| Composição | `internal/aplicacao` | Liga tudo (mesma montagem em produção e nos testes ponta a ponta). |

Domínios: `acesso` (usuários, cargos, senhas, sessões), `pendencias`, `perdidos` (POPs), `ordens` (OS e recorrentes),
`dashboard`, `notificacoes` (sino, ntfy), `whatsapp`, `seguranca` (captcha, portão), `auditoria`, `etl` (migração).

### Front-end idêntico

`web/src` contém os arquivos do Apps Script **sem nenhuma alteração** (o teste de arquitetura confere o hash de cada um).
O `cmd/buildweb` faz o que o HtmlService fazia e injeta os scripts novos de `web/transporte`:

- `ScriptTransporte` — reimplementa `google.script.run` com `fetch` (mesmo envelope `{ok, code, message, data}`).
- `ScriptPortao` — captcha **antes** do login (página pública).
- `ScriptSessao` — na área protegida, sessão inválida ou "Sair" voltam para a entrada.
- `ScriptPWA` — service worker e manifest (instalável; nunca guarda `/app` nem `/api` em cache).

Saídas: `web/dist/index.html` (pública, **sem** as Views) e `internal/view/paginas/gerado/app.html`
(completa, embutida no binário e entregue em `/app` **só com sessão válida**).

## Segurança

- **Captcha antes do login**: provedor próprio (desafio SVG assinado com HMAC, uso único, 5 min) ou **reCAPTCHA** do Google
  (`RECAPTCHA_SITE_KEY`/`RECAPTCHA_SEGREDO`). Sem o "token de portão" não há lista de usuários nem login.
- **Telas só com sessão**: `/app` exige o cookie `__session` (HttpOnly, Secure, SameSite=Strict) validado no banco.
- **Sessões**: token de 256 bits (só o SHA-256 vai ao banco); 6 h, ou 30 dias com "manter conectado"; trocar senha/cargo derruba as sessões.
- **Senhas**: PBKDF2-SHA256 com 600 mil iterações; hashes do GAS convertidos automaticamente no primeiro login.
- **Força bruta**: 5 erros = 15 min de bloqueio por usuário (no banco) + limite de requisições por IP no captcha e no login.
- **CSRF**: toda escrita em `/api/` exige `X-Requested-With: scoaci`; sem CORS.
- **Perfis**: rotas de ADM conferidas no servidor (paridade com o GAS testada rota a rota).
- **Cabeçalhos**: CSP, `X-Frame-Options`, `nosniff`, `Referrer-Policy`, HSTS (Hosting).
- **Webhook e cron**: segredos próprios (Secret Manager), comparação em tempo constante.
- **LGPD**: avisos externos sem número de processo; bot do WhatsApp só responde a números cadastrados.
- **IP real**: `PROXIES_CONFIAVEIS` define quantos proxies confiáveis contar no `X-Forwarded-For` (o cliente não consegue forjar).

## Testes

| Suíte | Comando | O que cobre |
|---|---|---|
| Tudo | `make test` | Todas as camadas abaixo (integração exige PostgreSQL: `SCOACI_TEST_PG`) |
| Arquitetura | `make arquitetura` | Dependências MVC, sem SQL em controller/view, sem SQL concatenado, front original intocado |
| Model (integração) | `make integracao` | Regras contra PostgreSQL real: deduplicação concorrente, POPs, OS, recorrentes, sessões, ETL |
| Paridade GAS | (em `make test`) | Plano de POPs idêntico ao `gerarPlano_` original; todas as rotas e perfis do `Code.js`; todos os elementos do HTML |
| Controller/E2E | (em `make test`) | Jornada completa de todas as fases pela mesma montagem de produção |
| Segurança | `make seguranca` | Captcha, `/app` protegido, cookie, CSRF, perfis em todas as rotas, força bruta, injeção SQL, vazamento de erro, limites |
| Visual | `make visual` | Chrome real: captcha → login → todas as telas, comparação com imagens de referência, sem erros de JS |

> Visual: rode o servidor com `CAPTCHA_RESPOSTA_TESTE=TESTE` (proibido em produção). Na primeira vez as
> imagens de referência são criadas em `testes/visual/referencia/`; confira-as a olho e versione.

Driver de testes: `internal/testsupport/pgmini` (mínimo, só para testes); em produção o driver é o `pgx`.
Para compilar/testar sem baixar dependências: `go test -tags semdriver ./...`.

## Rodar localmente

```bash
cp .env.example .env
make deps            # go mod tidy (pgx, goose) — gera go.sum
docker compose up banco -d
make migrar && make run      # http://localhost:8080   (1º acesso: Administrador / 1234)
```

## Deploy na Vercel (atual)

1. Vercel → Marketplace → **Neon** → Create New Neon Account → plano **Free**, região **São Paulo**. No Neon Console: compute fixo **0,25 CU**.
2. Vercel → Storage → o banco → **Connect Project** → `scoaci` (cria `DATABASE_URL` e `DATABASE_URL_UNPOOLED`; o app usa a direta).
3. No Cloud Shell (ou qualquer terminal com Node + Go), dentro da pasta do projeto: `bash scripts/vercel-deploy.sh`.

Como funciona: `vercel.json` usa o preset Go (`cmd/server/main.go`), região `gru1` (São Paulo, junto do Neon) e
`scripts/vercel-build.sh` (tidy → buildweb → vet → testes → migração em produção → binário). A página pública fica
embutida no binário (`web/embed.go`); a protegida já era embutida. Se o build falhar, a versão anterior continua no ar.

Cron (plano Hobby: cada job no máximo 1x/dia, ±59 min): 13 jobs das recorrentes (7h–19h BRT, seg–sáb) + limpeza (12h30, seg–sex),
via `GET` com `Authorization: Bearer $CRON_SECRET`. Complementos: a verificação de recorrentes durante o uso (1x/min) e a
tolerância de 3 h em `ordens.SlotsDevidos`.

Atenção: o plano Hobby da Vercel é para uso pessoal/não comercial. Para produção oficial da Prefeitura, migrar para o plano Pro
ou para o Google Cloud (seção abaixo) — o código roda igual nos dois.

## Espelho no Google Sheets

Espelho total do banco, auditoria em planilha própria e espelho reverso (planilha → banco → site).
Código do Apps Script e passo a passo de ativação: `integracoes/planilha/LEIAME.md`.
Servidor: `internal/model/espelho` (fila + envio + regras de edição), rotas `/interno/espelho/*`, migração `00004`.
Desligado enquanto `ESPELHO_URL`/`ESPELHO_SEGREDO` não estiverem definidos.

## Alternativa: Google Cloud (custo zero, exige cartão no faturamento)

**1. Banco no Neon** (neon.com, plano Free, sem cartão): crie o projeto `scoaci` na região **AWS São Paulo**,
Postgres 16. Em *Compute*: tamanho fixo **0,25 CU** e *scale to zero* em 5 min (padrão). Copie a connection string
**direta** (desligue "Connection pooling"); termine com `?sslmode=require`.

**2. Google Cloud** (exige conta de faturamento com cartão, mas o uso fica no nível gratuito):

```bash
export TF_VAR_database_url='postgres://...neon.tech/neondb?sslmode=require'
cd infra/terraform && cp terraform.tfvars.example terraform.tfvars   # projeto e conta_faturamento
terraform init && terraform validate && terraform apply
cd ../.. && gcloud builds submit --config cloudbuild.yaml --region=southamerica-east1 .
```

O Terraform cria Cloud Run, Secret Manager (`DATABASE_URL`, `SEGREDO_APP`, `CRON_SEGREDO`, `WEBHOOK_SEGREDO`),
Cloud Scheduler (2 jobs), Firebase Hosting e o alerta de orçamento (se `conta_faturamento` for informada).

**Cota do Neon Free (100 CU-hora/mês, 1 GB):** a 0,25 CU isso dá 400 h acordado/mês. Para caber:
- recorrentes só no expediente (`agenda_recorrentes`, padrão a cada 15 min, 7h–19h, seg–sáb);
- conexões ociosas fecham em 1 min (o banco dorme);
- a sincronização de notificações pausa com a aba oculta ou 10 min sem interação.
Se a cota acabar, o front mostra o modal universal de cota até a renovação mensal. Acompanhe em Neon → *Usage*.

Opcionais (adicione o segredo no Secret Manager e a variável no serviço): `RECAPTCHA_SEGREDO`, `EVOLUTION_APIKEY`.

## Migração dos dados (F7)

```bash
FIRESTORE_TOKEN=$(gcloud auth print-access-token) DATABASE_URL=... go run ./cmd/etl-firestore -projeto <id-firestore> -substituir
```

Uma transação; relatório origem × destino; repetível (`-substituir`) para ensaios. Rode logo após o reset da cota do Firestore
(05:00 de Brasília no horário padrão dos EUA). Senhas, histórico de buscas, OS (com histórico) e numeração das OS são preservados.

## Fases

| Fase | Entrega | Status |
|---|---|---|
| F0 | Fundação, compatibilidade RPC, migração do schema, build do front, infra | ✅ |
| F1 | Autenticação, sessões, usuários, cargos, presença, auditoria | ✅ |
| F2 | Pendências (rearquivo/desarquivo, deduplicação, TXT) + dashboard | ✅ |
| F3 | Processos perdidos + POPs 1–4 + verificações | ✅ |
| F4 | Ordens de serviço + recorrentes (Cloud Scheduler) | ✅ |
| F5 | Notificações (sino), ntfy, auditoria | ✅ |
| F6 | WhatsApp (Evolution): webhook idempotente, consultas e avisos | ✅ |
| F7 | ETL Firestore → PostgreSQL | ✅ |
| F8 | PWA (manifest, service worker, offline) | ✅ |
