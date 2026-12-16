# Auditoria do SCOACI

**Data:** dezembro de 2026.

**Escopo:** todo o repositório (Go, SQL, front, scripts, infraestrutura e integrações), cerca de 16 mil linhas de
Go, 6,6 mil de front e 700 de SQL.

**Modo:** só relatório. Nenhum código foi alterado por esta auditoria; cada achado traz a correção sugerida para
decidir e agendar.

## Resumo

O projeto está **bem estruturado e acima da média** em pontos que costumam falhar em sistemas internos:

- **MVC verificado por teste**: o build quebra se uma camada invadir a outra.
- **Nenhum SQL concatenado**: também verificado por teste.
- **Regras críticas no banco**: índices únicos parciais, `CHECK` e gatilhos.
- **Sessão e senha**: sessão com hash do token, PBKDF2 com 600 mil iterações e bloqueio por tentativas.
- **Proteção da porta**: captcha antes do login, CSRF, limite por IP, cabeçalhos de segurança e erro que não vaza
  detalhe interno.
- **LGPD**: avisos externos sem número de processo nem descrição.
- **Cobertura de testes**: cada pacote de model tem teste, e há testes ponta a ponta de segurança (sessão, perfil,
  CSRF, injeção, força bruta).

Os pontos de atenção estão em quatro frentes:

1. **Reprodutibilidade do build e testes de banco que não rodam no deploy** (A1, T1). São os dois itens de
   gravidade **alta**.
2. **Endurecimento da sessão no navegador** (S9, S7, F1): o token fica exposto ao JavaScript, o CSP é permissivo e
   os CDNs não têm versão fixa.
3. **Política de senha e bloqueio** (S1, S2, S3).
4. **Escala futura** (P1, P2, O3, B3): consultas que leem tudo. Estão bem hoje e crescem com os anos.

| Gravidade | Qtde | Significado |
|---|---|---|
| ALTA | 2 | corrigir antes de ampliar o uso |
| MÉDIA | 9 | planejar para os próximos ciclos |
| BAIXA | 17 | melhorias oportunas |
| INFO | 11 | registro / decisão consciente |
| POSITIVO | 1 | boa prática a manter |

## Situação das correções (16/12/2026)

| Item | Situação | O que foi feito |
|---|---|---|
| A1 | ✅ Corrigido | `scripts/dependencias.sh` fixa pgx e goose em versões exatas, confere checksums (`sum.golang.org`) e roda `go mod verify`; usado pela Vercel, Docker, Makefile e CI |
| A2 | ✅ Sem alteração necessária | A documentação atual da Vercel permite 100 crons por projeto no Hobby, cada um uma vez por dia (o caso daqui), com precisão de ±59 min; a janela de 3 h das recorrentes absorve o atraso |
| A3 | ✅ Corrigido | `.dockerignore`, `Makefile` e `Dockerfile` ajustados |
| A4 | 🟡 Parcial | Comentários que citavam Cloud Run/Cloud SQL/Firestore atualizados; os arquivos do caminho Google Cloud continuam como alternativa documentada |
| A5 | ✅ Corrigido | Ver S2 |
| B1 | ⚪ Mantido | Remover a extensão exige migração com risco e não traz ganho; fica para quando houver outra mudança de esquema |
| B2, B3 | ⚪ Decisão da equipe | O que a planilha deve receber e por quanto tempo guardar a auditoria são decisões de gestão documental |
| S1 | ✅ Corrigido | Senha mínima de 8, lista de senhas comuns, diferente do nome |
| S2 | ✅ Corrigido | Senha inicial ou definida pelo ADM é provisória; a sessão só libera `conta.trocarSenha` até a troca (servidor e tela); menu "Trocar minha senha" |
| S3 | ✅ Corrigido | Bloqueio por nome + IP |
| S4 | ⚪ Decisão da equipe | A lista de nomes no login é escolha de usabilidade herdada; trocar por campo livre muda o dia a dia de todos |
| S5 | ✅ Corrigido | Anti-replay do captcha na tabela `captcha_usados`, comum a todas as instâncias |
| S6 | ✅ Corrigido | Caixa com número quebrado é recusada; comentário atualizado |
| S7 | 🔴 Pendente | Exige compilar o Tailwind no build e tirar os scripts inline; é a próxima etapa (ver "Próximos passos") |
| S8 | ✅ Corrigido | `Strict-Transport-Security` em HTTPS, sem `includeSubDomains` |
| S9 | ✅ Corrigido | O token fica só no cookie HttpOnly; o front guarda o marcador `"cookie"` e o RPC se autentica pelo cookie |
| S10 | ✅ Corrigido | `sessaoAtual` não regrava o cookie de quem já o usa |
| S11 | 🟡 Parcial | Cabeçalho `X-Webhook-Segredo` é o caminho preferido; a URL continua aceita por compatibilidade com instâncias já configuradas, com aviso no log |
| P1 | 🟡 Parcial | Gráfico diário limitado ao último ano (totais continuam completos); `perdidos.Listar` mantido (volume pequeno) |
| P2 | ✅ Corrigido | Caixas lidas em faixas contínuas (gaps-and-islands) com busca binária |
| O1 | ✅ Corrigido | Trava por ocorrência + erro sentinela fora da transação; teste com 4 execuções simultâneas |
| O3 | 🔴 Pendente | Paginação das OS fechadas exige mudança na tela de OS |
| N1 | ✅ Corrigido | Canais externos em paralelo com prazo único de 5 s |
| N5 | ✅ Corrigido | Código morto removido |
| F1 | 🟡 Parcial | Chart.js com versão fixa (4.4.1); o SRI depende de baixar os arquivos, o que não foi possível daqui |
| F3 | ✅ Corrigido | Comentários do front atualizados |
| T1 | ✅ Corrigido | CI no GitHub Actions com PostgreSQL 16 e modo estrito `SCOACI_TEST_EXIGIR_PG=1` |
| T2 | ✅ Corrigido | Lista de telas do teste visual completa e passo da troca obrigatória |
| T4 | ✅ Corrigido | `rotasPerfis` declara o perfil de todas as rotas; rota sem perfil reprova o teste |
| P3, O2, N2, N3, N4, N6, I1, B4, T3 | ⚪ Aceitos | Riscos registrados e aceitos no porte atual (ver cada item) |

