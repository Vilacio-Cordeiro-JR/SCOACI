# 1. Visão geral e arquitetura

## 1.1 O que é o SCOACI

O **Sistema de Controle Operacional de Arquivo Corrente e Intermediário** controla o arquivo da Prefeitura de
Bertioga:

- **filas** de rearquivo e desarquivo;
- **processos perdidos**, com plano de busca, reprocura e relatório em PDF;
- **cadastro de caixas** e setores;
- **mapa do arquivo**, com a planta dos andares e os setores em cada estante;
- **Ordens de Serviço**, inclusive as recorrentes;
- **notificações**: no sino do site, no celular (ntfy) e no aparelho (Web Push);
- **Tabela de Temporalidade**, com assistente de classificação e memória validada;
- **auditoria** de todas as ações;
- **espelho** do banco no Google Sheets.

Nasceu em Google Apps Script + Firestore e foi migrado para **Go + PostgreSQL**. O front e o formato das respostas
foram mantidos, para o usuário não perceber a troca.

## 1.2 Tecnologias e por que cada uma

| Tecnologia | Uso | Por quê |
|---|---|---|
| **Go 1.24** (só biblioteca padrão, mais pgx e goose) | servidor | binário único e estático, rápido para iniciar (bom para serverless), tipagem forte, ótima biblioteca padrão de HTTP, criptografia e testes; quase nenhuma dependência externa para manter |
| **PostgreSQL 16 (Neon)** | banco | relacional com transações, `CHECK`, chaves estrangeiras, índices parciais e gatilhos: as regras de integridade ficam no banco; plano gratuito que "dorme" sem uso |
| **Vercel** (região `gru1`) | hospedagem | deploy a cada push, HTTPS, cron, integração com o Neon; gratuito no porte atual |
| **HTML + Tailwind + JS sem framework** | front | herdado do Apps Script; nenhuma etapa de build de JS para manter |
| **goose** | migrações | SQL puro versionado, aplicado no deploy |
| **slog (JSON)** | logs | estruturados, filtráveis por campo |

## 1.3 Camadas (MVC) e dependências

```
cmd/server ──► internal/aplicacao (raiz de composição)
                    │
                    ├── internal/controller  ── recebe, valida, autoriza, chama Model, formata com View
                    │        │
                    │        ├── internal/rpc            (protocolo do front: /api/rpc/{função})
                    │        ├── internal/view           (presenters JSON, captcha SVG, página protegida)
                    │        └── internal/model/*        (REGRAS + SQL)
                    │                 └── internal/platform/database (pool, transação, travas)
                    └── internal/platform/{httpx,logging,llm,webpush}  (técnico, sem regra de negócio)
```

As regras de quem pode importar quem são **testadas** (`testes/arquitetura`):

- model não conhece HTTP;
- view não acessa banco;
- controller não tem SQL.

**Por que separar assim:** cada mudança tem um lugar óbvio. Regra de negócio vai no model e é testada sem servidor;
mudança de tela vai na view ou no front.

## 1.4 O caminho de uma ação (exemplo: confirmar um rearquivo)

1. O usuário clica em "Confirmar". O front chama
   `Api.chamar('pendencias.confirmar', {id: 42})` (`ScriptDashboard` → `ScriptCore`).
2. O `ScriptTransporte` faz `POST /api/rpc/api` com `{"args":[token,"pendencias.confirmar",{"id":42}]}`, mais os
   cabeçalhos `X-Requested-With: scoaci` e o cookie de sessão.
3. Os **middlewares** (`aplicacao.Handler`) atribuem o id da requisição, recuperam *panic*, registram o log, aplicam
   cabeçalhos de segurança, o limite por IP, a checagem CSRF e o limite de corpo.
4. O **RPC** (`rpc.despachar`) valida o token → sessão (`acesso.ValidarSessao`), confere `SoAdmin` e chama o
   controller.
5. O **controller** (`pendenciasConfirmar`) decodifica, chama o **model** `pendencias.Confirmar` (um `UPDATE ...
   WHERE status='pendente'`), audita, invalida o cache do dashboard e devolve a fila atualizada pela **view**.
6. A resposta volta no envelope `{ok, code, message, data}`; o front mostra o modal e redesenha a fila.
7. Depois da resposta, `espelharAposEscrita` manda a fila do espelho para a planilha em segundo plano.

## 1.5 Decisões de projeto (e o motivo)

- **Compatibilidade total com o front antigo** (RPC + envelope): a migração foi invisível ao usuário e o front pôde
  evoluir aos poucos.
- **Regras críticas no banco** (índices únicos parciais, `CHECK`, gatilhos):
  - não existem duas pendências abertas iguais;
  - não existem duas buscas ativas do mesmo processo;
  - a busca encerra sozinha;
  - o sistema nunca fica sem ADM.

  Essas regras valem para qualquer caminho de escrita e resolvem concorrência.
- **Sessão no servidor com token aleatório e só o hash guardado**; captcha "portão" antes do login; limite por IP.
- **Pensado para o plano gratuito**:
  - pool pequeno e conexões fechadas em 1 min (o Neon dorme);
  - cache de 15 s do dashboard;
  - sincronização adiada com a aba oculta;
  - espelho que nunca acorda o banco.
- **LGPD**: textos enviados para fora (celular, WhatsApp, Web Push) sem número de processo nem descrição; nada de
  dado real no repositório; perguntas ao assistente não vão para o log.
- **Um binário com tudo embutido** (front, migrações, Tabela de Temporalidade): o deploy é um arquivo, e o que foi
  testado é o que roda.

## 1.6 Mapa do repositório

```
cmd/                  executáveis: server, buildweb, etl-firestore             (cap. 3)
internal/aplicacao    raiz de composição + testes ponta a ponta                (cap. 3, 13)
internal/config       variáveis de ambiente                                     (cap. 3)
internal/controller   controllers                                               (cap. 5, 10)
internal/model        regras e SQL                                              (cap. 6–10)
internal/platform     banco, HTTP, logs, IA, Web Push                           (cap. 3)
internal/rpc          protocolo do front                                        (cap. 3)
internal/view         presenters, captcha, página protegida                     (cap. 11)
internal/webbuild     montagem do front                                         (cap. 11)
internal/etl          migração do Firestore                                     (cap. 14)
internal/testsupport  banco de testes e driver mínimo                           (cap. 13)
migrations/           SQL versionado                                            (cap. 4)
web/src               front (telas e scripts)                                   (cap. 12)
web/transporte        scripts injetados pelo build                              (cap. 12)
web/public            PWA: manifest, service worker, ícones                     (cap. 12)
web/tt                Tabela de Temporalidade (origem + ponte)                  (cap. 10)
integracoes/planilha  Apps Script da planilha espelho                           (cap. 14)
scripts/              build e deploy da Vercel, ETL, sincronização              (cap. 2)
infra/, cloudbuild.yaml, Dockerfile, firebase.json   caminho Google Cloud       (cap. 2)
testes/               arquitetura e visual                                      (cap. 13)
docs/                 manual do desenvolvedor, apostila, auditoria
```
