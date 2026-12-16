# 8. Models (3): processos perdidos

**Conceito:** quando um processo pedido não está na caixa onde deveria, ele vira **perdido** e ganha um **plano de
busca**: uma lista ordenada de caixas onde ele provavelmente foi parar por engano, dividida em 4 **POPs**
(procedimentos operacionais). O operador vai verificando as caixas. O processo termina **encontrado** ou, quando
todas as caixas foram vistas sem sucesso, **extraviado** (no banco, `esgotado`). Um extraviado pode ser
**reprocurado**.

Dois arquivos: `plano.go` (geração do plano, **pura**, sem banco) e `perdidos.go` (persistência e regras).

## 8.1 `plano.go`: como o plano é gerado

O plano reproduz exatamente o `gerarPlano_` do sistema antigo. O arquivo `testdata/planos_gas.json` tem planos
gerados pelo Apps Script, e o teste confere que o Go gera **os mesmos** (teste de paridade).

| POP | Ideia | Regra (`Existe.Plano`) |
|---|---|---|
| 1 | caixas **vizinhas** (erro de colocar na caixa ao lado) | origem −1..−X e +1..+X, alternando. Caixa 0 (sequencial): 1 até 2X à frente |
| 2 | **dígitos trocados** (digitou 1324 em vez de 1234) | todas as permutações dos dígitos (`Permutacoes`), sem repetir e sem a própria caixa |
| 3 | **dígito errado por 1** (3 no lugar de 2) | ±1 em cada dígito, sem "dar a volta" (`Variacoes`); no máximo 10, sem repetir as do POP 1 e 2 |
| 4 | **correlatas ao número do processo** + caixas personalizadas | `Candidatas`: o número inteiro (até 5 dígitos), os finais (5 a 2 dígitos) e os inícios (4 a 2), até 5 sugestões; depois as caixas que o operador acrescentou à mão |

Detalhes:

- **`Existe`** é um **tipo função** (`func(int) bool`) que diz se uma caixa existe. Em produção vem do cadastro
  (`CaixasExistentes`); nos testes de paridade é `nil`, e vale a faixa do sistema antigo (1 a 12500). Com isso o mesmo
  algoritmo serve aos dois casos, sem `if` espalhado. Também é usado pela tela Caixas para sugerir onde procurar uma
  caixa perdida.
- **`Permutacoes`** é recursiva:
  - em cada nível escolhe um dígito ainda não usado;
  - o mapa `usados` evita repetir permutações quando há dígitos iguais (1123);
  - `vistos` junta os resultados como **números**, então "0123" e "123" contam como um só.
- **`Plano` (tipo `map[int][]ItemPlano`)**: chave = POP. `CaixasUnicas` (conjunto), `Total` e `EtapaDaCaixa`
  (primeiro POP em que a caixa aparece).
- **A caixa de origem não entra no plano**: ela já foi verificada quando se constatou que o processo sumiu.
- **`RaioValido`**: de 1 a 50, padrão 5.

## 8.2 `perdidos.go`: estados e leitura

- **Estados (L20-26)**: `em_pesquisa`, `encontrado`, `esgotado`. O mapa `Rotulo` converte para a tela
  ("Extraviado"). O nome interno ficou `esgotado` por compatibilidade com os dados migrados; só o rótulo mudou.
- **`Busca`**: tudo o que a tela precisa de uma busca, incluindo a **busca anterior** do mesmo processo (para o aviso
  "já procurado em ...") e os dados de reprocura.
- **`selBusca`**: uma consulta que já traz o total do plano e quantas caixas foram verificadas (subconsultas
  agregadas), evitando uma consulta por card.
- **`Ordenar`**: grupo 0 = em pesquisa **já iniciada**, 1 = em pesquisa sem nenhuma caixa vista, 2 = encerradas.
  Nos dois primeiros, o mais requisitado e depois o mais antigo; nas encerradas, as mais recentes. `sort.SliceStable`
  mantém a ordem original em caso de empate.
- **`Listar`**: até 300 buscas; **`EmPesquisaOrdenados`**: só as em pesquisa (dashboard).
- **`LerPlano` / `gravarPlano`**: o plano é guardado em duas tabelas.
  - `perdido_plano_caixas` tem uma linha por caixa e é a referência das verificações.
  - `perdido_plano_itens` tem uma linha por caixa e POP, com motivo e ordem.

  `gravarPlano` apaga e regrava. O histórico de verificações **sobrevive**, porque `perdido_verificacoes`
  aponta só para a busca.