### Próximos passos

1. **S7 + F1 (SRI):** gerar o CSS do Tailwind no build (CLI standalone, versão e checksum fixos), servir Font
   Awesome e Chart.js pelo próprio binário e remover `'unsafe-eval'` e os domínios de CDN do CSP.
2. **O3:** paginar as OS concluídas na tela de OS.
3. **B2/B3/S4:** decisão da equipe e da gestão documental.

## Prioridade sugerida (ordem de ataque)

1. **A1 + T1**: versionar `go.sum` e criar CI com PostgreSQL. Dá segurança para todas as outras mudanças.
2. **S2 + S1 + S3**: troca obrigatória da senha inicial, senha mínima maior e bloqueio por nome + IP.
3. **S9**: parar de expor o token ao JavaScript (autenticar o RPC pelo cookie `HttpOnly`).
4. **F1 + S7**: fixar versões dos CDNs com SRI ou servir localmente; compilar o Tailwind e apertar o CSP.
5. **N1**: avisos externos em segundo plano.
6. **O1**: o bug latente da OS recorrente.
7. Demais itens BAIXA/INFO conforme oportunidade.

---

## 1. Build, deploy e infraestrutura

### A1 — ALTA — Dependências não fixadas (`go.mod` sem `require`, `go.sum` fora do repositório)

**Onde:** `go.mod`; `scripts/vercel-build.sh` (passo `go mod tidy`); `Dockerfile` (`COPY go.sum`).

**Problema:** o pgx e o goose são resolvidos **no momento do build** pela versão mais recente compatível. Dois
deploys do mesmo commit podem usar bibliotecas diferentes, e uma versão nova com defeito ou comprometida entra em
produção sem revisão (risco de cadeia de suprimentos). O `Dockerfile` copia um `go.sum` que não existe, e o build
por Docker quebra.

**Correção:** rodar `go mod tidy` numa máquina com rede, **commitar `go.mod` e `go.sum`**, trocar o `tidy` do
build por `go mod download && go mod verify` e atualizar dependências de propósito (com o Dependabot, por exemplo).

### A2 — MÉDIA — Crons horários no plano Hobby da Vercel

**Onde:** `vercel.json` (13 agendamentos de seg. a sáb., das 10h às 22h UTC, mais a limpeza).

