# Apostila: desenvolvimento em Go + front-end, com o SCOACI como exemplo

Esta apostila ensina Go e front-end web **do básico ao avançado**. Todo conceito aparece em **código real deste
repositório**: você aprende a linguagem e, ao mesmo tempo, aprende o sistema.

**Para quem é:** quem já programou em alguma linguagem (PHP, Java, Python, JS, VBA...) e vai manter ou evoluir o
SCOACI.

**Como estudar:**

1. leia o módulo;
2. abra os arquivos citados e encontre o trecho;
3. faça os exercícios.

Os exercícios marcados com 🧪 rodam localmente sem mexer em produção. As respostas comentadas estão no fim de cada
módulo.

**Pré-requisitos:** Go 1.24, Git, um editor (VS Code com a extensão Go), PostgreSQL local (ou Docker) e Chrome.
Instalação e comandos estão em [`docs/DESENVOLVIMENTO.md`](DESENVOLVIMENTO.md). Para entender o projeto por dentro,
consulte o [manual do desenvolvedor](manual/README.md).

## Sumário

**Parte I — Go**

1. Primeiros passos: pacote, `main`, compilar e rodar
2. Tipos, structs, métodos e ponteiros
3. Interfaces: o "contrato implícito"
4. Erros como valores
5. Funções como valores, closures, `defer` e `recover`
6. HTTP com a biblioteca padrão: handlers e middlewares
7. JSON e *struct tags*
8. Banco de dados com `database/sql`
9. Transações e concorrência no banco
10. Concorrência em Go: goroutines e `sync.Mutex`
11. `embed`, build tags e o binário único
12. Testes: unidade, tabela de casos, banco real e HTTP
13. Ferramentas da linguagem: `go/ast` para testar a arquitetura
14. Segurança com a biblioteca padrão

**Parte II — Front-end**

15. HTML e Tailwind: a anatomia de uma tela
16. JavaScript moderno: `const`, arrow functions, templates, `async/await`
17. DOM e XSS: `innerHTML` × `textContent` e a função `esc`
18. Falando com o servidor: `fetch`, `Proxy` e o envelope
19. Armazenamento no navegador e LGPD
20. CSS de tema, layout de altura cheia e o teclado do celular
21. PWA: manifest, service worker e notificações push
22. Avançado: SVG (mapa) e PDF gerado à mão

**Parte III — Projeto guiado**

23. Uma funcionalidade de ponta a ponta: "Mural de recados"
24. Checklist de pull request

---

# Parte I — Go

## 1. Primeiros passos: pacote, `main`, compilar e rodar

Todo arquivo Go começa com `package nome`. Uma pasta = um pacote. O programa começa na função `main` do pacote
`main`.

```go
// cmd/server/main.go
func main() {
	if err := executar(os.Args[1:]); err != nil {
		slog.Error("encerrado com erro", "erro", err.Error())
		os.Exit(1)
	}
}
```

Pontos para notar:

- **`os.Args[1:]`** é uma *fatia* (*slice*) dos argumentos sem o nome do programa. Em `./scoaci migrar up`, ela
  vale `["migrar","up"]`.
- **`if err := ...; err != nil`**: declaração curta dentro do `if`. A variável só existe ali dentro.
- **Visibilidade por letra maiúscula:** `Carregar` (maiúscula) é exportada para outros pacotes; `executar`
  (minúscula) é privada do pacote. Não existe `public`/`private` em Go.
- **`go.mod`** define o nome do módulo (`module scoaci`). Por isso os imports internos são `scoaci/internal/...`.
- A pasta **`internal/`** é especial: só o próprio módulo importa o que está nela.

Comandos essenciais:

```bash
go run ./cmd/server servir              # compila e roda
go build -o scoaci ./cmd/server         # gera o binário
go vet ./...                            # análise de erros comuns
gofmt -l .                              # lista arquivos fora do formato padrão
go test ./...                           # todos os testes
```

**Por que Go no SCOACI:**

- gera **um binário único** que sobe em milissegundos, o que importa na Vercel, onde a função "acorda" a cada
  acesso;
- tipagem forte e uma biblioteca padrão que já tem HTTP, JSON, criptografia e testes.

### Exercícios

1. 🧪 Rode `go run ./cmd/server ajuda` (ou um comando inexistente) e encontre em `main.go` o `switch` que decide o
   que fazer.
2. Abra `internal/config/config.go`. Liste três funções exportadas e duas privadas.
3. Por que o pacote `internal/model/erros` pode ser usado por `internal/controller`, mas não por outro projeto que
   importe o SCOACI?

<details><summary>Respostas</summary>

1. O `switch cmd` em `executar` trata `servir`, `migrar` e outros; o `default` devolve um erro de comando
   desconhecido.
3. Por causa da regra da pasta `internal/`: só código dentro de `scoaci/` pode importá-la.
</details>

---

## 2. Tipos, structs, métodos e ponteiros

Uma `struct` agrupa campos. Um **método** é uma função com *receptor*.

```go
// internal/model/erros/erros.go
type Negocio struct {
	Codigo   string
	Mensagem string
	Dados    any
}

func (e *Negocio) Error() string { return e.Codigo + ": " + e.Mensagem }

func Novo(codigo, mensagem string) *Negocio { return &Negocio{Codigo: codigo, Mensagem: mensagem} }
```

Conceitos:

- **`any`** é qualquer tipo (o antigo `interface{}`).
- **`&Negocio{...}`** cria o valor e devolve um **ponteiro** (`*Negocio`). Com ponteiro, todos compartilham o mesmo
  objeto, e um método com receptor ponteiro pode alterá-lo.
- **Construtor é só uma função comum** (`Novo`, `NovoLimitador`). Go não tem `new Classe()`.
- **Valor zero:** variáveis começam "zeradas" (`""`, `0`, `nil`, `false`). Um `Negocio{}` tem tudo vazio, sem erro.

Mais exemplos no código:

- `perdidos.Busca` (um processo perdido com todos os campos);
- `rpc.Sessao` (quem está logado).

### Exercícios

1. Em `internal/model/perdidos/perdidos.go`, ache a struct `Busca`. Quais campos são ponteiros (`*time.Time`,
   `*string`)? Por que ponteiro ali?
2. 🧪 Escreva num arquivo de teste: `e := erros.Novo("X", "y"); fmt.Println(e)`. O que imprime, e por quê?

<details><summary>Respostas</summary>

1. São os campos que podem ser **nulos** no banco, como `ReprocuradoEm`: `nil` representa "não tem". Um
   `time.Time` comum não teria como dizer "vazio".
2. Imprime `X: y`. O `fmt` chama o método `Error()` porque `*Negocio` satisfaz a interface `error`.
</details>

---

## 3. Interfaces: o "contrato implícito"

Uma interface é uma lista de métodos. **Qualquer tipo que tenha esses métodos já a implementa**, sem declarar nada.

```go
// internal/platform/database/database.go
type Executor interface {
	ExecContext(ctx context.Context, q string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, q string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, q string, args ...any) *sql.Row
}
```

Tanto `*sql.DB` (o pool) quanto `*sql.Tx` (uma transação) têm esses três métodos. Por isso as funções dos models
recebem `ex database.Executor` e funcionam **dentro ou fora** de uma transação:

```go
// internal/model/pendencias/pendencias.go
func Confirmar(ctx context.Context, ex database.Executor, id int64, usuario string) (*Registro, error) {
```

Outro exemplo, bem elegante: o pacote `erros` descobre o código de erro do PostgreSQL **sem depender do driver**.
Ele só exige "algo que tenha `SQLState()`":

```go
var e interface{ SQLState() string }
if errors.As(err, &e) {
	return e.SQLState()
}
```

**Por que isso importa:** em produção o driver é o pgx; nos testes, o `pgmini`. A interface desacopla os dois.

### Exercícios

1. A interface `error` da linguagem tem um único método. Qual?
2. Encontre outra função de model que receba `database.Executor` e uma que receba `*sql.Tx` diretamente. Por que a
   segunda exige transação?

<details><summary>Respostas</summary>

1. `Error() string`.
2. Um exemplo é `database.Bloquear(ctx, tx, chave)`: a trava `pg_advisory_xact_lock` só vale até o fim da
   transação, então ela só faz sentido com uma.
</details>

---

## 4. Erros como valores

Go não tem exceções. Funções que podem falhar devolvem `(resultado, error)`, e você **verifica sempre**.

```go
r, err := pendencias.Confirmar(c.Ctx(), a.DB, idDe(d.ID), c.Sessao.Nome)
if err != nil {
	return rpc.Resultado{}, err
}
```

O SCOACI separa dois tipos de erro:

| Tipo | Exemplo | O que o usuário vê |
|---|---|---|
| **De negócio** (`*erros.Negocio`) | "A pendência mudou ou já foi atendida." (`DESATUALIZADO`) | a mensagem exata, no modal certo |
| **Inesperado** (qualquer outro `error`) | queda do banco, defeito | "Erro interno" + id da requisição; o detalhe vai **só para o log** |

```go
// internal/model/erros/erros.go
func Como(err error) *Negocio {
	var n *Negocio
	if errors.As(err, &n) {
		return n
	}
	return nil
}
```

Ferramentas:

- **`errors.As`** procura um tipo dentro de uma cadeia de erros;
- **`errors.Is`** compara com um valor específico;
- **`fmt.Errorf("abrir banco: %w", err)`** "embrulha" o erro, acrescentando contexto sem perder o original.

**Por que separar:** mensagens de negócio ajudam o usuário. Detalhes internos (SQL, caminhos) ajudariam um atacante,
por isso nunca vão para a tela. Isso é testado em `TestSegurancaErrosNaoVazamDetalhes`.

### Exercícios

1. Ache em `internal/platform/httpx` a função que converte `error` em envelope (`DeErro`). O que ela faz com um
   erro que não é `*erros.Negocio`?
2. 🧪 Escreva um teste que crie `fmt.Errorf("camada: %w", erros.Novo(erros.Duplicado, "já existe"))` e verifique
   que `erros.Como` ainda encontra o código `DUPLICADO`.

<details><summary>Respostas</summary>

1. Ela registra o erro no log com o id da requisição e devolve `ERRO_INTERNO` com uma mensagem genérica.
</details>

---

## 5. Funções como valores, closures, `defer` e `recover`

Em Go, funções são valores: podem ser passadas, guardadas e devolvidas. Uma **closure** "lembra" as variáveis de
onde foi criada.

O exemplo mais importante do projeto é a transação:

```go
// internal/platform/database/database.go
func Transacao(ctx context.Context, db *sql.DB, fn func(tx *sql.Tx) error) error {
	var err error
	for tentativa := 0; tentativa < 3; tentativa++ {
		err = umaTransacao(ctx, db, fn)
		if err == nil || !erros.Concorrencia(err) {
			return err
		}
		time.Sleep(time.Duration(20*(tentativa+1)) * time.Millisecond)
	}
	return err
}

func umaTransacao(ctx context.Context, db *sql.DB, fn func(tx *sql.Tx) error) (err error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() {
		if p := recover(); p != nil {
			_ = tx.Rollback()
			panic(p)
		}
		if err != nil {
			_ = tx.Rollback()
		}
	}()
	if err = fn(tx); err != nil {
		return err
	}
	return tx.Commit()
}
```

Linha a linha:

- **`fn func(tx *sql.Tx) error`**: quem chama passa "o que fazer dentro da transação". A função cuida de abrir,
  confirmar, desfazer e repetir.
- **`for tentativa := 0; tentativa < 3; tentativa++`**: o único laço de Go é o `for`.
- **`erros.Concorrencia(err)`**: os códigos 40001 (serialização) e 40P01 (deadlock) significam "tente de novo". Por
  isso há até 3 tentativas, com espera crescente (20, 40 ms).