- **`Verificacoes` / `CarregarDetalhe`**: histórico (mais recente primeiro) e o pacote completo do card aberto.

## 8.3 Registrar um perdido: `novoPerdido`, `RegistrarDaFila`, `Criar`

`novoPerdido` roda **dentro de uma transação** e começa com uma **trava nomeada** (`database.Bloquear`, chave
`perdido:<número>/<ano>`). Se duas pessoas marcarem o mesmo processo como perdido ao mesmo tempo, a segunda espera a
primeira terminar e cai no caso "já em pesquisa", em vez de criar duas buscas.

Três casos:

1. **Já em pesquisa:** soma `requisitado_vezes` (`UPDATE ... RETURNING`) e devolve `JaEmPesquisa`.
2. **Já foi procurado antes** (busca encerrada): cria uma busca nova, ligada à anterior (`busca_anterior_id`), com o
   contador acumulado. A mensagem avisa "Processo já encontrado/procurado em dd/mm/aaaa".
3. **Nunca perdido:** busca nova.

A **caixa de origem** segue uma prioridade:

- na tela Perdidos, a caixa digitada pelo usuário (`preferirInformada`);
- na fila, a caixa do índice de processos e, se não houver, a informada;
- sem nenhuma das duas, devolve o erro `CAIXA_OBRIGATORIA`, e o front pede a caixa.

O código legível da busca (`P123`) vem da mesma sequência do `id`.

- **`RegistrarDaFila`**: transforma um pedido de desarquivo da fila em perdido e marca a pendência como `perdido`,
  ligada à busca.
- **`Criar`**: cadastro manual. Se existir pedido de desarquivo aberto do mesmo processo, liga os dois.

## 8.4 `Verificar`

1. Trava a busca (`SELECT ... FOR UPDATE`) e exige `em_pesquisa`.
2. Descobre o POP da caixa (`min(pop)`); fora do plano, recusa.
3. Insere a verificação. Caixa já verificada viola a chave primária e vira a mensagem "já foi verificada".
4. Os **gatilhos do banco** (capítulo 4) encerram a busca: encontrado na hora, ou esgotado quando não sobra caixa.
5. Relê o status para montar a mensagem. Se achou, **atualiza a caixa do processo** no índice: o próximo pedido
   desse processo já vai para a caixa certa.

## 8.5 Edição, caixas personalizadas, reprocura e exclusão

- **`Editar` / `editarTx`**:
  - recalcula o plano com o novo número, caixa ou raio, **preservando as caixas personalizadas** do POP 4;
  - se o plano novo só tiver caixas já verificadas, pede "Aumente o raio";
  - se o novo número já estiver em outra busca ativa (`busca_ativa_uq`), explica o conflito.
- **`AdicionarCaixa`**: caixa personalizada no POP 4. Recusa duplicata, caixa já verificada e plano antigo
  (versão 1, migrado), que precisa ser editado antes.
- **`RemoverCaixa`**: só caixa personalizada ainda não verificada, e só se continuar sobrando caixa pendente.
- **`Reprocurar`**:
  - só para **extraviado**: volta para `em_pesquisa`, limpa `encerrado_em` e soma `reprocuras` com data e autor;
  - as verificações continuam lá; se vier um raio maior, reaproveita `editarTx` para ampliar o plano;
  - recusa se houver outra busca ativa do processo;
  - não precisa mexer em gatilho: o encerramento automático volta a valer na próxima verificação.
- **`Excluir`**: se a busca estava em pesquisa, **devolve à fila** os pedidos que tinham virado "perdido". Se já
  existe outro pedido aberto do mesmo processo, soma os contadores nele em vez de duplicar.
- **`Grafico`**: registros e encerramentos por dia (últimos 30 dias com movimento), com `UNION ALL` de dois eventos
  e `GROUP BY dia`.
- **`CaixasExistentes`**: carrega o conjunto de caixas cadastradas uma vez por operação e devolve uma `Existe`
  (*closure* sobre o mapa).