**Problema:** o plano Hobby restringe crons em frequência e precisão. As OS recorrentes podem não ser geradas no
horário esperado.

**Correção:** conferir no painel da Vercel se as execuções acontecem. Se não, usar um agendador externo (GitHub
Actions `schedule` ou cron-job.org) chamando `GET /interno/cron/...` com `Authorization: Bearer $CRON_SECRET`. A
janela de 3 h de `SlotsDevidos` já tolera atrasos.

### A3 — BAIXA — Arquivos de apoio desatualizados

- `.dockerignore` cita `deploy/data`, que não existe.
- O alvo `deps` do `Makefile` diz gerar `go.sum`, que não é versionado (ver A1).

**Correção:** ajustar junto com A1.

### A4 — INFO — Infraestrutura legada do Google Cloud

**Onde:** `cloudbuild.yaml`, `infra/terraform/`, `firebase.json`, `Dockerfile`, `scripts/importar-firestore.sh`
(id de projeto Firebase fixo como padrão) e comentários em `internal/config` que citam Cloud Run e Firebase.

**Situação:** a produção é Vercel + Neon. O caminho do Google Cloud continua funcional como alternativa, mas
confunde quem chega.

**Correção:** mover para `legado/` com um LEIAME, ou remover. Atualizar os comentários.

### A5 — MÉDIA — Usuário inicial `Administrador` / `1234`

**Onde:** `scripts/vercel-deploy.sh` e a semente do primeiro uso.

**Correção:** ver S2.

---

## 2. Banco de dados

### B1 — BAIXA — Extensão `pg_trgm` criada e não usada

**Onde:** `migrations/00001`.

**Correção:** usar a extensão em buscas por semelhança (por exemplo, no assistente) ou removê-la numa migração.

### B2 — INFO — Tabelas novas fora do espelho

**Onde:** `tt_casos`, `mapa_posicoes`, `setor_pastas`.

**Situação:** `usuario_webpush` fica de fora por design.

**Correção:** decidir se a planilha deve recebê-las; se sim, ligar os gatilhos `espelho_registrar` numa migração.

### B3 — BAIXA — Auditoria sem retenção

**Onde:** tabela `auditoria`, particionada só com a partição `DEFAULT`.

**Problema:** cresce para sempre, e o Neon Free tem 0,5 GB.

**Correção:** partições anuais e uma política (por exemplo, exportar e apagar acima de N anos) no cron de limpeza.

### B4 — INFO — `down` vazio em 00011/00012

**Situação:** as migrações 00011 e 00012 têm `down` = `SELECT 1`. É decisão documentada e aceitável.

---

## 3. Acesso, sessão e segurança

### S1 — MÉDIA — Senha mínima de 4 caracteres

**Onde:** `acesso.SenhaMin`.

**Correção:** 8 ou mais caracteres e recusar senhas comuns (uma lista pequena embutida já basta).

### S2 — MÉDIA — Sem troca obrigatória da senha inicial

**Onde:** primeiro uso do sistema.

**Problema:** o `Administrador/1234` só recebe um modal de aviso no login; nada obriga a trocar.

**Correção:** coluna `senha_temporaria` e redirecionar para a troca de senha antes de liberar o sistema. Aplicar o
mesmo a senhas definidas pelo ADM para outra pessoa.

### S3 — MÉDIA — Bloqueio de login por nome

**Onde:** `acesso.Autenticar`.

**Problema:** cinco erros travam a conta por 15 min **para qualquer origem**. Quem passa do captcha pode deixar o
ADM fora do sistema de propósito, repetindo a cada 15 min.

**Correção:** chave **nome + IP** (ou atraso progressivo), mais um limite global por IP, que já existe no
middleware.

### S4 — BAIXA — Lista de usuários visível após o captcha

**Onde:** seletor de login (herdado do Apps Script).

**Problema:** facilita a enumeração de contas.

**Correção:** campo de texto livre para o nome, se o pessoal aceitar.

### S5 — BAIXA — Anti-replay do captcha em memória

**Onde:** captcha local; o anti-replay fica em memória por instância.

**Problema:** em várias instâncias serverless, um desafio resolvido pode ser reusado em outra dentro de 5 min. O
impacto é pequeno, porque o portão só libera a tela de login.

**Correção:** guardar os desafios usados no banco, com expiração.

### S6 — INFO — Comentário e conversão de caixa

**Onde:** `comum.Caixa`.

