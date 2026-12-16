# 7. Models (2): filas, caixas, mapa e dashboard

## 7.1 `pendencias/pendencias.go`: filas de Rearquivo e Desarquivo

**Conceito:** quando alguém pede um processo (desarquivo) ou devolve um processo (rearquivo), nasce uma
**pendência** na fila. O arquivista atende e confirma; a pendência vira "concluída" e entra no histórico.

| Função | O que faz | Detalhe importante |
|---|---|---|
| `ValidarTipo` | aceita só `rearquivo`/`desarquivo` | o tipo chega do front; nunca vai direto para o SQL sem validação |
| `selRegistro` + `scan` + `listar` | consulta e leitura padronizadas | `sql.NullInt64`/`NullTime` viram ponteiros (`nil` = sem caixa/sem data) |
| `Fila` | pendentes em **ordem de chegada** (FIFO) | `ORDER BY criado_em, id`: o `id` desempata registros do mesmo instante |
| `Concluidos` | histórico, mais recentes primeiro | devolve também o **total** (contagem completa) além da página limitada |
| `GarantirProcesso` | cria ou atualiza o processo e a caixa dele | `INSERT ... ON CONFLICT (numero, ano) DO UPDATE ... RETURNING id` (*upsert*): um comando, sem corrida; `COALESCE` só troca a caixa se veio uma nova |
| `RegistrarPedidos` | cada item vira pedido novo **ou** soma `pedido_vezes` | ver abaixo |
| `DescreverItem` / `MensagemPedidos` | textos para auditoria e para a tela | "123/2020 · cx 5 · novo" |
| `LerTxt` | lê o relatório TXT do sistema de protocolo | colunas separadas por 2+ espaços; linhas inválidas são ignoradas em silêncio |
| `Confirmar` | conclui uma pendência | `WHERE id=$1 AND status='pendente'`: se outra pessoa já atendeu, 0 linhas afetadas e a resposta é `DESATUALIZADO` (**controle de concorrência otimista**) |
| `ConfirmarTodos` | "Rearquivar tudo" | um `UPDATE ... FROM processos ... RETURNING` conclui tudo de uma vez; filtro opcional por quem lançou |
| `EditarPendente` | troca processo/caixa de um pedido aberto | se colidir com outro pedido aberto do mesmo processo (`pend_aberta_uq`), explica em vez de falhar |
| `SalvarConcluido` | lança/edita registro direto no histórico | data opcional informada pelo usuário |
| `Excluir`, `PendenteDesarquivo` | apagar; achar pedido aberto de desarquivo | o segundo é usado ao registrar um processo perdido |
| `ConcluidosPorDia`, `Totais` | números do dashboard | agrupa por dia **no fuso de Brasília** (`AT TIME ZONE 'America/Sao_Paulo'`) |

### `RegistrarPedidos` em detalhe

```sql
INSERT INTO pendencias (...) VALUES (...)
ON CONFLICT (processo_id, tipo) WHERE status = 'pendente' DO UPDATE SET
  pedido_vezes = pendencias.pedido_vezes + 1, ...
RETURNING id, (xmax = 0)
```

- O `ON CONFLICT` aponta para o **índice único parcial** `pend_aberta_uq`. Se já existe pedido aberto do processo,
  o banco soma o contador em vez de criar outro. Duas pessoas pedindo o mesmo processo no mesmo segundo **não**
  geram duplicata.
- `(xmax = 0)` diz se a linha foi **inserida** (true) ou **atualizada** (false). `xmax` é uma coluna interna do
  PostgreSQL, zero numa linha recém-inserida. É o que permite contar "novos" e "repetidos" sem outra consulta.
- Caixa informada que não existe no cadastro é **ignorada** (o processo entra sem caixa), em vez de recusar o lote
  inteiro (TXT antigo).
- Cada pedido também vai para `pendencia_pedidos` (quem pediu, quando, por qual origem).
- Tudo numa transação: o lote entra inteiro ou não entra.

## 7.2 `dashboard/dashboard.go`

`Calcular` reúne os números do painel chamando os outros models (totais, concluídos por dia, as duas filas, perdidos
em pesquisa, gráfico de perdidos e OS abertas).

