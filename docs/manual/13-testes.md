# 13. Testes

`go test ./...` roda tudo. Há cinco tipos:

| Tipo | Onde | Precisa de |
|---|---|---|
| Unidade (regras puras) | `*_test.go` ao lado do código (plano dos perdidos, sigla do mapa, semelhança, Web Push, config...) | nada |
| Integração (model + banco) | `internal/model/*/..._test.go` com `testsupport.Banco(t)` | PostgreSQL |
| Ponta a ponta (HTTP real) | `internal/aplicacao/*_e2e_test.go` | PostgreSQL |
| Arquitetura | `testes/arquitetura` | nada |
| Visual (navegador) | `testes/visual/test_visual.py` | servidor rodando + Playwright |

## 13.1 Banco de testes: `internal/testsupport/`

- **`Banco(t)`**: cria um banco **novo e exclusivo** para o teste (`scoaci_t_<aleatório>`), aplica todas as
  migrações e o apaga no fim (`t.Cleanup`, `DROP DATABASE ... WITH (FORCE)`). Testes não interferem uns nos outros
  e podem rodar em paralelo.
- **Sem PostgreSQL disponível, o teste é pulado** (`t.Skip`), a não ser com `SCOACI_TEST_EXIGIR_PG=1`: aí ele
  **falha**. O CI (`.github/workflows/ci.yml`) usa esse modo com um PostgreSQL de verdade. Localmente, use a mesma
  variável para não confundir "pulou" com "passou".
- **`pgmini/`**: um driver `database/sql` mínimo escrito para os testes. Fala o protocolo do PostgreSQL por socket
  Unix com autenticação *trust*. Permite testar sem baixar o pgx (`-tags semdriver`).
- `fixtures.go`: dados de apoio.

Configuração: `SCOACI_TEST_PG="host=/tmp port=5432 user=postgres"`.

## 13.2 Arquitetura: `testes/arquitetura/arquitetura_test.go`

Lê o **código-fonte** com o *parser* do próprio Go (`go/parser`, `go/ast`) e falha o build se:

- `TestCamadasMVC`: um model importa controller/view/HTTP, uma view acessa o banco, um controller importa o pacote de
  banco;
- `TestControllerSemSQL` / `TestViewSemSQL`: aparece texto com cara de SQL fora do lugar;
- `TestModelsTemTestes`: um pacote de model não tem teste;
- `TestSemSQLConcatenado`: alguém monta SQL concatenando valores (risco de injeção);
- `TestFrontOriginalIntocado`: `web/src` mudou sem atualizar o manifesto de hashes;
- `TestMainSoCompoe`: o `main` faz mais do que compor as peças.

## 13.3 Ponta a ponta: `internal/aplicacao/`

Sobem o `Handler` **completo** (`httptest.NewServer`) com banco real e falam HTTP como o navegador: cookies,
cabeçalhos, envelope. Destaques:

- **`TestParidadeDeRotasComOGAS`**: nenhuma rota do sistema antigo ficou de fora.
- **`TestSegurancaPerfisEmTodasAsRotas`**: o mapa `rotasPerfis` declara o perfil de **toda** rota registrada.
  Rota nova sem entrada reprova o teste; para cada uma, sem sessão vem `SESSAO_EXPIRADA` e, nas de ADM, um
  Operador recebe `SEM_PERMISSAO`.
- **`TestSegurancaTrocaDeSenhaObrigatoria`** e **`TestSegurancaTokenSoNoCookie`**: senha inicial só libera a troca;
  o token nunca volta ao front e o RPC funciona pelo cookie.
- O ajudante `entrar` faz a troca obrigatória sozinho quando o login pede (e lembra a senha nova), para os outros
  testes seguirem normalmente.
- **`TestJornadaCompleta`**: captcha → login → filas → perdidos → OS → logout.
- **`TestSeguranca*`**: captcha antes do login, telas só com sessão, cookie `HttpOnly`/`Secure`/`SameSite`,
  CSRF, as rotas herdadas do Apps Script (mapa `rotasGAS`) exigem sessão e as de ADM exigem ADM, força bruta,
  injeção SQL, erro que não vaza detalhe, cabeçalhos, limite de corpo, webhook e cron sem segredo. Rotas novas
  (caixas, mapa, temporalidade) têm testes de permissão próprios; veja T4 na auditoria.
- **`TestConfig*`**: produção recusa configuração insegura.
- Espelho da planilha, auditoria com lista de processos, comentários de OS, Tabela de Temporalidade (sessão, cache,
  gzip, ETag, CSP, assistente com provedor falso, memória, permissões).

## 13.4 Visual

`SCOACI_URL=... SCOACI_CAPTCHA=TESTE python3 testes/visual/test_visual.py` abre o Chrome com o Playwright, faz o
fluxo e compara capturas com imagens de referência (tolerância de 1,5% dos pixels). `--atualizar` regrava as
referências; `--offline` ignora falhas de CDN.

## 13.5 Como escrever um teste novo

- Regra pura: função `TestXxx(t *testing.T)` com entradas e saída esperada, de preferência em **tabela de casos**.
- Regra com banco: `db := testsupport.Banco(t)`; crie os dados necessários (usuários, caixas) e confira o efeito
  no banco.
- Rota: use o ambiente de `e2e_test.go` (`novoAmbiente`, `cliente`, `entrar`, `api`, `req`).
