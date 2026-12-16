# 4. Banco de dados e migrações

O banco é **PostgreSQL 16** (Neon em produção). Toda a estrutura nasce de arquivos SQL numerados em
`migrations/`, aplicados em ordem pelo **goose** (`scoaci migrar up`). Nenhuma tabela é criada à mão no painel.

## 4.1 Regras que valem para todas as migrações

| Regra | Por quê |
|---|---|
| Arquivo `NNNNN_nome.sql` com seções `-- +goose Up` e `-- +goose Down` | o goose aplica a parte *Up* e registra a versão em `public.goose_versoes`; *Down* desfaz |
| Cada arquivo roda numa **transação** | falhou no meio, nada fica pela metade (o PostgreSQL tem DDL transacional) |
| `SET LOCAL search_path = scoaci, public;` no começo | numa instalação do zero o `search_path` do banco (00002) ainda não vale para a conexão da migração; `SET LOCAL` vale só até o fim da transação |
| Funções com `;` interno ficam entre `-- +goose StatementBegin/End` | o goose (e o executor próprio, `aplicar.go`) separa instruções por `;`; o bloco evita cortar a função ao meio |
| Migração publicada **nunca é editada**; correção = migração nova | bancos já migrados não reaplicam um arquivo; editar criaria divergência entre ambientes |
| Nenhum dado real | o repositório é público (LGPD) |

## 4.2 Convenções do schema (00001)

O cabeçalho da 00001 resume as escolhas:

- **`timestamptz` sempre** (instante absoluto, guardado em UTC). O fuso de Brasília é aplicado só ao exibir.
- **Estados como `text` + `CHECK`** (ex.: `status IN ('pendente','concluido','perdido')`) em vez de `ENUM`:
  acrescentar um estado é um `ALTER ... CHECK`, sem as restrições de `ALTER TYPE`, e o valor fica legível em
  qualquer consulta.
- **Nomes de pessoas gravados como texto** nas tabelas de histórico (`registrado_por`, `atendido_por`,
  `operador`...): é um **retrato do momento**, como no sistema antigo. Excluir ou renomear um usuário não
  apaga nem quebra o histórico.
- **`GENERATED ALWAYS AS IDENTITY`** para chaves (padrão SQL moderno, substitui `serial`).
- **`citext`** (texto sem diferenciar maiúsculas) em nomes de usuário, cargo e setor: "ana" e "Ana" são o mesmo
  login e não podem coexistir.
- **Domínio `caixa_num`**: um tipo com a regra da faixa válida de caixas, reutilizado em todas as colunas de caixa.
  Mudar a faixa é alterar um lugar só (a 00006 fez isso).
- **`clock_timestamp()`** em vez de `now()` onde a ordem importa dentro da mesma transação (`now()` é fixo
  durante a transação inteira; `clock_timestamp()` avança). Ex.: a fila de pendências e os eventos de OS.

## 4.3 Migração a migração

### 00001 `schema_inicial`: o modelo completo

1. **Extensões:** `citext` e `pg_trgm` (esta última não é usada hoje; ver auditoria).
2. **RBAC (controle de acesso por papel):**
   - `cargos`: `peso` 1 a 3 (1 Operador, 2 Supervisor, 3 ADM), `sistema` (cargo de fábrica), `administrativo`.
     A regra `adm_so_sistema` só permite cargo administrativo entre os cargos de sistema. O `CHECK` do nome
     recusa texto que começa com `= + @ -` (injeção de fórmula ao exportar para planilha).
   - `usuarios`: guarda `senha_hash` e o algoritmo. `pbkdf2_sha256` é o atual; os dois `legado_*` existem para
     aceitar as senhas migradas do sistema antigo e convertê-las no próximo login. `sessao_versao` invalida todas
     as sessões do usuário de uma vez (troca de senha, desativação).
   - `sessoes`: a chave é um `bytea`, o **hash** do token. O token mesmo fica só no cookie do navegador; um
     vazamento do banco não entrega sessões válidas.
   - `login_bloqueios`: contador de tentativas por chave (usuário/IP) para frear força bruta.