- **`(err error)` no retorno**: o retorno é *nomeado*, e o `defer` consegue **ler** o erro final.
- **`defer`** roda quando a função termina, por qualquer caminho. É o `finally` de Go.
- **`recover()`** captura um `panic` (falha grave). O código desfaz a transação e relança o `panic`. Nunca fica
  transação pendurada.

Uso típico:

```go
err := database.Transacao(ctx, db, func(tx *sql.Tx) error {
	if err := database.Bloquear(ctx, tx, "perdido:"+chave); err != nil {
		return err
	}
	// ... várias gravações que precisam acontecer juntas ...
	return nil
})
```

### Exercícios

1. Explique o que aconteceria se o `defer` não existisse e `fn` devolvesse erro.
2. Por que o `time.Sleep` cresce a cada tentativa?
3. 🧪 Em `perdidos.go`, encontre uma chamada a `database.Transacao` e descreva o que acontece dentro da closure.

<details><summary>Respostas</summary>

1. A transação ficaria aberta, segurando uma conexão e travas, até expirar.
2. É um *backoff*: dá tempo para a outra transação em conflito terminar e reduz a chance de colidir de novo.
</details>

---

## 6. HTTP com a biblioteca padrão: handlers e middlewares

Em Go, um servidor web é qualquer coisa que implemente `http.Handler`, ou seja, que tenha o método
`ServeHTTP(w, r)`. `http.HandlerFunc` transforma uma função comum em handler.

Um **middleware** é uma função que recebe um handler e devolve outro, "embrulhando" o original:

```go
// internal/platform/httpx/middleware.go
func CabecalhosSeguranca(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
		h.Set("X-Frame-Options", "SAMEORIGIN")
		h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
		next.ServeHTTP(w, r)
	})
}
```

Um middleware **com parâmetro** é uma função que devolve um middleware:

```go
func LimitarCorpo(max int64) Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			r.Body = http.MaxBytesReader(w, r.Body, max)
			next.ServeHTTP(w, r)
		})
	}
}
```

Rotas: a partir do Go 1.22, o `http.ServeMux` entende **método e curinga**, como `mux.HandleFunc("POST
/api/rpc/{funcao}", ...)`, e `r.PathValue("funcao")` lê o curinga. Não precisa de framework.

A **ordem dos middlewares** importa. Veja `aplicacao.Construir`:

1. id da requisição;
2. recuperação de `panic`;
3. log;
4. cabeçalhos de segurança;
5. limite por IP;
6. CSRF;
7. limite de corpo;
8. rotas.

O id vem primeiro para aparecer em todos os logs. O limite vem antes do trabalho pesado.

### Exercícios

1. 🧪 Escreva um middleware `Cronometrar` que registre com `slog` quanto tempo cada requisição levou. Dica:
   `inicio := time.Now()` antes de `next.ServeHTTP` e `time.Since(inicio)` depois.
2. Em `internal/controller/http.go`, ache uma rota com curinga e o `r.PathValue` correspondente.
3. Por que `ExigirAJAX` (cabeçalho `X-Requested-With`) protege contra CSRF?

<details><summary>Respostas</summary>

3. Um site malicioso consegue disparar um formulário para o SCOACI com o cookie da vítima, mas o navegador **não
   deixa** outro site acrescentar cabeçalhos personalizados sem a permissão de CORS, que o SCOACI não dá. Sem o
   cabeçalho, a requisição é recusada.
</details>

---

## 7. JSON e *struct tags*

O pacote `encoding/json` converte structs em JSON e de volta. As **tags** dizem o nome do campo no JSON:

```go
// internal/controller/pendencias.go
type dadosProcesso struct {
	ID             any    `json:"id"`
	NumeroProcesso any    `json:"numeroProcesso"`
	AnoProcesso    any    `json:"anoProcesso"`
	Caixa          any    `json:"caixa"`
	DataHora       string `json:"dataHora"`
}
```

E a decodificação central do RPC:

```go
// internal/rpc/rpc.go
func (c *Chamada) Decodificar(v any) error {
	if len(c.Dados) == 0 || string(c.Dados) == "null" {
		return nil
	}
	if err := json.Unmarshal(c.Dados, v); err != nil {
		return erros.Novo(erros.DadosInvalidos, "Dados inválidos.")
	}
	return nil
}
```

Pontos para notar:

- **`any` nos campos:** o front antigo às vezes manda o número como texto (`"123"`), às vezes como número (`123`).
  Os campos aceitam os dois, e `comum.Processo` e `comum.Caixa` normalizam depois.
- **`json.RawMessage`** (o tipo de `c.Dados`) guarda o JSON cru, para decodificar mais tarde no tipo certo de cada
  rota.
- Tags úteis: `json:"nome,omitempty"` omite o campo vazio; `json:"-"` nunca serializa o campo.

### Exercícios

1. 🧪 Decodifique `{"id":"42"}` e `{"id":42}` em `dadosProcesso` e imprima o tipo de `ID` com `fmt.Printf("%T")`.
2. Ache um presenter em `internal/view/presenters.go` que use `omitempty`.

<details><summary>Respostas</summary>

1. Sai `string` no primeiro e `float64` no segundo: números JSON viram `float64` quando o destino é `any`.
</details>

---

## 8. Banco de dados com `database/sql`

O padrão de toda consulta tem quatro passos: **consulta com parâmetros**, percorrer as linhas, `Scan` e checar
`rows.Err()`.

```go
// internal/model/pendencias/pendencias.go (resumido)
rows, err := ex.QueryContext(ctx, `UPDATE pendencias p SET status = 'concluido', atendido_por = $3, atendido_em = now()
	FROM processos pr
	WHERE pr.id = p.processo_id AND p.tipo = $1 AND p.status = 'pendente' AND ($2 = '' OR p.registrado_por = $2)
	RETURNING pr.numero, pr.ano, p.criado_em`, tipo, lancadasPor, usuario)
if err != nil {
	return nil, err
}
defer rows.Close()
for rows.Next() {
	var n int64
	var a int
	var em time.Time
	if err := rows.Scan(&n, &a, &em); err != nil {
		return nil, err
	}
	// ...
}
if err := rows.Err(); err != nil {
	return nil, err
}
```

