<p align="center">
  <img src="web/public/icones/logo.svg" width="96" height="96" alt="Logo do SCOACI">
</p>

<h1 align="center">SCOACI</h1>

<p align="center">
  <b>Sistema de Controle Operacional de Arquivo Corrente e Intermediário</b><br>
  Prefeitura Municipal de Bertioga — SEAD / SPTA
</p>

<p align="center">
  Go · PostgreSQL · PWA · Vercel + Neon
</p>

---

O SCOACI controla o arquivo físico da Prefeitura: as caixas e os processos dentro delas, as filas de
**rearquivo** (devolver à caixa) e **desarquivo** (retirar da caixa), a busca organizada de **processos perdidos**,
as **ordens de serviço** internas da equipe e quem pode fazer o quê.

Nasceu em Google Apps Script + Firestore e foi migrado para um serviço web em **Go + PostgreSQL**, mantendo a
aparência e o funcionamento que a equipe já conhecia.

## Funcionalidades

| Módulo | O que faz |
|---|---|
| **Menu** | Dashboard primeiro e grupos recolhíveis: Arquivo, Caixas, Classificação e Usuário. |
| **Dashboard** | Indicadores, gráficos e as filas de rearquivo/desarquivo. Cadastro unitário (Enter), em lote ou por arquivo TXT; pedidos repetidos não duplicam ("Pedido 2x"). |
| **Rearquivo / Desarquivo** | Registro direto e histórico pesquisável dos movimentos. |
| **Perdidos** | Plano de busca em etapas (POP 1 a 4: vizinhas, permutação, variação de dígitos, personalizadas), verificação caixa a caixa, reincidência e situação final (Encontrado / Extraviado). Reprocurar extraviados sem perder as caixas já vistas; busca por texto e filtro de situação; relatório em PDF de todos os cards ou de um processo. |
| **Caixas** | Caixas por setor ou todas; existentes (amarelas) e perdidas (vermelhas); processos de cada caixa; sugestões de busca para caixa perdida. |
| **Mapa do arquivo** | Planta dos dois andares com as estantes e os setores de cada uma; PDF A4 para imprimir. |
| **Tabela de Temporalidade** | Plano de classificação e prazos do Decreto n. 4.999/2025: navegação, pesquisa com glossário, favoritos e assistente de classificação (só com login; IA Gemini, com a Groq de reserva), aberto num botão flutuante em qualquer tela, com conversa guardada no aparelho. |
| **Memória do assistente** | Respostas marcadas como certas ou erradas viram casos que o arquivista revisa ("Casos do assistente"); os aprovados orientam as classificações seguintes. |
| **Ordens de Serviço** | Fila por peso do cargo, prioridade e antiguidade; atender, agendar, recusar, concluir; comentários com aviso ao autor; OS recorrentes. |
| **Notificações** | Sino no site e avisos no aparelho (Web Push, mesmo com o site fechado), com alternativa pelo app ntfy. |
| **Usuários e cargos** | Perfis Operador, Supervisor e ADM, mais cargos próprios da equipe. |
| **Planilha espelho** | Cópia dos dados no Google Sheets, aba de auditoria (AUDIT) e edições controladas de volta para o sistema. |
| **Manual do usuário** | Dentro do sistema, aberto pelo logo do SCOACI. |

Também: tema claro e escuro, instalável como aplicativo (PWA) e uso pelo celular.

## Como funciona

```
Navegador / app instalado
   │  /            página pública: verificação (captcha) + login
   │  /app         telas do sistema — só com sessão válida
   │  /api/rpc/*   chamadas do front (mesmo contrato do Apps Script)
   ▼
Vercel (função Go, região São Paulo) ──► Neon PostgreSQL
   │                                        ▲
   ├─► Google Sheets (espelho + AUDIT) ─────┘ edições permitidas voltam ao banco
   └─► avisos: Web Push · ntfy · WhatsApp (opcional)
```

**Números:** cerca de 13 mil linhas de Go (fora os testes, mais 3 mil de testes), 6,6 mil de front e 14 migrações
SQL.

O código segue **MVC** com as regras conferidas por testes de arquitetura:
`internal/model` (regras de negócio e SQL), `internal/view` (o que vai para o front),
`internal/controller` (entrada, permissão e orquestração). O front fica em `web/`.

## Começando

Pré-requisitos: Go 1.24+, PostgreSQL 16 (ou Docker).

```bash
cp .env.example .env          # ajuste os valores locais
docker compose up banco -d    # PostgreSQL local
make migrar && make run       # http://localhost:8080
```

No primeiro acesso a um banco vazio é criado o usuário **Administrador** com a senha inicial **1234**. No primeiro
login o sistema exige a troca por uma senha própria (8+ caracteres, fora da lista de senhas comuns) antes de liberar
qualquer tela.

O passo a passo para instalar, testar e publicar está no **[guia de desenvolvimento](docs/DESENVOLVIMENTO.md)**.
A explicação arquivo por arquivo está no **[manual do desenvolvedor](docs/manual/README.md)**.

## Documentação

| Documento | Para quem |
|---|---|
| [Manual do desenvolvedor](docs/manual/README.md) | Quem vai manter ou evoluir o código: o que cada arquivo faz, bloco a bloco, e por que foi feito assim |
| [Guia de desenvolvimento](docs/DESENVOLVIMENTO.md) | Instalar, rodar, testar, migrar e publicar; variáveis de ambiente |
| [Apostila Go + front-end](docs/APOSTILA.md) | Curso do básico ao avançado com exemplos tirados do SCOACI e exercícios |
| [Auditoria](docs/AUDITORIA.md) | Achados de segurança, qualidade e desempenho, com gravidade e correção sugerida |
| [Segurança e LGPD](SECURITY.md) | Medidas de proteção, dados pessoais tratados e como relatar uma vulnerabilidade |
| [Como contribuir](CONTRIBUTING.md) | Fluxo de alterações e checklist |
| [Planilha espelho](integracoes/planilha/LEIAME.md) | Quem configura a integração com o Google Sheets |
| Manual do usuário | Dentro do sistema: clique no logo do SCOACI |

## Segurança e privacidade

- Verificação contra robôs antes do login; telas internas só com sessão válida.
- Senhas com PBKDF2-SHA256, mínimo de 8 caracteres e troca obrigatória da senha inicial ou definida pelo ADM.
- Sessões com token aleatório guardado só em cookie HttpOnly (o JavaScript não tem acesso; no banco, só o hash);
  bloqueio após tentativas erradas por usuário e aparelho (IP).
- Proteção contra CSRF, política de conteúdo (CSP) e permissões conferidas no servidor em toda rota.
- Avisos fora do site **nunca** levam número de processo nem a descrição de OS.
- Nenhum segredo fica no repositório: tudo vem de variáveis de ambiente ou é gerado e guardado no banco.

Detalhes e o inventário de dados pessoais em [SECURITY.md](SECURITY.md).
**Encontrou uma falha? Não abra issue pública** — veja como relatar no mesmo arquivo.

## Situação

Em produção na Vercel (plano Hobby) com banco Neon (plano Free). O plano Hobby da Vercel é de uso não comercial:
para a operação oficial, a recomendação é migrar para contas da Prefeitura (Vercel Pro ou Google Cloud —
a infraestrutura alternativa está pronta em `infra/terraform`).

## Licença

Código de uso da Prefeitura Municipal de Bertioga. Nenhuma licença de reutilização foi definida até o momento:
todos os direitos reservados aos autores.
