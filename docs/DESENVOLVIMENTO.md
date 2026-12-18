# Guia de desenvolvimento — SCOACI

Guia prático para quem vai manter ou evoluir o SCOACI: instalar, rodar, testar e publicar. Leia as seções 1 a 4
antes da primeira alteração.

Leituras complementares:

- **[Manual do desenvolvedor](manual/README.md)**: o código explicado arquivo por arquivo, bloco a bloco, com o
  porquê de cada decisão.
- **[Apostila Go + front-end](APOSTILA.md)**: curso com exemplos deste código e exercícios.
- **[Auditoria](AUDITORIA.md)**: pontos de atenção conhecidos e correções sugeridas.

- [1. Visão geral](#1-visão-geral)
- [2. Ambiente local](#2-ambiente-local)
- [3. Estrutura do repositório](#3-estrutura-do-repositório)
- [4. Regras da arquitetura (MVC)](#4-regras-da-arquitetura-mvc)
- [5. Back-end: como fazer](#5-back-end-como-fazer)
- [6. Banco de dados e migrações](#6-banco-de-dados-e-migrações)
- [7. Front-end](#7-front-end)
- [8. Testes](#8-testes)
- [9. Configuração (variáveis de ambiente)](#9-configuração-variáveis-de-ambiente)
- [10. Deploy e operação](#10-deploy-e-operação)
- [11. Integrações](#11-integrações)
- [12. Segurança e LGPD no dia a dia](#12-segurança-e-lgpd-no-dia-a-dia)
- [13. Convenções](#13-convenções)
- [14. Problemas comuns](#14-problemas-comuns)

---

## 1. Visão geral

| Camada | Tecnologia |
|---|---|
| Servidor | Go 1.24 (`net/http`, `database/sql`), um único binário (`cmd/server`) |
| Banco | PostgreSQL 16 (Neon em produção), driver `pgx`, migrações com `goose` |
| Front | SPA em HTML/JS puro com Tailwind (CDN), Font Awesome, Chart.js e IBM Plex — veio do Apps Script |
| Hospedagem | Vercel (runtime Go, região `gru1`) + Neon; alternativa pronta em Google Cloud (`infra/terraform`) |
| Integrações | Google Sheets (Apps Script), Web Push, ntfy, WhatsApp via Evolution API (opcional) |

O front conversa com o servidor por **RPC**: `POST /api/rpc/{funcao}` com o mesmo envelope do Apps Script
(`{ ok, code, message, data }`). A função principal é `api(token, rota, dados)`, que despacha para as rotas
(`os.listar`, `caixas.salvar`, …) registradas nos controllers.

## 2. Ambiente local

Pré-requisitos: **Go 1.24+**, **PostgreSQL 16** (ou Docker) e, para os testes visuais, Python 3 + Playwright + Chrome.

```bash
cp .env.example .env          # valores só de desenvolvimento
make deps                     # baixa pgx e goose nas versões fixas (scripts/dependencias.sh)
docker compose up banco -d    # PostgreSQL local na porta 5432
make migrar                   # aplica as migrações
make run                      # http://localhost:8080
```

Atalhos úteis do `Makefile`:

| Comando | O que faz |
|---|---|
| `make web` | Monta o front (`web/dist` e a página protegida embutida) a partir de `web/src` |
| `make test` | Todas as suítes |
| `make arquitetura` / `make seguranca` / `make integracao` / `make visual` | Suítes isoladas (seção 8) |
| `make local` | Banco + migração + servidor em containers |

**Primeiro acesso:** com a tabela de usuários vazia, o servidor cria `Administrador` com senha `1234`, marcado
para troca obrigatória: no primeiro login só a troca de senha é liberada (rota `conta.trocarSenha`).

**Sem internet para baixar dependências?** Compile e teste com `-tags semdriver`: usa o driver mínimo de testes
(`internal/testsupport/pgmini`) no lugar do `pgx` — `go build -tags semdriver ./...` e `go test -tags semdriver ./...`.

## 3. Estrutura do repositório

```
cmd/
  server/          binário principal: servir | migrar up|down|status | versao
  buildweb/        monta o front (o que o HtmlService do Apps Script fazia)
  etl-firestore/   migração única Firestore → PostgreSQL (histórico)
internal/
  aplicacao/       composição: liga config, banco, controllers, middlewares (igual em produção e nos testes)
  config/          leitura das variáveis de ambiente
  controller/      entrada RPC/HTTP, validação, permissão, orquestração
  model/<domínio>/ regras de negócio + SQL parametrizado
  view/            presenters (Model → JSON do front), SVG do captcha, páginas embutidas
  rpc/             contrato RPC compatível com google.script.run
  platform/        httpx (envelope, middlewares, CSP, limites), database, logging, webpush
  webapp/          entrega dos arquivos estáticos
  webbuild/        includes, injeções e saídas do front
  testsupport/     banco de teste descartável, driver pgmini, fábricas
  health/          /healthz e /readyz
migrations/        migrações SQL (goose), numeradas
web/
  src/             front da SPA (Index, View*, Script*, Style)
  transporte/      scripts injetados pelo buildweb (transporte fetch, portão, sessão, PWA)
  public/          manifest, service worker, ícones, página offline
  tt/              Tabela de Temporalidade: origem/ (sincronizada do repositório da tabela) e ponte/ (tema/sessão)
integracoes/
  planilha/        Apps Script da planilha espelho (+ LEIAME)
testes/
  arquitetura/     regras do MVC e manifesto de hashes do front
  visual/          testes com navegador real
infra/terraform/   alternativa Google Cloud
scripts/           build/deploy na Vercel, importação
docs/              este manual
```

Domínios em `internal/model`: `acesso` (usuários, cargos, senhas, sessões, bloqueio), `pendencias`
(rearquivo/desarquivo), `perdidos` (plano de POPs e verificações), `caixas` (caixas e setores), `ordens`
(OS, recorrentes, comentários), `dashboard`, `notificacoes` (sino, ntfy, Web Push), `espelho` (planilha),
`auditoria`, `seguranca` (captcha, segredos), `whatsapp`, `comum` (validações compartilhadas), `erros`.

## 4. Regras da arquitetura (MVC)

Conferidas automaticamente em `testes/arquitetura` — o build falha se forem quebradas:

1. **Model** não importa controller, view nem nada de HTTP. Todo SQL mora aqui.
2. **Controller** e **View** não têm SQL.
3. **SQL sempre parametrizado** (`$1, $2…`). Nada de concatenar valores em consultas.
4. **View** só transforma dados do Model no JSON que o front espera (nomes de campo do front, ids como texto).
5. Arquivos de `web/src` têm o hash registrado em `testes/arquitetura/testdata/gas_front.sha256` (seção 7.4).

Erros de regra de negócio: `erros.Novo(erros.Codigo, "mensagem para o usuário")`. O envelope e o código HTTP
são resolvidos pela plataforma; erro inesperado vira `ERRO_INTERNO` sem detalhes para o cliente (o detalhe vai para o log).

## 5. Back-end: como fazer

### 5.1 Nova rota RPC

```go
// internal/controller/<domínio>.go
func (a *App) registrarCaixas(api *rpc.Servidor) {
	api.RegistrarRota("caixas.listar", rpc.Rota{Fn: a.caixasListar})                // qualquer perfil logado
	api.RegistrarRota("caixas.salvar", rpc.Rota{Fn: a.caixasSalvar, SoAdmin: true}) // só ADM
}

func (a *App) caixasSalvar(c *rpc.Chamada) (rpc.Resultado, error) {
	var d struct{ Numero int `json:"numero"` }
	if err := c.Decodificar(&d); err != nil {
		return rpc.Resultado{}, err
	}
	// valida → chama o Model → audita → devolve a View
	a.auditar(c.Ctx(), c.Sessao.Nome, "CAIXAS", "Salvou a caixa ...")
	return rpc.Resultado{Dados: view.Caixa(...), Mensagem: "Caixa salva."}, nil
}
```

- Permissão **sempre** no servidor (`SoAdmin`, ou regra explícita no controller/model). Esconder botão no front é só conforto.
- A sessão (`c.Sessao`) vem do servidor; nunca confie em nome ou cargo enviados pelo cliente.
- Toda ação que altera dados gera **auditoria**. Para lotes, use `auditarProcessos` para registrar quais processos foram enviados.
- Avisos: `a.Notif.Notificar(ctx, notificacoes.Evento{...})`. Destinos são cargos; `"@Nome"` é aviso pessoal.

### 5.2 Transações e concorrência

Operações que leem e gravam o mesmo dado usam transação (`database.Transacao`) e, quando há disputa,
bloqueio de linha ou advisory lock. Deduplicação de pedidos, verificação de caixa em perdidos e transições
de OS já seguem esse padrão — copie de lá.

### 5.3 Rotinas agendadas

`/interno/cron/recorrentes` e `/interno/cron/limpeza` exigem `Authorization: Bearer <CRON_SECRET>`.
Na Vercel, os horários estão em `vercel.json` (`crons`). As recorrentes também são verificadas durante o uso do sistema.

## 6. Banco de dados e migrações

- Esquema `scoaci` (o `search_path` do banco é fixado na migração 00002).
- Migrações em `migrations/NNNNN_descricao.sql`, formato goose (`-- +goose Up` / `-- +goose Down`).
- **Toda migração nova começa com** `SET LOCAL search_path = scoaci, public;` logo após `-- +goose Up`
  (numa instalação do zero, o `search_path` do banco só vale para sessões novas).
- Nunca altere uma migração já aplicada em produção: crie uma nova.
- Em produção, a migração roda no build da Vercel (`scripts/vercel-build.sh`) antes de publicar o binário.
  Se falhar, o deploy não acontece e a versão anterior continua no ar.

**Tabela nova que deve aparecer na planilha espelho:** crie os gatilhos (veja `00007_os_comentarios.sql`)

```sql
CREATE TRIGGER espelho_x   AFTER INSERT OR UPDATE OR DELETE ON x FOR EACH ROW EXECUTE FUNCTION espelho_registrar('id');
CREATE TRIGGER espelho_t_x AFTER TRUNCATE ON x FOR EACH STATEMENT EXECUTE FUNCTION espelho_registrar('');
```

e registre a tabela em `internal/model/espelho/espelho.go` (`Tabelas`). **Tabelas com credenciais ou dados de
contato não vão para o espelho** (senhas, sessões, inscrições de push, telefones, segredos).

## 7. Front-end

### 7.1 Como a página é montada

`cmd/buildweb` lê `web/src/Index.html`, resolve os `include()` e injeta os scripts de `web/transporte`:

- `web/dist/index.html` — página **pública** (portão + login), sem as telas internas.
- `internal/view/paginas/gerado/app.html` — página **completa**, embutida no binário e entregue em `/app` só com sessão válida.

Rode `make web` (ou `go run ./cmd/buildweb`) depois de mexer em `web/`. As saídas não são versionadas.

### 7.2 Convenções do JavaScript

| Use | Para |
|---|---|
| `Api.chamar(rota, args, { sucesso, silencioso })` | Chamar o servidor (loading, deduplicação, tratamento de erro) |
| `Modal.confirmar(msg, { textoOk, perigo })` → `Promise<boolean>` | Confirmações (nunca `confirm`/`alert`) |
| `Modal.aviso / erro / permissao` | Mensagens |
| `esc(texto)` | **Todo** texto vindo do servidor que vai para `innerHTML` |
| `$(id)` | `document.getElementById` |
| `Views.<tela> = { aoAbrir() {} }` + `navegarPara('<tela>')` | Telas da SPA |
| `Sessao.ehAdm()` | Mostrar/esconder controles (a permissão real é no servidor) |
| `Tema.cor('nome')` | Cores de gráficos/canvas conforme o tema |

Camadas (z-index): telas e modais de operação `z-50` < loading `100` < confirmação/avisos `110` < toasts `120` < portão `200`.

### 7.3 Nova tela

1. `web/src/ViewX.html` com `<section id="view-x" class="hidden">…</section>` e `web/src/ScriptX.html` com `Views.x = { aoAbrir() {…} }`.
2. Inclua os dois em `Index.html` (junto dos demais `include`).
3. Acrescente `X` à expressão `reScriptApp` em `internal/webbuild/webbuild.go` (scripts que só existem na área logada).
4. Botão no menu: `id="btn-x"` e `onclick="navegarPara('x')"`.
5. Registre os hashes (7.4).

### 7.4 Manifesto de hashes do front

`testes/arquitetura/testdata/gas_front.sha256` guarda o SHA-256 de cada arquivo de `web/src`. Isso obriga
toda mudança no front a ser **intencional e revisada**. Depois de alterar:

```bash
cd web/src && sha256sum ARQUIVO.html   # copie o hash para a linha do arquivo no manifesto
```

Arquivo novo: acrescente a linha (o manifesto é ordenado pelo nome).

### 7.5 Temas e identidade visual

- Tema **claro** (padrão) e **escuro**, escolhidos em `html[data-tema]` e salvos no cookie `sca_tema`.
- As views usam classes Tailwind; `web/src/Style.html` recolore essas classes por tema e define as variáveis
  (`--logo-*`, `--g-*` dos gráficos, `--bdg-*` dos selos, `--toast-*`). Para cor nova, crie a variável nos dois temas.
- Paleta da marca: marinho `#0B1730`, azul `#1F3A68`, dourado `#C9A227`, papel `#F6F4EE`; fonte IBM Plex Sans/Mono.
- O logo é SVG inline com classes `l-fundo`, `l-pasta`, `l-ouro` (cores pelo tema). Ícones do app em `web/public/icones`.
- Font Awesome está na versão **6.0**: confira se o ícone existe nessa versão antes de usar.

### 7.6 PWA e service worker

`web/public/sw.js` nunca guarda `/app`, `/api` ou `/interno` em cache. Ao mudar o service worker, **aumente `VERSAO`**.
Ele também recebe os avisos Web Push (`push`, `notificationclick`).

## 8. Testes

| Suíte | Comando | Cobre |
|---|---|---|
| Tudo | `make test` | Todas abaixo |
| Arquitetura | `make arquitetura` | Regras do MVC, SQL só no model e parametrizado, manifesto do front |
| Integração | `make integracao` | Models contra PostgreSQL real (concorrência, POPs, OS, sessões, espelho, push) |
| Segurança | `make seguranca` | Captcha, `/app` protegido, cookies, CSRF, perfis em todas as rotas, força bruta, injeção, cabeçalhos |
| Ponta a ponta | (em `make test`) | Jornadas completas pela mesma montagem de produção |
| Visual | `make visual` | Navegador real; servidor rodando com `CAPTCHA_RESPOSTA_TESTE=TESTE` |

Os testes de integração criam **um banco descartável por teste** no PostgreSQL indicado por `SCOACI_TEST_PG`
(padrão: `host=/tmp port=5499 user=postgres`). Sem PostgreSQL disponível, eles são **pulados** (aparecem como
`SKIP` com `go test -v`) — não confunda "passou" com "foi pulado".

```bash
SCOACI_TEST_PG="host=localhost port=5432 user=postgres password=postgres" go test -count=1 ./...
```

Dados de teste são **sempre fictícios** (seção 12).

## 9. Configuração (variáveis de ambiente)

Nunca coloque valores reais no repositório. Em produção, configure no painel da Vercel (ou Secret Manager no Google Cloud).

| Variável | Obrigatória | Uso |
|---|---|---|
| `DATABASE_URL_UNPOOLED` / `DATABASE_URL` | sim | Conexão com o PostgreSQL (a direta é preferida). Alternativa: `DB_HOST`, `DB_USER`, `DB_PASS`, `DB_NAME`, `DB_SSLMODE` |
| `AMBIENTE` | — | `desenvolvimento`, `homologacao` ou `producao`. Padrão: segue o `VERCEL_ENV` (production → producao, preview → homologacao), senão desenvolvimento |
| `SEGREDO_APP` | — | HMAC do captcha/portão. Se ausente em produção, é gerado e guardado no banco |
| `CRON_SECRET` | para cron | Autoriza as rotinas agendadas (a Vercel envia no `Authorization`) |
| `CAPTCHA_PROVEDOR` | — | `local` (padrão) ou `recaptcha` (com `RECAPTCHA_SITE_KEY` e `RECAPTCHA_SEGREDO`) |
| `CAPTCHA_RESPOSTA_TESTE` | **nunca em produção** | Resposta fixa do captcha, só para testes automatizados |
| `ESPELHO_URL`, `ESPELHO_SEGREDO` | para a planilha | Web App do Apps Script e segredo compartilhado; sem eles o espelho fica desligado |
| `LINK_SITE` | — | Endereço público (links nos avisos) |
| `NTFY_URL` | — | Servidor ntfy (padrão `https://ntfy.sh`) |
| `EVOLUTION_URL`, `EVOLUTION_APIKEY`, `EVOLUTION_INSTANCIA`, `WEBHOOK_SEGREDO` | para WhatsApp | Integração opcional com a Evolution API |
| `GEMINI_API_KEY` | para o assistente | Chave do **Google AI Studio** (plano grátis): o Gemini é o provedor **principal** do assistente da Tabela de Temporalidade |
| `GEMINI_MODELO`, `GEMINI_MODELO_RESERVA`, `GEMINI_RACIOCINIO`, `GEMINI_API_URL` | — | Modelo principal (`gemini-3.8-flash`), segundo modelo do Gemini (`gemini-3.5-flash-lite`), raciocínio (`low`, o mínimo do Gemini 3) e endpoint compatível com a OpenAI |
| `LLM_API_KEY` | para o assistente | Chave da **Groq**, a **reserva**: atende quando o Gemini está sem cota, pede espera ou falha. Com só uma das duas chaves o assistente funciona com ela; sem nenhuma, fica desligado e a tabela funciona só com a pesquisa local |
| `LLM_API_URL`, `LLM_MODELO`, `LLM_MODELO_RESERVA`, `LLM_RACIOCINIO`, `LLM_LIMITE_HORA` | — | Reserva (padrão `https://api.groq.com/openai/v1`), modelo (`openai/gpt-oss-20b`), modelo reserva, esforço de raciocínio (`low`) e perguntas por usuário por hora (30, vale para o assistente todo) |
| `PROXIES_CONFIAVEIS` | — | Quantos proxies confiáveis contar no `X-Forwarded-For` |
| `DB_MAX_CONEXOES`, `HTTP_TIMEOUT_SEG`, `LOG_LEVEL`, `FUSO`, `PORT`, `WEB_DIR` | — | Ajustes finos |

Chaves geradas automaticamente e guardadas no banco (tabela `segredos_sistema`): segredo do app (quando não
configurado) e chave VAPID do Web Push. Não exporte essa tabela.

## 10. Deploy e operação

**Vercel (atual):** cada push em `main` gera um deploy de produção. O build (`scripts/vercel-build.sh`) faz:
front → dependências → `go vet` + testes → **migração** (só em produção) → binário. Qualquer falha cancela o deploy.

- Saúde: `GET /healthz` (processo vivo) e `GET /readyz` (banco acessível, com a versão do build).
- Logs: painel da Vercel → *Logs* (JSON estruturado, com `request_id`).
- Variáveis novas: *Settings → Environment Variables* e depois *Redeploy*.
- Trabalhe em branch e abra PR para mudanças grandes; `main` é produção.

**Neon (plano Free):** o banco "dorme" quando ninguém usa; a primeira requisição depois disso demora um pouco
mais. Acompanhe o consumo em Neon → *Usage*.

**Google Cloud (alternativa):** `infra/terraform` cria Cloud Run, Secret Manager, Cloud Scheduler e Firebase Hosting;
o mesmo binário roda sem mudanças.

## 11. Integrações

| Integração | Onde | Observações |
|---|---|---|
| Planilha espelho | `internal/model/espelho`, `integracoes/planilha` | Fila no banco preenchida por gatilhos; envio em lote para o Web App; edições permitidas voltam (lista fechada de tabelas e colunas). Ativação no `LEIAME.md` da pasta. |
| Web Push | `internal/platform/webpush`, `internal/model/notificacoes/webpush.go`, `web/public/sw.js` | VAPID + criptografia aes128gcm (RFC 8291/8292) só com a biblioteca padrão. Só aceita endpoints dos serviços oficiais de push (evita SSRF). |
| ntfy | `internal/model/notificacoes` | Tópico secreto por usuário. |
| WhatsApp | `internal/model/whatsapp` | Webhook idempotente; responde só a números cadastrados. Opcional. |
| Tabela de Temporalidade | `web/tt`, `internal/controller/temporalidade.go`, `internal/model/temporalidade`, `internal/platform/llm` | Ver 11.1. |

### 11.1 Tabela de Temporalidade

A tabela (Decreto n. 4.999/2025) tem repositório próprio,
[TabelaDeTemporalidade](https://github.com/Vilacio-Cordeiro-JR/TabelaDeTemporalidade), que continua sendo a fonte do
conteúdo e da interface. No SCOACI ela vira a tela **Temporalidade**:

- `web/tt/origem/` é uma **cópia sincronizada** daquele repositório (página, scripts, estilo, JSONs da árvore e do
  glossário e os prompts do assistente). Não edite à mão: rode `scripts/sincronizar-temporalidade.sh [ref]` e faça
  commit. O script aceita o formato atual (arquivos na raiz) e o em camadas (`view/`, `content/`, `agent/`), troca o
  endereço do assistente para o backend do SCOACI e grava a origem em `ORIGEM.txt`.
- `web/tt/ponte/` é a adaptação ao SCOACI: aplica o tema (cookie `sca_tema` e mensagens da tela principal), esconde a
  barra própria da tabela quando embutida e avisa a tela principal se a sessão cair.
- O servidor entrega tudo em `/app/temporalidade/` (embutido no binário): a página só com sessão válida; os demais
  arquivos com o cookie de sessão, ETag e gzip (a árvore de 1,2 MB trafega com ~150 KB e depois só revalida).
- O assistente (`/app/temporalidade/agente`) é a porta para Go de `api/agente.js`: exige sessão, mesma origem e corpo
  JSON, tem limite por usuário por hora e a chave fica só no servidor. Os logs guardam só usuário e modo, nunca a pergunta.
- **Memória do assistente** (`internal/model/temporalidade/casos.go`, tabela `tt_casos`, migração 00013): os botões
  Certo/Errado de cada resposta (ponte, `POST /app/temporalidade/feedback`, sem chamar a IA) gravam casos PENDENTES;
  o arquivista (Supervisor/ADM) aprova, corrige ou rejeita na tela *Casos do assistente* (RPC `tt.casos*`). Regras:
  código precisa existir na tabela com o mesmo nome; acerto óbvio é descartado; descrição equivalente com a mesma
  tipologia só soma confirmação; correção que contradiz um aprovado o devolve para revisão; 20 marcações por
  usuário/hora. A cada pergunta, até 4 aprovados parecidos (correções primeiro) vão para o contexto da IA, junto
  com as linhas da tabela das tipologias deles; a resposta devolve `casos` e o painel mostra em qual se baseou.
- O site público da tabela segue no ar só para consulta; o assistente dele fica desligado sem `GEMINI_API_KEY`/`LLM_API_KEY` naquele projeto da Vercel.

## 12. Segurança e LGPD no dia a dia

Regras que valem para **toda** alteração (detalhes em [SECURITY.md](../SECURITY.md)):

1. **Nenhum dado real no repositório.** Testes, exemplos, migrações e capturas de tela usam nomes, processos e números
   fictícios. Importações de dados reais são feitas direto no banco, nunca por arquivo versionado.
2. **Nenhum segredo no repositório**: nem em código, nem em `.env`, nem em comentário. O `.env` está no `.gitignore`.
   Se um segredo vazar, **troque-o** (apagar o commit não basta).
3. **Avisos fora do site** (Web Push, ntfy, WhatsApp) **não levam número de processo nem descrição de OS**.
4. **Logs**: não registre senhas, tokens, corpo de requisições nem dados pessoais além do necessário.
5. **Permissão no servidor** em toda rota nova; teste o acesso negado.
6. **SQL parametrizado** e `esc()` em todo texto do servidor que vai para `innerHTML`.
7. **Novo dado pessoal?** Atualize o inventário em `SECURITY.md` e decida se ele pode ir para a planilha espelho.

## 13. Convenções

- Código, mensagens, comentários e commits em **português (pt-BR)**. Datas `dd/mm/aaaa hh:mm`, fuso `America/Sao_Paulo`.
- Nomes de domínio do arquivo: processo é `NÚMERO/ANO`; caixa `0` é a caixa sequencial.
- Commits no formato `tipo(escopo): descrição` — `feat`, `fix`, `docs`, `refactor`, `test`, `chore`.
- `gofmt` e `go vet` limpos antes do commit.
- Mudou o comportamento para o usuário? Atualize o **manual do usuário** (`web/src/ViewManual.html`).

## 14. Problemas comuns

| Sintoma | Causa provável |
|---|---|
| `TestFrontOriginalIntocado` falhou | Um arquivo de `web/src` mudou e o manifesto de hashes não foi atualizado (7.4). |
| Botão não faz nada e não há erro no console | Comparação de id como texto × número no front: ids vão como **texto** nas views. |
| `relation ... does not exist` numa migração | Faltou `SET LOCAL search_path = scoaci, public;` no início da migração. |
| Tudo passa localmente, mas nada foi testado | PostgreSQL de teste fora do ar: os testes de integração foram pulados (`go test -v` mostra `SKIP`). |
| Ícone não aparece | Não existe na versão 6.0 do Font Awesome. |
| Mudança no front não aparece | Rode `make web`; no navegador, Ctrl+Shift+R. Mudou o `sw.js`? Aumente `VERSAO`. |