Regras de ouro (todas seguidas no projeto):

1. **Sempre `$1, $2...`, nunca concatenar valores no SQL.** O banco trata o parâmetro como dado, nunca como comando,
   e isso elimina a injeção de SQL. Há um teste de arquitetura que falha se alguém concatenar.
2. **`defer rows.Close()`** logo depois do erro, senão a conexão vaza.
3. **`rows.Err()`** depois do laço: um erro no meio da leitura só aparece ali.
4. **`context.Context` em toda chamada:** se o usuário fechar a aba ou estourar o prazo, a consulta é cancelada.
5. **`RETURNING`** (PostgreSQL) devolve o que foi alterado sem uma segunda consulta.
6. **Coluna que pode ser nula:** use `sql.NullString` ou ponteiro (`*string`).

### Exercícios

1. Leia `caixas.Listar` e identifique os quatro passos acima.
2. 🧪 Escreva no psql a consulta que conta as pendências abertas por tipo. Depois escreva a função Go
   `ContarAbertas(ctx, ex) (map[string]int, error)`.
3. Por que `($2 = '' OR p.registrado_por = $2)` em vez de dois SQL diferentes?

<details><summary>Respostas</summary>

3. Um único SQL fixo atende "todas" (`$2` vazio) e "só as minhas". Isso evita montar texto de SQL dinamicamente.
</details>

---

## 9. Transações e concorrência no banco

Duas pessoas podem clicar em "Confirmar" na mesma pendência no mesmo segundo. O SCOACI resolve isso **sem travas
explícitas**, com uma condição no próprio `UPDATE`:

```go
r, err := ex.ExecContext(ctx, `UPDATE pendencias SET status='concluido', atendido_por=$2, atendido_em=now()
	WHERE id=$1 AND status='pendente'`, id, usuario)
...
if n, _ := r.RowsAffected(); n == 0 {
	return nil, erros.Novo(erros.Desatualizado, "A pendência mudou ou já foi atendida.")
}
```

O primeiro clique muda o status; o segundo não encontra mais `status='pendente'`, afeta 0 linhas e recebe a
mensagem. Isso é **concorrência otimista**.

Outras técnicas usadas no projeto:

| Técnica | Onde | Para quê |
|---|---|---|
| Índice único **parcial** (`WHERE status='pendente'`) | migração 00001 | impossível ter duas pendências abertas iguais, mesmo em corrida |
| `INSERT ... ON CONFLICT DO UPDATE` + `(xmax = 0)` | `pendencias.RegistrarPedidos`, `acesso.Autenticar` | inserir ou atualizar num passo e saber qual dos dois aconteceu |
| `pg_advisory_xact_lock` | `database.Bloquear` em perdidos | serializar operações sobre "o mesmo processo" sem travar a tabela |
| Gatilhos (*triggers*) | `garante_adm`, `verificacao_encerra` | regras que valem para qualquer caminho de escrita |
| Repetir em 40001/40P01 | `database.Transacao` | conflitos de serialização e deadlock resolvidos sozinhos |

### Exercícios

1. Leia a seção "O1" da [auditoria](AUDITORIA.md). Explique com suas palavras por que devolver `nil` depois de um
   erro **dentro** da transação é um problema no PostgreSQL.
2. 🧪 Abra dois `psql`. Em ambos: `BEGIN; SELECT pg_advisory_xact_lock(hashtext('teste'));`. O que acontece com o
   segundo? E depois de `COMMIT` no primeiro?

<details><summary>Respostas</summary>

1. Depois de qualquer erro, o PostgreSQL marca a transação como abortada: tudo o que vier depois é recusado, e o
   `COMMIT` vira `ROLLBACK`. O código acha que deu certo, mas nada foi gravado, e o driver devolve erro no commit.
2. O segundo fica esperando e só continua quando o primeiro termina a transação.
</details>

---

## 10. Concorrência em Go: goroutines e `sync.Mutex`

Uma **goroutine** é uma função rodando em paralelo (`go f()`). Quando várias acessam o mesmo dado, é preciso um
`sync.Mutex`.

O limitador de requisições por IP é um ótimo exemplo, porque cada requisição HTTP roda na sua própria goroutine:

```go
// internal/platform/httpx/protecao.go (resumido)
type Limitador struct {
	mu     sync.Mutex
	taxa   float64 // fichas por segundo
	rajada float64
	baldes map[string]*balde
	agora  func() time.Time
}

func (l *Limitador) Permitir(chave string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	agora := l.agora()
	b, ok := l.baldes[chave]
	if !ok {
		b = &balde{fichas: l.rajada, visto: agora}
		l.baldes[chave] = b
	}
	b.fichas = min(l.rajada, b.fichas+agora.Sub(b.visto).Seconds()*l.taxa)
	b.visto = agora
	if b.fichas < 1 {
		return false
	}
	b.fichas--
	return true
}
```

Conceitos:

- **Balde de fichas (*token bucket*):** cada IP tem um balde que enche com o tempo (`taxa`) até o limite (`rajada`).
  Cada requisição gasta uma ficha; sem ficha, a resposta é 429.
- **`Lock` + `defer Unlock`:** só uma goroutine por vez mexe no mapa. Um `map` de Go acessado em paralelo sem trava
  derruba o programa.
- **`agora func() time.Time`:** o relógio é um campo. Nos testes, troca-se por um relógio falso, e dá para testar
  "um minuto depois" sem esperar.

Goroutine "depois da resposta": `espelharAposEscrita` dispara o envio à planilha em segundo plano. Veja na auditoria
(N4) o cuidado que isso exige em ambiente serverless.

### Exercícios