**Problema:** o comentário diz "0..12500" (desatualizado), e um valor quebrado como `12.7` vira 12 em silêncio.

**Correção:** atualizar o comentário e recusar números não inteiros.

### S7 — MÉDIA — CSP permissivo

**Onde:** `httpx` (CSP) e `Index.html`.

**Problema:** `script-src` permite `'unsafe-inline'` e `'unsafe-eval'`. O Tailwind vem do "Play CDN", feito para
prototipagem e não para produção.

**Correção:** gerar o CSS do Tailwind no build (CLI standalone, sem Node), mover os scripts inline para arquivos e
remover `unsafe-eval`; depois, usar *nonces* para o que sobrar de inline.

### S8 — BAIXA — HSTS próprio

**Situação:** o sistema não envia `Strict-Transport-Security`. A Vercel envia nos domínios `*.vercel.app`.

**Correção:** se houver domínio próprio, enviar o cabeçalho no middleware de segurança.

### S9 — MÉDIA — Token de sessão exposto ao JavaScript

**Onde:** `ScriptCore` (`Sessao`), `ScriptStorage` e os argumentos do RPC.

**Problema:** o cookie é `HttpOnly`, mas o token também volta no login e fica em `sessionStorage` (`sca_token`) e,
com "lembrar", em `localStorage` / cookie não `HttpOnly` (`sca_rt`). Vai nos argumentos de cada RPC. Um XSS
(facilitado por S7) lê o token e sequestra a sessão.

**Correção:** autenticar o RPC **só pelo cookie** (o servidor já o recebe), parar de devolver o token ao front e
fazer o "lembrar de mim" com um cookie `HttpOnly` de 30 dias.

### S10 — BAIXA — Cookie regravado sem validade

**Onde:** `sessaoAtual`.

**Problema:** o cookie é regravado sem `MaxAge`, e o "lembrar" passa a depender do `localStorage` (ver S9).

**Correção:** preservar a validade original.

### S11 — BAIXA — Segredo do webhook na URL

**Onde:** webhook do WhatsApp (`?segredo=`).

**Problema:** URLs vão para logs de proxies.

**Correção:** aceitar só o cabeçalho.

---

## 4. Regras de negócio e desempenho

### P1 — BAIXA — Consultas que leem tudo

**Onde:** `perdidos.Listar` e `pendencias.ConcluidosPorDia`.

**Problema:** `Listar` carrega todas as buscas e corta em 300 depois de ordenar em Go. `ConcluidosPorDia` agrega
toda a história a cada recálculo do dashboard.

**Correção:** filtrar e limitar no SQL; limitar o período do gráfico.

### P2 — BAIXA — Tabela de caixas inteira em toda gravação

**Onde:** `caixas.CaixasExistentes`.

**Problema:** lê cerca de 12,6 mil linhas a cada registro ou edição de perdido.

**Correção:** consultar só as caixas do plano (`WHERE numero = ANY($1)`).

### P3 — INFO — Caches e limitadores por instância

**Situação:** o cache de 15 s do dashboard e os limitadores valem por instância. É aceitável no porte atual.

### O1 — BAIXA (bug latente) — OS recorrente em corrida

**Onde:** `ordens.Abrir`.

**Problema:** trata a violação de `ocorrencia_chave` devolvendo `nil` **dentro da transação**. No PostgreSQL, depois
de um erro a transação fica abortada: o `COMMIT` vira `ROLLBACK`, e o driver devolve erro. Só acontece se duas
execuções gerarem a mesma recorrente ao mesmo tempo; o cron registraria um erro falso.

**Correção:** `INSERT ... ON CONFLICT (ocorrencia_chave) DO NOTHING RETURNING id` (sem linha = já existia) ou
`SAVEPOINT` antes do insert.

### O2 — INFO — Colunas montadas a partir de chaves de mapa

**Onde:** `ordens.Transicionar`, que monta `coluna = $n` a partir das chaves de `Campos`.

**Situação:** hoje as chaves são constantes do controller, então é seguro.

**Correção:** validar contra uma lista permitida, para não depender dessa disciplina.

### O3 — BAIXA — Listagem de OS lê muito

**Onde:** `ordens.carregar`.

**Problema:** lê as OS abertas, mais 1000 fechadas, mais todos os eventos delas, a cada listagem.

**Correção:** paginar as fechadas e carregar os eventos sob demanda.