3. **Acervo:** `setores`, `caixas` (a chave é o próprio número da caixa) e `processos` (`UNIQUE (numero, ano)`).
4. **Pendências (rearquivo/desarquivo):** `pendencias` e `pendencia_pedidos` (cada vez que alguém pede o mesmo
   processo). Índices **parciais** (`WHERE status = 'pendente'`):
   - `pend_aberta_uq` garante **no máximo uma pendência aberta** por processo e tipo (o banco recusa a duplicata,
     mesmo com duas pessoas clicando ao mesmo tempo);
   - `pend_fila_idx` deixa a fila rápida sem indexar o histórico inteiro.
5. **Processos perdidos:**
   - `perdido_buscas`: as regras `busca_encerramento_ck` e `busca_achado_ck` amarram estado e datas (encerrada ⇔
     tem data de encerramento; encontrada ⇔ tem caixa encontrada). `busca_ativa_uq` permite só **uma busca em
     pesquisa** por processo.
   - `perdido_plano_caixas` e `perdido_plano_itens`: o plano de caixas a verificar, por POP. `manual_so_pop4` só
     permite caixa personalizada no POP 4.
   - `perdido_verificacoes`: uma linha por caixa olhada.
6. **Ordens de serviço:** `os_sequencias` (numeração), `os_recorrentes`, `ordens_servico` (coluna **gerada**
   `aberta` e índices parciais para abertas e fechadas; `CHECK`s amarram status com datas e justificativas) e
   `os_eventos` (linha do tempo).
7. **Notificações:** `notificacoes`, `notificacao_leituras`, `usuario_push` (Ntfy/WhatsApp; um número de WhatsApp
   só pode pertencer a uma pessoa: índice único parcial).
8. **Auditoria:** tabela **particionada por data** (`PARTITION BY RANGE (criado_em)`) com uma partição padrão.
   Permite, no futuro, arquivar ou apagar anos inteiros de log trocando partições, sem `DELETE` pesado. É só de
   inserção: nenhuma tela altera auditoria.
9. **Integrações:** `whatsapp_eventos` com `UNIQUE (instancia, evento_id)`: o mesmo evento entregue duas vezes
   pelo provedor é processado uma vez só (**idempotência**).
10. **Regras no banco (gatilhos):**
    - `verificacao_so_ativa` (*BEFORE INSERT*): só aceita verificação de busca **em pesquisa** e de caixa **do
      plano**; trava a linha da busca (`FOR UPDATE`) para evitar corrida.
    - `verificacao_encerra` (*AFTER INSERT*): achou, marca "encontrado"; se não sobrou caixa do plano sem
      verificar, marca "esgotado" (na tela, "Extraviado").
    - `garante_adm` (*constraint trigger*, `DEFERRABLE INITIALLY DEFERRED`): no fim da transação, recusa qualquer
      mudança que deixe o sistema **sem nenhum ADM ativo**. Diferido para permitir trocar o ADM dentro da mesma
      transação.
    - `trg_atualizado_em`: carimba `atualizado_em` em usuários, cargos e recorrentes.

    Por que regras no banco: valem para **qualquer** caminho de escrita (site, ETL, console do Neon) e resolvem
    concorrência no lugar certo.
11. **Carga inicial:** os três cargos de sistema e as caixas de 0 a 12500.

### 00002 `search_path_banco`

`ALTER DATABASE <banco> SET search_path = scoaci, public`. O código consulta tabelas sem o prefixo `scoaci.`;
em vez de depender do parâmetro na URL (proxies como o do Neon podem não repassar), o padrão fica no próprio
banco. `format('%I', ...)` cita o nome do banco com segurança.

### 00003 `segredos_sistema`

Tabela de segredos gerados pelo próprio servidor (ex.: chave HMAC do captcha, chave VAPID do Web Push), com
`CHECK (octet_length(valor) >= 32)`. Evita cadastrar segredos à mão no painel e mantém o mesmo valor em todas as
instâncias.

### 00004 `espelho_planilha`

Espelho do banco numa planilha Google (consulta e backup legível).