1. 🧪 Teste o `Limitador` com um relógio falso: rajada 3, então a quarta chamada é negada; avance 60 s, e ele volta
   a permitir.
2. 🧪 Rode `go test -race ./internal/platform/httpx/` (o detector de corrida de dados do Go).

---

## 11. `embed`, build tags e o binário único

```go
// web/embed.go
//go:embed all:dist
var Dist embed.FS

//go:embed tt/origem tt/ponte
var TT embed.FS
```

O comentário `//go:embed` coloca arquivos **dentro do binário** na compilação. O SCOACI embute assim:

- a página pública;
- as migrações SQL (`migrations/embed.go`);
- a Tabela de Temporalidade.

Resultado: **um arquivo só para publicar**, e o que foi testado é exatamente o que roda.

**Build tags** escolhem arquivos na compilação. `driver_pgx.go` só entra **sem** a tag `semdriver`;
`driver_sem.go` só entra **com** ela. Assim, `go build -tags semdriver` compila sem baixar o pgx (útil sem
internet), e os testes usam o driver mínimo `pgmini`.

### Exercícios

1. Abra `cmd/server/driver_sem.go` e ache a linha `//go:build`. O que ela diz?
2. Por que a Tabela de Temporalidade fica em `embed.FS` em vez de ser lida do disco em tempo de execução?

<details><summary>Respostas</summary>

2. Na Vercel não há uma pasta de arquivos garantida junto da função. Embutido, o conteúdo está sempre lá e é
   versionado com o código.
</details>

---

## 12. Testes: unidade, tabela de casos, banco real e HTTP

Arquivos `*_test.go`, funções `TestXxx(t *testing.T)`.

**Tabela de casos** é o estilo mais idiomático:

```go
// internal/model/mapa/mapa_test.go
func TestSiglaPadrao(t *testing.T) {
	for nome, esperado := range map[string]string{"Prateleira 07": "P07", "Arquivo Geral": "AG",
		"estante 12 b": "E12B", "Setor de Obras Públicas 2020": "SDOP2020"} {
		if s := mapa.SiglaPadrao(nome); s != esperado {
			t.Errorf("%q: %q (esperado %q)", nome, s, esperado)
		}
	}
}
```

**Com banco real**, cada teste ganha um banco novo, já migrado e apagado no fim:

```go
func TestEstantesDoMapa(t *testing.T) {
	db := testsupport.Banco(t)
	ctx := context.Background()
	s6, _ := caixas.SalvarSetor(ctx, db, 0, "Prateleira 06", "", "", 0)
	...
	if err := mapa.Salvar(ctx, db, 1, "x99", []mapa.Item{{SetorID: s6}}); codigo(err) != erros.DadosInvalidos {
		t.Fatalf("estante inexistente: %v", err)
	}
```

Ferramentas:

- **`t.Errorf`** registra a falha e continua; **`t.Fatalf`** registra e para o teste.
- **`t.Helper()`** faz a falha apontar para a linha de quem chamou a função auxiliar.
- **`t.Cleanup(func(){...})`** registra uma limpeza para o fim do teste.
- **`httptest.NewServer(handler)`** sobe o sistema inteiro numa porta local para os testes ponta a ponta
  (`internal/aplicacao/e2e_test.go`).

**Por que banco real e não *mock*:** metade das regras do SCOACI está no PostgreSQL (índices, gatilhos, `ON
CONFLICT`). Um *mock* não testaria nada disso.

> ⚠️ Sem PostgreSQL, esses testes **pulam**. Rode com `-v` e procure `SKIP`. Veja T1 na auditoria.

### Exercícios

1. 🧪 Rode `go test -v ./internal/model/mapa/` com e sem o PostgreSQL ligado e compare.
2. 🧪 Acrescente um caso à tabela de `TestSiglaPadrao` (ex.: `"Caixa 3"`). Primeiro escreva o esperado, depois
   rode.
3. Leia `TestSegurancaPerfisEmTodasAsRotas`. Quais rotas ele percorre? Uma rota nova entra nele sozinha?

<details><summary>Respostas</summary>

3. Ele percorre o mapa `rotasGAS` (as rotas herdadas do Apps Script): confirma que sem sessão vem
   `SESSAO_EXPIRADA` e, nas marcadas `SoAdmin`, que um perfil comum recebe `SEM_PERMISSAO`. Uma rota nova **não**
   entra sozinha. A sessão continua garantida pelo despachante do RPC, mas o perfil precisa de teste próprio ou de
   uma entrada nesse mapa. É o achado T4 da auditoria; um bom exercício é corrigi-lo.
</details>

---

## 13. Ferramentas da linguagem: `go/ast` para testar a arquitetura

O Go traz o próprio *parser* na biblioteca padrão. `testes/arquitetura` usa esse *parser* para ler o código como
árvore e impor as regras do MVC:

```go
f, err := parser.ParseFile(fset, p, nil, 0)
for _, im := range f.Imports {
	a.imports = append(a.imports, strings.Trim(im.Path.Value, `"`))
}
```

Com a lista de imports de cada pacote, o teste reprova, por exemplo, um model que importe o controller. **Regras de
arquitetura viram testes**: não dependem de revisão humana.

### Exercícios

1. 🧪 Crie temporariamente um import de `scoaci/internal/controller` num model e rode
   `go test ./testes/arquitetura/`. Leia a mensagem e desfaça a mudança.
2. Proponha uma regra nova (ex.: "nenhum pacote fora de `platform/logging` chama `fmt.Println`") e esboce o teste.

---

## 14. Segurança com a biblioteca padrão

| Necessidade | Pacote | Onde no SCOACI |
|---|---|---|
| Aleatório imprevisível (tokens) | `crypto/rand` | sessões, nomes de banco de teste, tópicos ntfy |
| Hash de senha lento | `crypto/pbkdf2` (600 mil iterações, SHA-256) | `acesso` |
| Comparação sem vazar tempo | `crypto/subtle.ConstantTimeCompare`, `hmac.Equal` | `acesso`, `seguranca` |
| Assinatura de dados (portão, captcha) | `crypto/hmac` | `seguranca.Assinador` |
| Hash do token de sessão no banco | `crypto/sha256` | `acesso` (o banco nunca guarda o token em si) |
| Criptografia do Web Push | `crypto/ecdh`, `crypto/aes`, `crypto/cipher` (AES-GCM) | `platform/webpush` |

Conceitos:

- **Nunca use `math/rand` para segredos**; use `crypto/rand`.
- **Comparar com `==` vaza tempo:** a comparação para no primeiro byte diferente, e um atacante mede isso. Use as
  funções de tempo constante.
- **Guardar só o hash do token** significa que, se o banco vazar, as sessões não podem ser usadas.

### Exercícios

1. Leia `acesso.go` e explique o "rehash" de senhas antigas, vindas do Apps Script, no primeiro login.
2. Por que o captcha é assinado com HMAC em vez de guardado no banco?

<details><summary>Respostas</summary>

1. Se o hash gravado está no formato antigo e a senha confere, o sistema regrava a senha no formato novo (PBKDF2).
   A migração das senhas acontece aos poucos, sem que ninguém precise trocar a sua.
2. O desafio e a resposta esperada viajam assinados no próprio token: o servidor confere a assinatura sem consultar
   o banco, e isso não acorda o Neon. Veja a ressalva de *replay* em S5 da auditoria.
</details>

---

# Parte II — Front-end

## 15. HTML e Tailwind: a anatomia de uma tela

Cada tela tem dois arquivos em `web/src`:

- **`View<Nome>.html`**: o HTML da seção (`<section id="view-nome" class="hidden">`);
- **`Script<Nome>.html`**: o `<script>` com o objeto da tela.

O `Index.html` junta tudo com `<?!= include('ViewNome') ?>`, sintaxe herdada do Apps Script e resolvida no build
por `internal/webbuild`.

**Tailwind** é CSS por classes utilitárias: `class="flex items-center gap-2 p-4 rounded-xl bg-white
dark:bg-slate-800"`. Em vez de inventar `.cartao-titulo`, você compõe o visual na hora.

- **Vantagem:** consistência e nenhum CSS morto.
- **Desvantagem:** HTML mais verboso.

Componentes repetidos (`sca-*`) e o tema ficam em `Style.html`.

### Exercícios

1. Abra `ViewPerdidos.html` e identifique as duas linhas do topo (ações; busca + filtro).
2. 🧪 Mude localmente um `gap-2` para `gap-6` e veja o efeito. Desfaça a mudança.

---

## 16. JavaScript moderno

O núcleo da comunicação mostra quase todo o JavaScript moderno:

```js
// web/src/ScriptCore.html (resumido)
const Api = {
  _emVoo: new Map(),
  chamar(rota, args = {}, opts = {}) {
    const chave = rota + '|' + JSON.stringify(args);
    if (this._emVoo.has(chave)) return this._emVoo.get(chave);
    const p = this.rpc('api', [Sessao.token, rota, args], opts.silencioso)
      .then(res => {
        if (res && res.ok) {
          if (opts.sucesso && res.message) Modal.sucesso(res.message);
          return res;
        }
        this.tratarErro(res);
        return null;
      })
      .finally(() => this._emVoo.delete(chave));
    this._emVoo.set(chave, p);
    return p;
  },
```

| Recurso | No trecho |
|---|---|
| `const` (não reatribui) / `let` | `const chave`, `const p` |
| Parâmetros com valor padrão | `args = {}, opts = {}` |
| *Arrow function* | `res => { ... }` |
| `Promise` + `.then/.finally` | o resultado da chamada |
| `Map` | `_emVoo`, as chamadas em andamento |
| Objeto literal como módulo | `const Api = { ... }` |

Nas telas, o mesmo fluxo aparece com **`async/await`**, que é mais legível:

```js
async carregar() {
  const res = await Api.chamar('tt.casosListar', { filtro: this.filtro }, { silencioso: true });
  if (!res) { lista.innerHTML = ''; return; }
  this.dados = res.data;
  ...
}
```

**Deduplicação:** se a mesma rota com os mesmos dados já está em andamento, devolve-se **a mesma Promise**. Um
duplo clique não grava duas vezes.

### Exercícios

1. Reescreva mentalmente `chamar` usando `async/await`. O que muda na deduplicação?
2. 🧪 No console do navegador, logado: `await Api.chamar('notificacoes.sincronizar', {})` (ou outra rota de leitura).
   Examine o envelope.

---

## 17. DOM e XSS: `innerHTML` × `textContent` e a função `esc`

```js
const esc = s => String(s ?? '').replace(/[&<>"']/g, c => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c]));
```

- **`innerHTML`** interpreta HTML. Se um texto do usuário (nome de setor, descrição de OS) contiver
  `<img src=x onerror=...>`, o código **roda**: isso é XSS. Por isso todo dado vindo do usuário passa por `esc()`
  antes de entrar num template.
- **`textContent`** nunca interpreta HTML. Os modais (`Modal.aviso`, `Modal.erro`) usam `textContent` para a
  mensagem.
- `??` (*nullish coalescing*): `s ?? ''` troca `null`/`undefined` por vazio, mas mantém `0`.

**Por que isso é crítico aqui:** o token de sessão está acessível ao JavaScript (auditoria S9). Um XSS seria
sequestro de sessão.

### Exercícios

1. 🧪 Cadastre localmente um setor chamado `<b>teste</b>` e veja como aparece na tela de caixas. O negrito aparece?
   Por quê?
2. Ache em `ScriptOS.html` um lugar que usa `esc(` e um que usa `textContent`.

---

## 18. Falando com o servidor: `fetch`, `Proxy` e o envelope

O front antigo chamava o servidor assim (Apps Script):
`google.script.run.withSuccessHandler(ok).withFailureHandler(erro).funcao(a, b)`.