---

## 5. Notificações, espelho e integrações

### N1 — MÉDIA — Avisos externos dentro da requisição do usuário

**Onde:** `notificacoes.Notificar`, que é síncrono (gravação + ntfy + WhatsApp + Web Push, cada canal com até 8 s).

**Problema:** um provedor lento deixa a ação do usuário lenta.

**Correção:** gravar a notificação (rápido) e enviar os canais externos numa fila processada em segundo plano ou
pelo cron.

### N2 — BAIXA — Transação aberta durante o envio à planilha

**Onde:** `espelho.despacharLote`.

**Problema:** a transação fica aberta (com trava) durante o POST ao Apps Script, até 90 s.

**Correção:** marcar o lote como "em envio" com prazo, enviar fora da transação e apagar ao confirmar.

### N3 — INFO (LGPD) — Dados pessoais na planilha

**Situação:** a planilha espelho recebe números de processo, nomes de servidores e descrições de OS.

**Correção:** manter compartilhamento restrito e registrar a planilha no inventário de dados.

### N4 — INFO — Espelho depois da resposta, em serverless

**Situação:** a instância pode congelar depois da resposta. A fila está no banco, então isso só atrasa o envio.

### N5 — BAIXA — Código morto

**Onde:** `var _ = fmt.Sprintf` em `notificacoes.go`.

**Correção:** remover o import sem uso.

### N6 — INFO — ntfy.sh público

**Situação:** o segredo é o tópico aleatório de 128 bits, e os textos não têm dados pessoais. Está ok.

### I1 — INFO — Apps Script anônimo

**Situação:** o Apps Script da planilha está publicado para "qualquer pessoa, anônimo" e executa como o dono. A
proteção é o segredo no corpo da chamada.

**Correção:** manter o segredo forte e trocá-lo se vazar.

---

## 6. Front-end

### F1 — MÉDIA — CDNs sem versão fixa e sem SRI

**Onde:** `Index.html` (Chart.js sem versão no jsdelivr, Tailwind Play CDN, Font Awesome 6.0.0).

**Problema:** uma versão nova com defeito, ou um CDN comprometido, afeta o sistema todo.

**Correção:** fixar versões com `integrity`, ou servir os arquivos pelo próprio binário (`web/public`).

### F2 — POSITIVO — Cuidados contra XSS

Os modais usam `textContent`, e os templates usam `esc()` para texto do usuário.

### F3 — BAIXA — Comentários desatualizados no front

**Onde:** `Cota` cita o "Firestore plano gratuito"; `ScriptStorage` cita o iframe do Apps Script.

**Correção:** atualizar os comentários.

---

## 7. Testes e qualidade

### T1 — ALTA — Testes de banco pulam no deploy

**Onde:** `testsupport.Banco` faz `t.Skip` sem PostgreSQL.

**Problema:** o build da Vercel não tem banco de testes, então o `go test ./...` do deploy roda só os testes puros:
um erro de regra de banco passa despercebido. Não há CI.

**Correção:** um workflow do GitHub Actions com o serviço `postgres:16`, rodando `go test ./...` em todo push e
pull request. O teste deve **falhar** (não pular) quando `SCOACI_TEST_PG` estiver definida.

### T2 — BAIXA — Testes visuais desatualizados

**Problema:** as referências não estão versionadas, e a lista de telas não tem Caixas, Mapa, Temporalidade nem
Casos.

### T3 — INFO — Front sem testes de unidade em JS

**Situação:** o front é coberto pelos testes ponta a ponta em Go e pelo teste visual. Se o front crescer, vale
considerar testes de JS.

### T4 — BAIXA — Teste de perfis cobre só as rotas herdadas

**Onde:** `TestSegurancaPerfisEmTodasAsRotas` percorre o mapa fixo `rotasGAS`.

**Problema:** rotas criadas depois da migração (`caixas.*`, `mapa.*`, `tt.*`, `perdidos.reprocurar`...) não entram
nesse teste. A sessão continua garantida pelo despachante do RPC, que valida o token de toda rota não pública, mas
um perfil errado (`SoAdmin` esquecido) só é pego se houver um teste específico.

**Correção:** percorrer `api.Rotas()` e exigir que **toda** rota registrada esteja num mapa de perfis esperados. O
teste falha quando aparece uma rota sem perfil declarado.
