# 9. Models (4): ordens de serviço, notificações e integrações

## 9.1 `ordens/ordens.go`: Ordens de Serviço (OS)

**Conceito:** uma OS é um pedido de trabalho com prioridade (1 Baixa a 5 Crítica), destinado a cargos. Ela passa por
`pendente` → (`agendada`) → `em_andamento` → `concluida`, ou `recusada`. As **OS recorrentes** são modelos que o
sistema abre sozinho nos dias e horários marcados.

### Constantes e regras puras

- Estados, limites de texto, `Rotulo` (nome na tela), `Prioridades` e `codigoCargo` (código de 2 dígitos usado no
  número da OS).
- **`Prioridade`**: aceita o número ou o rótulo legado ("Alta"), porque os dados antigos tinham texto.
- **`CodigoOS`**: `SEQ-DDMMAA-PRR`, por exemplo `042-151226-301`: sequencial, data no fuso de Brasília, prioridade
  e código do cargo de quem abriu.
- **`CompararFila`**: a ordem da fila, idêntica à do sistema antigo.
  1. As abertas vêm antes das fechadas.
  2. Entre as abertas, a ordem é pelo **peso atual do cargo** de quem abriu (ADM > Supervisor > Operador), depois
     pela prioridade, depois a mais antiga e, por fim, o sequencial (desempate determinístico).
  3. Entre as fechadas, a mais recente vem primeiro.
- **`Visivel` / `PodeAgir`**: quem **vê** a OS são os cargos de destino, o ADM e quem abriu. Quem **age** (atende,
  conclui) são só os destinos e o ADM. Destino vazio = todos.

### Leitura

- **`carregar`**:
  - lê as OS abertas mais as 1000 fechadas mais recentes;
  - busca **todos os eventos** numa segunda consulta e distribui por OS com um mapa `id → posição`. Isso evita o
    problema "N+1", em que seria uma consulta por OS;
  - ordena com `CompararFila`.
- **`ParaSessao`**: filtra o que a pessoa pode ver, **numera a fila só entre as visíveis** (cada um vê a própria
  posição) e limita as fechadas a 200.
- **`jsonLista`**: lê arrays do PostgreSQL convertidos para JSON (`array_to_json`) sem `encoding/json`. É um leitor
  mínimo por expressão regular que respeita aspas escapadas.

### Abertura (`Abrir`)

1. Valida os textos (`TextoObrigatorio`), a prioridade e os destinos (`ValidarDestinos`).
2. Numa transação, se for recorrente com `Chave` (`REC_<modelo>_<dia>_<hhmm>`) e já existir uma OS com essa chave,
   não cria nada (**idempotência**: o cron pode rodar duas vezes sem duplicar).
3. O sequencial vem de `UPDATE os_sequencias SET ultimo = ultimo + 1 ... RETURNING ultimo`. A linha fica travada
   até o fim da transação, então dois pedidos simultâneos nunca recebem o mesmo número.
4. Insere a OS e o evento "Abertura".

### Transições (`Transicionar`)

Um padrão único para atender, agendar, concluir, recusar, reabrir:

1. lê a OS com `FOR UPDATE OF o`, que trava só a linha da OS, não as tabelas da junção;
2. chama `fn(o)`, a regra da ação, escrita no controller: confere status permitido e destino e devolve os campos
   a gravar;
3. monta o `UPDATE` com as colunas em ordem alfabética (SQL estável para os testes) e `versao = versao + 1`;
4. grava o evento (de → para, quem, observação);
5. devolve a mensagem e o texto de auditoria com `{codigo}` substituído.

`ExigirDestino` e `ExigirStatus` são as validações usadas pelas regras. Status inesperado dá `DESATUALIZADO` com
"a OS está Em Andamento por Fulano", porque outra pessoa agiu antes.

### Recorrentes

- **`Recorrente`**, **`selRec`** e **`scanRec`**: a estrutura, a consulta e a leitura. Arrays vêm como JSON.
- **`ValidarHorarios`**: aceita `HH:MM` válidos, sem repetir e ordenados. **`ValidarDias`** aceita de 0 a 6
  (domingo a sábado).
- **`SalvarRecorrente`**, **`AlternarRecorrente`** (ativa ou pausa), **`ExcluirRecorrente`**.
- **`SlotsDevidos`** é uma função **pura** e devolve os horários de hoje que:
  - já passaram;
  - estão dentro de uma **janela de 3 h**, para o cron atrasado ainda gerar e o de amanhã não gerar o de ontem;
  - são posteriores à ativação do modelo.
- **`GerarDevidas`**: para cada modelo ativo e horário devido, chama `Abrir` com a chave de ocorrência e anota a
  última geração.

## 9.2 `ordens/comentarios.go`

`Buscar` (confere se a pessoa pode ver a OS), `Comentarios` (lista em ordem) e `Comentar` (1 a 1000 caracteres).

## 9.3 `notificacoes/`: sino, avisos no celular e Web Push

**Regra de LGPD (cabeçalho do arquivo):** textos que saem do sistema (ntfy, WhatsApp, Web Push) **nunca** levam
número de processo nem descrição de OS.

### `notificacoes.go`

- **`Evento`**: tipo, título, corpo, autor, destinos (cargos ou `@Nome`), prioridade e *tags*.
- **`Enviador`** (interface `Canal()` + `Enviar()`): ntfy e WhatsApp implementam. O serviço não sabe quais canais
  existem; basta acrescentar um enviador em `aplicacao.Construir`.
- **`Servico.Notificar`**:
  - grava no sino (tabela `notificacoes`) e chama cada canal externo para os destinatários com o canal ativo;
  - depois manda o Web Push;
  - **nunca devolve erro**: aviso que falha não pode desfazer a ação principal.