Para **não reescrever o front**, `web/transporte/ScriptTransporte.html` recria esse objeto com um **`Proxy`**, que
intercepta qualquer nome de propriedade:

- `google.script.run.<qualquer>(...args)` vira `fetch('/api/rpc/<qualquer>', {method:'POST', body:
  JSON.stringify({args})})`;
- vão junto o cabeçalho `X-Requested-With: scoaci` (CSRF) e um prazo de 60 s com `AbortController`.

A resposta é sempre o **envelope**:

```json
{ "ok": false, "code": "DESATUALIZADO", "message": "A pendência mudou ou já foi atendida.", "data": null }
```

`Api.tratarErro` escolhe o modal pelo `code`:

- `SESSAO_EXPIRADA` → volta ao login;
- `SEM_PERMISSAO` → modal de permissão;
- regras de negócio → aviso;
- o resto → erro.

### Exercícios

1. 🧪 No DevTools (aba Network), confirme uma pendência e examine a requisição e a resposta.
2. Explique por que o `Proxy` permitiu migrar do Apps Script **sem mudar** os `Script*.html`.

---

## 19. Armazenamento no navegador e LGPD

- `localStorage` persiste; `sessionStorage` dura até fechar a aba; cookies vão ao servidor.
- **Sempre dentro de `try/catch`**: navegação privada, cota cheia ou bloqueio lançam exceção.
- `ScriptStorage.html` centraliza isso em `Armazenamento` e `Consentimento`. **Nada é guardado sem o aceite**
  (LGPD), com exceção do estritamente necessário.
- O botão do assistente guarda a conversa no `localStorage` para persistir entre páginas. O tema fica num cookie
  (`sca_tema`), lido no `<head>` antes do CSS para a página não "piscar".

### Exercícios

1. 🧪 No DevTools (aba Application), veja o que o SCOACI grava antes e depois de aceitar os cookies.
2. Por que o tema é lido **antes** do CSS carregar?

---

## 20. CSS de tema, layout de altura cheia e o teclado do celular

- **Variáveis CSS** (`--cor-fundo`, ...) por tema: `html[data-tema=escuro] { --cor-fundo: ... }`. Trocar o tema é
  trocar um atributo. `Tema.cor('--var')` lê o valor para gráficos e PDF.
- **`100dvh`** (altura dinâmica da tela): no celular, `100vh` ignora a barra do navegador; `dvh` acompanha.
- **`visualViewport`**: quando o teclado abre, a área visível encolhe. O botão do assistente escuta
  `visualViewport.resize` e reposiciona o painel acima do teclado.
- A tela de Temporalidade calcula a altura do `<iframe>` para **a página não rolar**: só a tabela rola
  (`ttAjustarAltura`).

### Exercícios

1. 🧪 No DevTools, ative a emulação de celular e abra o assistente. Observe o reposicionamento.
2. Encontre em `Style.html` as regras do grupo do menu (`MenuGrupos`) e explique a animação de abrir e fechar.

---

## 21. PWA: manifest, service worker e notificações push

- **`manifest.webmanifest`**: nome, ícones e `start_url` (`/app`). Com ele, o navegador oferece "Instalar app".
- **`sw.js`** (*service worker*) é um script que roda **fora** da página e intercepta as requisições. O SCOACI:
  - **nunca** guarda em cache `/app`, `/api` ou `/interno` (dados e telas internas sempre frescos);
  - guarda só os arquivos estáticos públicos;
  - mostra `offline.html` quando não há rede.
- **Web Push**: o navegador gera uma inscrição. O servidor (Go, `platform/webpush`) criptografa a mensagem (RFC
  8291) e assina com VAPID; o `sw.js` recebe o evento `push` e mostra a notificação, mesmo com o site fechado.

### Exercícios

1. 🧪 No DevTools (Application → Service Workers), veja o `sw.js` registrado. Marque "Offline" e recarregue `/`.
2. Por que é perigoso guardar `/api` em cache num service worker?

---

## 22. Avançado: SVG (mapa) e PDF gerado à mão

- **Mapa (`ScriptMapa.html`)**: a planta é **SVG gerado por JavaScript** a partir de coordenadas
  (`MAPA_ANDARES`). Cada estante é um `<rect>` clicável. Zoom e arraste usam `viewBox` e eventos de ponteiro
  (*pointer events*, que funcionam com mouse e toque).
- **PDF dos perdidos (`ScriptPerdidos.html`, `PrDoc`)**: um gerador de PDF **escrito à mão**, sem biblioteca. Ele:
  - monta os objetos do formato PDF (páginas, fonte Helvetica, conteúdo);
  - quebra as linhas usando a **largura real de cada letra** (tabela AFM da Helvetica).

  **Por que à mão:** evita uma dependência grande de CDN e dá controle total do layout.

### Exercícios

1. 🧪 Gere o PDF de um único perdido e abra-o num editor de texto: reconheça `obj`, `stream` e `xref`.
2. Ache em `ScriptMapa.html` onde a sigla da estante é girada conforme a orientação da estante.

---

# Parte III — Projeto guiado

## 23. Uma funcionalidade de ponta a ponta: "Mural de recados"

**Objetivo:** recados curtos que qualquer usuário logado lê e que o ADM publica ou remove. Siga a ordem: ela é a
mesma de qualquer funcionalidade do SCOACI.

### Passo 1 — Migração (`migrations/000NN_recados.sql`)

```sql
-- +goose Up
CREATE TABLE recados (
  id         bigserial PRIMARY KEY,
  texto      text NOT NULL CHECK (length(texto) BETWEEN 1 AND 500),
  autor      text NOT NULL,
  criado_em  timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX recados_criado_em ON recados (criado_em DESC);

-- +goose Down
DROP TABLE recados;
```

A regra "1 a 500 caracteres" fica **no banco** (`CHECK`) e vale para qualquer caminho de escrita.

### Passo 2 — Model (`internal/model/recados/recados.go`)