- `espelho_config` é uma tabela de **uma linha só** (`id boolean PRIMARY KEY DEFAULT true CHECK (id)`).
- `espelho_fila` recebe uma linha por alteração.
- O gatilho genérico `espelho_registrar()` recebe nos argumentos as colunas da chave, as colunas a **omitir**
  (senhas, sessões, presença) e o nome da aba.
- Grava na **mesma transação** da alteração: se a escrita for desfeita, a linha da fila também some; se for
  confirmada, nada se perde.
- O envio para a planilha acontece depois, em lote (capítulo 9).

Também acrescenta `auditoria.processos` (quais processos uma ação envolveu) e a origem `planilha` nos pedidos.

### 00005 `auditoria_planilha_antiga`

Importou uma vez o histórico da planilha antiga. O conteúdo **foi retirado** do repositório por conter dados
pessoais (LGPD); ficou `SELECT 1` para não desalinhar a numeração do goose.

### 00006 `caixas`

A faixa de caixas sobe para até 999999 (`ALTER DOMAIN`), entram as caixas 12501 a 12600, e as caixas ganham
"perdida" (com data e autor) e datas de controle.

### 00007 `os_comentarios`

Comentários nas OS (texto de 1 a 1000 caracteres), já ligados ao espelho.

### 00008 `webpush`

`usuario_webpush`: uma linha por aparelho. O `endpoint` é **único**: se outra pessoa entrar no mesmo navegador,
a inscrição passa para ela. As colunas têm `CHECK` de formato e tamanho. Fica **fora** do espelho (são
credenciais de entrega).

### 00009 `setor_pastas`

Pastas que só organizam a visão "Por setor" da tela Caixas. `ON DELETE SET NULL`: apagar a pasta não apaga o
setor.

### 00010 `mapa_arquivo` · 00011 · 00012

- `setores.sigla`: até 10 caracteres, aparece escrita na estante.
- `mapa_posicoes`: estante (`posicao` no formato `^[a-z][0-9]{2}$`, ex. `d07`) × `ordem` (1 ou 2 setores por
  estante). Os identificadores das estantes vêm do desenho no front e são validados no servidor.
- 00011 e 00012 limpam atribuições do 2º andar quando a planta mudou. *Down* é `SELECT 1`, porque dado apagado não
  volta.

### 00013 `tt_casos`

Memória do assistente da Tabela de Temporalidade (capítulo 10).

- O código é validado no banco pelo formato `^\d{3}\.\d{2}\.\d{2}\.\d{3}$`.
- `resultado` é `certo` ou `errado`, e `status` é `pendente`, `aprovado` ou `rejeitado`.
- `revisar` marca um caso aprovado que uma correção nova contradisse.
- `origem_id` aponta o caso lembrado em que a resposta se baseou.
- `confirmacoes` conta as marcações iguais a um caso já aprovado; também guarda quem marcou, quem revisou e quando.
- O `CHECK` final exige tipologia correta sempre que o resultado é `errado`.

### 00014 `perdidos_reprocura`

`reprocuras`, `reprocurado_em`, `reprocurado_por` em `perdido_buscas` (botão Reprocurar dos extraviados).

### 00015 `seguranca_acesso`

- `usuarios.trocar_senha`: senha inicial ou definida pelo ADM; o próximo login só libera a troca (auditoria S2).
- `sessoes.troca_senha`: a sessão nasceu restrita e só libera `conta.trocarSenha` até a troca.
- `captcha_usados (id, expira_em)`: desafios de captcha já aceitos, compartilhados entre as instâncias
  (anti-replay, auditoria S5); o cron de limpeza apaga os vencidos.

Bancos já em uso não precisam de marcação: quem entra com `1234` ou com senha fora da política é pego no login,
que é o único momento em que a senha existe em texto.

## 4.4 Como criar uma migração nova

1. Crie `migrations/000NN_descricao.sql` com o próximo número.
2. Comece com `-- +goose Up` e `SET LOCAL search_path = scoaci, public;`.
3. Escreva o *Up* e um *Down* que desfaça (ou `SELECT 1` quando não há como desfazer, explicando).
4. Rode `go test ./...`: os testes de integração aplicam todas as migrações num banco limpo.
5. Em produção, o build da Vercel aplica na hora do deploy.