- **`Visivel`**:
  - o autor não é avisado da própria ação;
  - destino vazio = todos;
  - `@Nome` = aviso pessoal;
  - os outros destinos são cargos, e o ADM vê todos os avisos de cargo.
- **`Pendentes`**, **`MarcarLidas`** (ids no formato `NT_<n>`, validados por regex) e **`LimparAntigas`**
  (retenção de 14 dias).
- **ntfy** (`LerPush`, `ConfigurarPush`, `Ntfy.Enviar`, `TestarPush`):
  - ativar gera um **tópico secreto** aleatório de 128 bits (`scoaci-<hex>`). No ntfy.sh, quem sabe o nome do tópico
    recebe as mensagens; por isso ele é aleatório e os textos não têm dados pessoais;
  - `click` leva ao site.

### `webpush.go`

- **`WebPush.Remetente`**:
  - carrega a chave VAPID guardada em `segredos_sistema` (cria na primeira vez) e guarda o remetente em memória;
  - se falhar, **não** guarda a falha: tenta de novo na próxima chamada.
- **`InscreverAparelho` / `RemoverAparelho` / `QuantosAparelhos`**: gravação das inscrições. O *upsert* pelo endpoint
  passa a inscrição para quem entrou por último naquele navegador.
- **`enviarWebPush`**:
  - envia em paralelo, com no máximo 8 envios simultâneos (*semáforo* com canal `vagas`) e prazo total de 8 s;
  - apaga as inscrições expiradas (404/410) e marca `usado_em` nas que funcionaram;
  - `Tag` única evita que o celular agrupe avisos diferentes em um só;
  - prioridade 4 ou mais = `Urgency: high`.
- **`TestarAparelhos`**: o botão "testar" da tela de avisos.

## 9.4 `whatsapp/whatsapp.go`: bot via Evolution API (opcional)

- **Saída** (`Cliente.EnviarTexto`, `Enviador`): manda os avisos do sino como mensagem para os números cadastrados.
- **Entrada** (webhook):
  - **`LerPayload`** lê o JSON da Evolution: tipo de evento, id, remetente só com dígitos e texto (conversa simples
    ou texto estendido).
  - **`Guardar`** grava o evento com `ON CONFLICT (instancia, evento_id) DO NOTHING`. Se a Evolution reenviar,
    devolve `false` e não processa de novo (**idempotência**).
  - **`Responder`**:
    - **número desconhecido não recebe resposta nenhuma**, nem confirmação de que o sistema existe (LGPD e
      privacidade);
    - número cadastrado recebe ajuda, ou a situação do processo com o comando `status NUMERO/ANO`.
  - **`Situacao`**: pedidos abertos e a última busca de perdido do processo.
  - **`MarcarProcessado`** e **`CadastrarNumero`**: este último liga o número ao usuário; o índice único impede o
    mesmo número em duas pessoas.

## 9.5 `espelho/`: o banco espelhado no Google Sheets

Diagrama do cabeçalho de `espelho.go`:

```
banco ──(gatilhos → espelho_fila)──► Despachar ──HTTP──► Apps Script ──► abas da planilha
planilha ──(onEdit)──► /interno/espelho/editar ──► AplicarEdicao/AplicarInsercao ──► banco
```

### `espelho.go`

- **`Tabelas`**: cada aba espelhada, com a chave, as colunas exibidas (na ordem) e as colunas que **nunca** saem do
  banco (senhas, sessões). A lista tem de bater com os gatilhos da migração 00004; o `init()` confere a consistência
  ao iniciar.
- **`Projetar`** e **`valorExibido`**: transformam a linha JSON da fila nas colunas da aba. Datas vão para o fuso de
  Brasília e arrays viram texto.
- **`montarLote`**: agrupa os itens por aba e operação para o Apps Script aplicar em lote. `expressaoPK` monta a
  expressão da chave composta (`a|b`).

### `envio.go`

- **`Cliente.Enviar`**: `POST` JSON com o segredo compartilhado. O Apps Script responde `{"ok":true}`; qualquer outra
  coisa é erro, com os 300 caracteres iniciais da resposta para diagnóstico.
- **`Ativar`**: liga ou desliga os gatilhos (desligado = nada se acumula).
- **`Despachar`**: envia lote a lote (800 itens).
  - Não começa um lote sem ao menos 20 s de prazo, porque quem chamou (cron, planilha) tem prazo próprio.
  - **`despacharLote`**: tenta `pg_try_advisory_xact_lock`. Se outro despachante (de outra instância, inclusive)
    está rodando, sai sem fazer nada. Lê o lote, envia e **só então** apaga os itens, tudo na mesma transação. Se o
    envio falhar, os itens continuam na fila (**entrega pelo menos uma vez**).
- **`Ressincronizar`**: recoloca tudo na fila (reconstrução completa da planilha).

### `edicao.go`: a planilha também escreve

- **`Regras`**: **só** `processos`, `caixas` e `setores` aceitam edição pela planilha, e só nas colunas listadas.
  Abas sem regra são somente leitura.
- **`AplicarEdicao` / `AplicarInsercao`**:
  - nomes de colunas vêm da regra e são citados com `ident()` (aspas duplas escapadas); valores vão como parâmetros
    com *cast* para o tipo certo;
  - o banco valida o resto (`CHECK`, chaves estrangeiras);
  - `traduzir` converte os erros do PostgreSQL em mensagens para quem editou a planilha;
  - cada alteração vai para a auditoria com autor (`Autor` usa o e-mail do Google de quem editou).
- **`RegistrarPedido`**: pedidos de rearquivo e desarquivo digitados na aba "Entrada" passam pela **mesma regra do
  site** (`pendencias.RegistrarPedidos`).