```go
package recados

import (
	"context"
	"strings"
	"time"

	"scoaci/internal/model/erros"
	"scoaci/internal/platform/database"
)

type Recado struct {
	ID       int64
	Texto    string
	Autor    string
	CriadoEm time.Time
}

func Publicar(ctx context.Context, ex database.Executor, texto, autor string) (int64, error) {
	texto = strings.TrimSpace(texto)
	if texto == "" || len([]rune(texto)) > 500 {
		return 0, erros.Novo(erros.DadosInvalidos, "O recado precisa ter de 1 a 500 caracteres.")
	}
	var id int64
	err := ex.QueryRowContext(ctx, `INSERT INTO recados (texto, autor) VALUES ($1, $2) RETURNING id`, texto, autor).Scan(&id)
	return id, err
}

func Listar(ctx context.Context, ex database.Executor, limite int) ([]Recado, error) {
	rows, err := ex.QueryContext(ctx, `SELECT id, texto, autor, criado_em FROM recados ORDER BY criado_em DESC LIMIT $1`, limite)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var l []Recado
	for rows.Next() {
		var r Recado
		if err := rows.Scan(&r.ID, &r.Texto, &r.Autor, &r.CriadoEm); err != nil {
			return nil, err
		}
		l = append(l, r)
	}
	return l, rows.Err()
}
```

`len([]rune(texto))` conta **caracteres**; `len(texto)` contaria bytes, e "ç" tem 2.

### Passo 3 — Teste (`recados_test.go`)

O teste é obrigatório: `TestModelsTemTestes` exige um teste por pacote de model.

```go
func TestPublicarEListar(t *testing.T) {
	db := testsupport.Banco(t)
	ctx := context.Background()
	if _, err := recados.Publicar(ctx, db, "   ", "Ana"); erros.Como(err) == nil {
		t.Fatal("recado vazio deveria ser recusado")
	}
	if _, err := recados.Publicar(ctx, db, "Reunião às 14h", "Ana"); err != nil {
		t.Fatal(err)
	}
	l, err := recados.Listar(ctx, db, 10)
	if err != nil || len(l) != 1 || l[0].Autor != "Ana" {
		t.Fatalf("lista: %+v %v", l, err)
	}
}
```

### Passo 4 — Controller (`internal/controller/recados.go`) e registro das rotas

```go
func (a *App) registrarRecados(api *rpc.Servidor) {
	api.RegistrarRota("recados.listar", rpc.Rota{Fn: a.recadosListar})
	api.RegistrarRota("recados.publicar", rpc.Rota{Fn: a.recadosPublicar, SoAdmin: true})
}

func (a *App) recadosPublicar(c *rpc.Chamada) (rpc.Resultado, error) {
	var d struct {
		Texto string `json:"texto"`
	}
	if err := c.Decodificar(&d); err != nil {
		return rpc.Resultado{}, err
	}
	if _, err := recados.Publicar(c.Ctx(), a.DB, d.Texto, c.Sessao.Nome); err != nil {
		return rpc.Resultado{}, err
	}
	a.auditar(c.Ctx(), c.Sessao.Nome, "RECADO_PUBLICAR", "Publicou um recado.")
	return a.recadosListar(c)
}
```

Chame `a.registrarRecados(api)` em `App.Registrar` (`controller/app.go`), junto dos outros `registrar*`. A exigência
de sessão é automática: o despachante do RPC valida o token de toda rota que não é pública. Já o perfil
(`SoAdmin`) precisa de teste próprio, porque o teste de perfis só percorre a lista fixa de rotas herdadas do Apps
Script (veja T4 na auditoria).

### Passo 5 — View (`internal/view/presenters.go`)

Escreva um presenter que converta `[]recados.Recado` em `[]map[string]any` com a data formatada como no resto do
sistema, reaproveitando os formatadores que já existem (por exemplo, `comum.FmtTs` ou `fmtTsPtr`).

### Passo 6 — Front

- `web/src/ViewRecados.html`: a `<section id="view-recados">` com a lista e, para o ADM, um `<textarea>` e um botão.
- `web/src/ScriptRecados.html`: `Views.recados = { aoAbrir() { ... } }`, com `Api.chamar('recados.listar')` e
  `esc()` no texto.
- `Index.html`: o `include` dos dois arquivos e o item no menu, no grupo certo.
- **Atualize o manifesto de hashes** (manual, capítulo 12.4).

### Passo 7 — Documentação e entrega

- Manual do usuário (gerador) e uma linha no `README`.
- `go test ./...` **com** PostgreSQL, sem `FAIL` nem `SKIP`.
- Commit com mensagem clara (`feat(recados): mural de recados`).

### Desafios extras

1. Recado com validade (`expira_em`) que some sozinho; use um índice parcial ou o cron de limpeza.
2. Aviso no sino quando sai um recado novo, **sem** o texto no aviso externo (LGPD).
3. Espelhar a tabela na planilha (gatilho `espelho_registrar`).

---

## 24. Checklist de pull request

- [ ] Regra de negócio no **model**, com teste. Controller só orquestra; view só formata.
- [ ] SQL **só com parâmetros** (`$1`). Nada concatenado.
- [ ] Erro esperado = `erros.Novo(código, mensagem para o usuário)`. Erro inesperado nunca chega à tela.
- [ ] Rota nova registrada com o perfil certo (`SoAdmin` quando for o caso).
- [ ] Texto do usuário no front passa por `esc()` ou `textContent`.
- [ ] Mudou `web/src`? Atualize o manifesto de hashes.
- [ ] Migração nova com `Up` e `Down`, sem editar migração antiga.
- [ ] Nada de dado real ou segredo no repositório (LGPD). Avisos externos sem número de processo nem descrição.
- [ ] `gofmt`, `go vet` e `go test ./...` com PostgreSQL, sem `SKIP`.
- [ ] Manual do usuário e README atualizados quando a funcionalidade aparece para o usuário.