**Cache de 15 s em memória** (`Cache`, `Global`): o dashboard é aberto por todo mundo e consulta o servidor de tempos
em tempos. Com o cache, o banco recalcula no máximo 4 vezes por minuto por instância, por mais usuários que haja.
`Invalidar` é chamado depois de escritas que mudam os indicadores, para quem fez a ação ver o efeito na hora. O
`sync.Mutex` também evita que 10 requisições simultâneas recalculem 10 vezes: a primeira calcula e as outras
esperam e reutilizam.

## 7.3 `caixas/caixas.go`: cadastro de caixas, setores e pastas

**Conceito:** `caixas` é o cadastro das caixas que existem **fisicamente**. Cada caixa pode ter um setor; setores
podem estar em pastas (só organização visual). Um processo fica numa caixa pela coluna `processos.caixa`.

- **`Setores`**: lista setores com total de caixas e de caixas perdidas, **na ordem física** (a menor caixa de cada
  setor; setores vazios no fim). Também calcula as **faixas contínuas** ("caixas 100 a 180, 200 a 210") com a técnica
  *gaps and islands*:

  ```sql
  numero - row_number() OVER (PARTITION BY setor_id ORDER BY numero) AS ilha
  ```

  Numa sequência sem buracos, número menos posição é constante (100-1=99, 101-2=99...). Agrupar por esse valor
  junta cada trecho contínuo, e `min`/`max` dão o início e o fim da faixa.
- **`Pastas` / `SalvarPasta` / `ExcluirPasta`**: CRUD das pastas; excluir uma pasta **não** apaga os setores, que
  ficam sem pasta (`ON DELETE SET NULL`).
- **`SalvarSetor` / `ExcluirSetor`**: idem; excluir setor deixa as caixas sem setor.
- **`Listar`**: lista paginada com filtros (setor, "sem setor", número começando com, só perdidas).
  - Os filtros montam o `WHERE` com placeholders gerados (`$%d`); os **valores** continuam indo como parâmetros.
  - `PorPaginaMax` limita o tamanho da página, protegendo o servidor de um pedido de 1 milhão de linhas.
- **`Ler`**: a caixa, os processos dela e, se estiver perdida, as **sugestões de onde procurar**.
- **`SugerirBusca`**: reaproveita o gerador de plano dos processos perdidos (`perdidos.Existe.Plano`) para sugerir
  caixas vizinhas e dígitos trocados (POP 1 a 3), mais as caixas "correlatas" aos processos que estavam nela (POP 4).
- **`Salvar`**: cria ou altera; caixa duplicada vira mensagem amigável (`ViolouUnicidade`).
- **`Excluir`**, numa transação:
  - **recusa** apagar caixa usada em buscas de perdidos, porque o histórico da busca precisa dela;
  - desliga a caixa de processos, pendências e pedidos (fica `NULL`) antes de apagar;
  - devolve quantos processos foram afetados.
- **`CriarFaixa`**:
  - `generate_series` cria de uma vez as caixas que faltam na faixa, com `ON CONFLICT DO NOTHING` (as que já
    existem não dão erro);
  - opcionalmente põe a faixa toda num setor;
  - `MaxFaixa` limita o tamanho.
- **`MarcarPerdida`**: marca ou desmarca a caixa como perdida, com autor e data.
- **`AdicionarProcesso`**: coloca um processo na caixa e devolve onde ele estava antes.
- `traduzirSetor`, `nulo`, `somenteDigitos`: ajudantes. O primeiro transforma FK de setor inexistente em mensagem
  clara; `nulo` faz texto vazio virar `NULL` no banco.

## 7.4 `mapa/mapa.go`: setores nas estantes da planta

- **`Posicoes`**: lista **fixa** das estantes válidas de cada andar (a1, m01... no 1º; p01, u01... no 2º). Tem de
  bater com o desenho do front (`ScriptMapa`, `MAPA_ANDARES`). O servidor **não confia** no id que vem do front:
  `valida` confere.
- **`Atribuicoes`**: estante → ids dos setores, na ordem (1º, 2º).
- **`SiglaPadrao`**: sugere a sigla pelas iniciais e números ("Prateleira 07" → "P07").
- **`NormalizarSigla`**: tira espaços, põe em maiúsculas, até 10 caracteres.
- **`Salvar`**: valida estante, quantidade (no máximo 2), setores repetidos e siglas. Numa transação, apaga as
  atribuições da estante e grava as novas, atualizando a sigla de cada setor. `SELECT ... FOR UPDATE` no setor
  impede que ele seja apagado no meio da operação.
