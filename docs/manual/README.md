# Manual do desenvolvedor do SCOACI

Este manual explica **arquivo por arquivo** o que o código faz, **por que** foi feito assim e **como mexer** sem
quebrar. Leia na ordem na primeira vez; depois, use como referência.

| # | Capítulo | Arquivos cobertos |
|---|---|---|
| 1 | [Visão geral e arquitetura](01-visao-geral-e-arquitetura.md) | camadas, fluxo de uma ação, decisões, mapa do repositório |
| 2 | [Build, deploy e infraestrutura](02-build-deploy-infra.md) | `go.mod`, `Makefile`, `Dockerfile`, `docker-compose.yml`, `.env.example`, `*ignore`, `vercel.json`, `scripts/`, `cloudbuild.yaml`, `infra/terraform/`, `firebase.json`, `.github/` |
| 3 | [Entrada, configuração e plataforma](03-entrada-configuracao-plataforma.md) | `cmd/*`, `internal/config`, `internal/aplicacao`, `internal/health`, `internal/platform/*`, `internal/rpc`, `internal/webapp`, `internal/view/paginas`, `web/embed.go`, `migrations/embed.go` |
| 4 | [Banco de dados e migrações](04-banco-de-dados-e-migracoes.md) | `migrations/*.sql` |
| 5 | [Controllers](05-controllers.md) | `internal/controller/*` |
| 6 | [Models: base, acesso e segurança](06-models-base-acesso-seguranca.md) | `model/erros`, `comum`, `auditoria`, `seguranca`, `acesso` |
| 7 | [Models: filas, caixas, mapa e dashboard](07-models-filas-caixas-mapa-dashboard.md) | `model/pendencias`, `dashboard`, `caixas`, `mapa` |
| 8 | [Models: processos perdidos](08-models-processos-perdidos.md) | `model/perdidos` |
| 9 | [Models: OS, notificações e integrações](09-models-os-notificacoes-integracoes.md) | `model/ordens`, `notificacoes`, `whatsapp`, `espelho` |
| 10 | [Tabela de Temporalidade e assistente](10-tabela-de-temporalidade.md) | `model/temporalidade`, `controller/temporalidade.go`, `platform/llm`, `web/tt/` |
| 11 | [Views e montagem do front](11-views-e-montagem-do-front.md) | `internal/view`, `internal/webbuild`, `cmd/buildweb` |
| 12 | [Front-end](12-frontend.md) | `web/src`, `web/transporte`, `web/public` |
| 13 | [Testes](13-testes.md) | `*_test.go`, `internal/testsupport`, `testes/` |
| 14 | [ETL e integrações externas](14-etl-e-integracoes.md) | `internal/etl`, `cmd/etl-firestore`, `integracoes/planilha` |

Documentos relacionados:

- [Guia rápido de desenvolvimento](../DESENVOLVIMENTO.md): instalar, rodar, testar, publicar, variáveis.
- [Apostila de Go + front-end](../APOSTILA.md): curso com exemplos tirados deste código.
- [Auditoria do projeto](../AUDITORIA.md): achados, gravidade e correções sugeridas.

Convenções do manual:

- `L12` = linha 12 do arquivo na versão em que o manual foi escrito. As linhas mudam com o tempo; os nomes de
  função são a referência estável.
- "Por quê" explica a decisão.
- Termos técnicos aparecem com uma explicação curta na primeira vez.
