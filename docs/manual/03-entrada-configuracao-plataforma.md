# 3. Ponto de entrada, configuração e plataforma

Este capítulo explica como o processo **nasce** (`cmd/`), como lê a **configuração** (`internal/config`), como as
peças são **montadas** (`internal/aplicacao`) e as bibliotecas de **plataforma**, que não conhecem regra de
negócio: banco (`internal/platform/database`), HTTP (`internal/platform/httpx`), logs, IA (`llm`), Web Push,
o protocolo RPC (`internal/rpc`) e a entrega de arquivos (`webapp`, `paginas`, `web/embed.go`,
`migrations/embed.go`).

---

## 3.1 `cmd/server/main.go`: o binário `scoaci`

Um único executável com três comandos (L1-5):

```
scoaci                 → servir (padrão)
scoaci migrar up       → aplica as migrações e garante o usuário Administrador
scoaci versao          → imprime a versão do build
```

**Por que um binário só:** o mesmo arquivo serve na Vercel, no Cloud Run e na máquina do desenvolvedor, e a
migração roda com exatamente o mesmo código que vai atender as requisições.

Trecho a trecho:

- **L18 `_ "time/tzdata"`**: embute a base de fusos no binário. Sem isso, `time.LoadLocation("America/Sao_Paulo")`
  falha em imagens mínimas (distroless) que não têm `/usr/share/zoneinfo`.
- **L29-34 `main`**: delega tudo para `executar` e só cuida de transformar erro em código de saída 1. Funções que
  devolvem `error` são fáceis de testar; `os.Exit` espalhado não é.
- **L37-41**: carrega a configuração **antes de tudo** (configuração inválida aborta a inicialização) e instala o
  logger JSON como padrão, já com os campos `servico` e `versao` em todas as linhas.
- **L50-70 `migrar`**: abre o banco com 2 conexões, roda o goose e **reabre** a conexão antes de
  `GarantirAdminPadrao`. Motivo (comentário L65): a migração 00002 fixa o `search_path` no banco, e isso só vale
  para conexões novas.
- **L79-134 `servir`**:
  - `signal.NotifyContext` cria um contexto cancelado ao receber `SIGINT`/`SIGTERM` (Ctrl+C ou a plataforma
    pedindo para desligar).
  - L89-93: se não há `SEGREDO_APP` em produção, o segredo do HMAC é **gerado uma vez e guardado no banco**
    (`seguranca.SegredoPersistente`), para ser o mesmo em todas as instâncias.
  - L94: liga/desliga o espelho da planilha conforme as variáveis.
  - L106-113: `http.Server` com **tempos limite explícitos**. `ReadHeaderTimeout` protege contra o ataque
    *Slowloris* (cliente que manda cabeçalhos devagar para prender conexões); `WriteTimeout` maior que o de leitura
    dá tempo de responder.
  - L115-132: o servidor roda numa *goroutine*; o `select` espera o erro do servidor **ou** o sinal de desligar.
    No desligamento, `srv.Shutdown` com 8 s deixa terminar as requisições em andamento (*graceful shutdown*).

## 3.2 `cmd/server/driver_sem.go` e `cmd/etl-firestore/driver_sem.go`

Arquivos de uma linha com `//go:build semdriver`. Com essa *tag*, o binário importa o driver mínimo de testes
(`pgmini`) em vez do pgx. Serve para compilar e testar **sem internet** (sem baixar o pgx). Nunca vai para
produção: o build da Vercel não usa a tag.

## 3.3 `cmd/buildweb/main.go`: montagem do front

Lê os arquivos de `web/src` (no formato herdado do Google Apps Script, com `<?!= include('X'); ?>`) e gera
**duas páginas**:

| Saída | Conteúdo | Quem serve |
|---|---|---|
| `web/dist/index.html` (pública) | portão (captcha) + login, **sem as telas** (`SemViews: true`) | `webapp`, para qualquer visitante |
| `internal/view/paginas/gerado/app.html` (protegida) | todas as telas + `ScriptSessao` | o controller, **só com sessão válida** |

**Por quê:** o HTML das telas internas nunca chega a quem não fez login, e a página pública fica pequena.
Os *flags* (L17-21) permitem trocar as pastas nos testes. No fim copia `web/public` (manifest, service worker,
ícones, página offline) para `web/dist` e imprime os tamanhos. Detalhes da montagem: capítulo 11 (`webbuild`).

## 3.4 `cmd/etl-firestore/main.go`

Migra os dados do sistema antigo (Firestore) para o PostgreSQL. Lê 8 coleções (L29) da **API REST** do
Firestore, paginando de 300 em 300 (`pageToken`), ou de arquivos `<coleção>.json` (`-pasta`). Particularidades:

- L59-66: acrescenta `default_query_exec_mode=simple_protocol` à URL. No protocolo padrão o pgx faz duas idas e
  voltas por comando (*prepare* + *execute*); a partir do Cloud Shell, longe do banco, isso dobraria o tempo.
- L126: `X-Goog-User-Project` é exigido quando a credencial é de usuário (`gcloud auth print-access-token`).
- L131-135: erro HTTP mostra só os 2 KB iniciais da resposta (`io.LimitReader`) e lembra a hipótese mais comum
  (cota do Firestore esgotada).
- Toda a carga roda em **uma transação** (`etl.Carregar`): falhou, nada é gravado. Capítulo 14.

## 3.5 `internal/config/config.go`

Lê **variáveis de ambiente** (padrão *12-factor*: a mesma imagem serve em qualquer ambiente; só o ambiente muda)
e **valida tudo na largada**.

- **L16-22 `Ambiente`**: `desenvolvimento`, `homologacao`, `producao`. Na Vercel, `ambientePadrao()` (L199)
  converte `VERCEL_ENV` (`production`/`preview`).
- **L24-64 `Config`**: todos os campos com comentário. Destaques:
  - `DirWeb` vazio = serve o front **embutido** no binário.
  - `SegredoApp` assina o captcha, o portão e os cookies (HMAC).
  - `ProxiesConfiaveis`: quantos proxies confiáveis existem na frente (ver `httpx.IPCliente`).
  - `GEMINI*` e `LLM*`: assistente da Tabela de Temporalidade (Gemini principal, Groq reserva); sem nenhuma
    chave, desligado.
- **L78-80**: na Vercel há 1 proxy confiável (a borda da Vercel) e o IP real do visitante é o **último** item do
  `X-Forwarded-For`.
- **L84**: cookie `Secure` é o padrão fora do desenvolvimento.
- **L86**: aceita `CRON_SEGREDO` ou `CRON_SECRET` (o nome que a Vercel usa).
- **L88-90**: monta o link do site a partir de `VERCEL_PROJECT_PRODUCTION_URL` quando não informado (usado nos
  avisos).
- **L99-155, validações** (todas acumuladas com `errors.Join`, para mostrar **todos** os problemas de uma vez):
  - `SEGREDO_APP` com 32+ caracteres; sem ele em produção, gera e guarda no banco; em desenvolvimento, aleatório
    por processo.
  - `CAPTCHA_PROVEDOR` `local` ou `recaptcha` (este exige as duas chaves).
  - `CAPTCHA_RESPOSTA_TESTE` **proibido em produção** (é a "senha mestra" do captcha nos testes).
  - segredos de espelho e cron com tamanho mínimo; produção exige cookie seguro.
  - `DB_MAX_CONEXOES` entre 1 e 20 (o Neon gratuito aceita ~100 conexões no total).
- **L161-180 `montarURLBanco`**: prefere `DATABASE_URL_UNPOOLED` (conexão **direta** ao Neon, criada pela
  integração da Vercel), depois `DATABASE_URL`, e por fim monta a URL a partir de `DB_*` (inclusive socket do Cloud
  SQL). `url.PathEscape` protege usuário/senha com caracteres especiais.
- **L184-196 `valor`/`inteiro`**: leem com padrão; `strings.TrimSpace` evita o erro clássico de colar um segredo
  com espaço ou quebra de linha no painel.

`config_test.go` garante as regras de validação.

## 3.6 `internal/aplicacao/aplicacao.go`: raiz de composição

É o único lugar que **conhece todas as peças** e as liga (injeção de dependência manual, sem *framework*).
`cmd/server` e os testes ponta a ponta usam exatamente esta montagem, então o teste exercita o que vai para
produção.

- **`Construir` (L30-60)**: cria o `controller.App` com banco, assinador HMAC, flags de cookie/cron/webhook,
  página protegida, Ntfy, espelho, captcha (`ReCaptcha` ou `Local`, com resposta fixa só em teste), cliente de IA,
  limite do assistente e o serviço de notificações com os **enviadores** disponíveis (Ntfy sempre; WhatsApp só se
  configurado; Web Push).
- **`Handler` (L63-87)**: registra rotas (health, RPC, controllers, site estático) e aplica os **middlewares** na
  ordem (o primeiro envolve todos os outros):
  1. `ComRequestID`: um id por requisição, devolvido no cabeçalho e presente nos logs.
  2. `Recuperar`: um `panic` vira resposta 500 no envelope padrão, sem derrubar o processo.
  3. `Registrar`: log de cada requisição (método, rota, status, bytes, ms).
  4. `CabecalhosSeguranca`: `nosniff`, `X-Frame-Options`, política de referer e de permissões.
  5. `Limitar(geral)`: 600/min por IP com rajada de 120.
  6. `Limitar(sensivel)`: 20/min em `/api/portao/*` e `/api/rpc/login` (força bruta).
  7. `ExigirAJAX`: proteção CSRF (ver 3.10).
  8. `LimitarCorpo(2 MB)`.
  9. `espelharAposEscrita`: depois de toda escrita, manda a fila do espelho da planilha.
- **`siteEstatico` (L97-106)**: `WEB_DIR` (disco) ou a cópia embutida (`web.Dist`).
- **`espelharAposEscrita` (L110-119)**: o comentário explica a escolha: o espelho só roda **depois de uma
  escrita**, quando o Neon já está acordado; ele nunca acorda o banco sozinho (o plano gratuito cobra por tempo
  acordado).

## 3.7 `internal/health/health.go`

Duas sondas: `/healthz` (processo vivo; não toca no banco, barato) e `/readyz` (faz `Ping` no banco com 2 s).
`Banco` é uma **interface mínima** (`PingContext`), não `*sql.DB`: o teste passa um objeto falso.

## 3.8 `internal/platform/logging/logging.go`

Configura o `log/slog` em **JSON** com os nomes de campo do Google Cloud Logging (`severity`, `message`) e
`WARNING` no lugar de `WARN`. Aceita níveis em inglês ou português (`aviso`, `erro`). JSON estruturado permite
filtrar por campo (`rota`, `request_id`) em vez de procurar texto.

## 3.9 `internal/platform/database/`

| Arquivo | Papel |
|---|---|
| `database.go` | `Executor` (interface comum a `*sql.DB` e `*sql.Tx`), `Abrir`, `Transacao`, `Bloquear` |
| `driver_pgx.go` / `driver_sem.go` | escolhem o driver por *build tag* (`pgx` em produção, `pgmini` offline) |
| `migrar.go` / `migrar_sem.go` | migração com goose (produção) ou com o executor próprio (offline) |
| `aplicar.go` | executor próprio das seções `-- +goose Up`, compatível com a tabela do goose |

- **`Executor`**: os models recebem `Executor` e funcionam **dentro ou fora** de uma transação sem mudar código.
- **`Abrir`**: pool pequeno e conexões ociosas fechadas em 1 min (L29-31). O Neon gratuito **só dorme sem
  conexões abertas** e cobra por minuto acordado; manter conexões ociosas gastaria a cota à toa.
- **`Transacao`**: executa a função numa transação e **repete até 3 vezes** em erro de concorrência do PostgreSQL
  (`40001` falha de serialização, `40P01` *deadlock*), com espera crescente. O `defer` com `recover` garante
  *rollback* até em `panic`.
- **`Bloquear`**: `pg_advisory_xact_lock(hashtext(chave))`, uma trava nomeada que dura até o fim da transação.
  Substitui o `LockService` do Apps Script, mas **por chave** (ex.: um processo), sem travar o sistema todo.
- **`aplicar.go`**: lê os `.sql` embutidos em ordem, pula os já aplicados (tabela `public.goose_versoes`),
  separa as instruções da seção *Up* (`InstrucoesUp`, que respeita `StatementBegin/End` para funções com `;`
  internos) e aplica cada arquivo numa transação.

## 3.10 `internal/platform/httpx/`

- **`envelope.go`**: o contrato de resposta `{ ok, code, message, data }`, **idêntico** ao do Apps Script. O
  front antigo continuou funcionando sem mudanças. `DeErro` traduz erros:
  - erro de negócio (`erros.Erro`) vai como está;
  - conflito de concorrência vira `OCUPADO`;
  - FK de caixa (`23503`) vira uma mensagem útil ("cadastre a caixa antes");
  - cota do banco esgotada aciona o modal de cota, com a data estimada de renovação;
  - o resto vira `ERRO_INTERNO` **genérico** e o detalhe fica **só no log** (nunca mostrar SQL ou *stack* ao
    usuário).

  Erros de negócio respondem HTTP **200** (o front lê o `ok`); só falhas de infraestrutura usam 5xx.
- **`middleware.go`**:
  - `Encadear` aplica de trás para frente para que o primeiro da lista seja o mais externo.
  - `ComRequestID` reaproveita `X-Request-Id` ou o *trace* do Google.
  - `gravadorStatus` embrulha o `ResponseWriter` para medir status e bytes (com `Unwrap`, o `http.ResponseController`
    ainda encontra o `Flush` original).
  - `Recuperar`, `Registrar`, `CabecalhosSeguranca`, `LimitarCorpo` (`http.MaxBytesReader`).
- **`protecao.go`**:
  - `IPCliente` lê o `X-Forwarded-For` **contando da direita**: o começo do cabeçalho pode ser forjado pelo
    cliente; as entradas da direita foram acrescentadas pelos proxies confiáveis.
  - `ExigirAJAX`: toda escrita em `/api/` precisa de `X-Requested-With: scoaci`. Um formulário de outro site não
    consegue enviar esse cabeçalho, e o servidor não libera CORS: é a defesa contra CSRF.
  - `Limitador`: *token bucket* por IP em memória. Cada IP tem um balde de `rajada` fichas, reposto a `taxa` por
    segundo; requisição sem ficha leva HTTP 429. Baldes parados há 10 min são limpos a cada minuto.
  - `PoliticaCSP`: lista exata de origens permitidas (CDNs do Tailwind, Font Awesome, Chart.js, Google Fonts,
    reCAPTCHA), aplicada às páginas HTML por `CabecalhoHTML`.

## 3.11 `internal/platform/llm/` (`llm.go`, `cota.go`)

Clientes de APIs compatíveis com a da OpenAI (`/chat/completions`), usados pelo assistente da Tabela de
Temporalidade. As **chaves ficam só no servidor** e nunca vão para o log. O mesmo código fala com o Gemini e com a
Groq, porque o Google oferece um endpoint compatível (`.../v1beta/openai`).

- **`Cadeia`** (o que o controller usa, pela interface `Assistente`): tenta os provedores na ordem
  **Gemini → Groq** e **nunca espera por cota**. Se um falha, está sem cota ou pede espera (429), o **mesmo pedido**
  vai na hora para o próximo. Prazo total de 55 s. Se todos falharam por cota, devolve 429 e a tela avisa que o
  limite gratuito acabou.
- **`Cliente`** (um provedor): tenta o `Modelo` e o `Reserva` do provedor (no Gemini, `gemini-3.8-flash` e
  depois `gemini-3.5-flash-lite`, cada um com a sua cota).
  - Erros do pedido ou da chave (400/401/403) não tentam o outro modelo do mesmo provedor, porque falhariam igual;
    a cadeia passa ao próximo provedor.
  - Cada chamada tem prazo próprio (Gemini 20 s, Groq 25 s) e **nenhuma repetição automática**.
  - **Modo JSON** (pesquisa refinada): `response_format` + conferência do objeto. JSON quebrado conta como falha e
    vai para o próximo; cercas ```` ```json ```` são removidas.
  - **Resposta quebrada** (vazia, reticências, "Oops") também conta como falha.
  - **Gemini 3**: não aceita desligar o raciocínio (`RaciocinioMinimo: "low"`), e o raciocínio conta no teto de
    tokens, por isso ele usa `MaxTokens` maiores (4096 no chat, 2048 no JSON).
- **`Cota`** (`cota.go`): o Google não informa quanto sobrou, então o servidor conta.
  - Por minuto: janela dos últimos 60 s.
  - Por dia: pedidos e tokens, zerados na virada do dia do Pacífico, quando a cota do Google renova (4h ou 5h em
    Brasília).
  - Limites de referência do plano grátis (`LimitesGemini`): flash 5/min e 20/dia; flash-lite 15/min e 500/dia.
    Confira os do seu projeto no AI Studio.
  - **O 429 é quem manda**: se o texto fala em cota diária (`PerDay`), o modelo fica marcado como esgotado até a
    virada; se é do minuto, só aquele pedido vai para a reserva.
  - A conta é **por instância** do servidor (na Vercel podem existir várias), então é só um freio que evita gastar
    uma chamada que já vai falhar.
- Testes em `llm_test.go`: 429 diário e por minuto, chave recusada, JSON quebrado, todos sem cota e a garantia de
  que nada espera.

## 3.12 `internal/platform/webpush/webpush.go`

Implementa **Web Push** (avisos no celular mesmo com o app fechado) **só com a biblioteca padrão**:

- **VAPID (RFC 8292)**: o servidor se identifica ao serviço de push com um JWT assinado em ES256 (`vapid`). O par
  de chaves P-256 sai de 32 bytes guardados no banco (`NovoRemetente`); a chave pública vai para o navegador
  (`ChavePublica`).
- **Criptografia (RFC 8291 + RFC 8188, `aes128gcm`)**: `Cifrar` gera uma chave efêmera, faz ECDH com a chave do
  navegador, deriva a chave e o *nonce* com HKDF (`derivar`) e cifra com AES-GCM. Só o navegador do usuário lê a
  mensagem; o Google, a Apple ou a Mozilla só transportam.
- **SSRF**: o endereço de envio vem do navegador do usuário. `ValidarEndpoint` aceita **só https** e só os hosts
  dos serviços de push conhecidos (`hostsPermitidos`); o servidor não pode ser usado para chamar endereços internos.
- **Limpeza**: resposta 404/410 marca a inscrição como `Expirada`, e o model apaga do banco.
- `Decifrar` e `VerificarVAPID` existem para os **testes** provarem que o que sai é legível e assinado (há teste
  com o vetor oficial da RFC 8291).

## 3.13 `internal/rpc/rpc.go`: o protocolo entre front e servidor

O front foi escrito para `google.script.run`. O `ScriptTransporte` do front converte cada chamada em
`POST /api/rpc/{funcao}` com `{"args":[...]}`. Este pacote recebe e despacha:

- **Funções públicas** (`RegistrarPublica`): `login`, `sessaoAtual`, `logout`, `listarNomesLogin`; não exigem sessão.
- **`api`** (`despachar`): `args = [token, rota, dados]`, igual ao `api()` do `Code.js` original.
  - **De onde vem o token** (`TokenDa`): o front manda o **marcador** `"cookie"` (ou vazio) e o token de verdade é
    lido do cookie HttpOnly `__session` (`Servidor.NomeCookie`). Um token de verdade no argumento ainda é aceito,
    para navegadores com dados antigos. Assim o JavaScript nunca vê o token (auditoria S9): um XSS não consegue
    roubar a sessão.
  - Valida o token pelo `ValidadorSessao` e **resolve a sessão no servidor** (nunca confia em nome/cargo vindos do
    cliente).
  - **Sessão restrita** (`TrocaSenha`): só rotas com `NaTrocaDeSenha` passam; as demais respondem `TROCA_SENHA`.
  - Confere `SoAdmin` e chama a rota.
- `Chamada.Decodificar` transforma JSON inválido em `DADOS_INVALIDOS` (sem detalhes técnicos).
- `RegistrarRota`/`RegistrarPublica` dão `panic` em nome duplicado: o erro aparece **na inicialização**, não
  em produção às 15h.
- `Rotas()`/`Publicas()`/`SoAdmin()` existem para os testes de **paridade** (nenhuma rota do sistema antigo
  sumiu) e de **segurança** (toda rota registrada tem perfil declarado no teste, exige sessão e, se for de ADM,
  exige ADM).
- `Arg[T]` (genérico) decodifica um argumento posicional tipado.

## 3.14 Entrega de arquivos: `webapp`, `paginas`, `web/embed.go`, `migrations/embed.go`

- **`//go:embed`** copia arquivos **para dentro do binário** na compilação. O deploy é um arquivo só, sem
  pastas soltas que possam faltar.
  - `web/embed.go`: `Dist` (página pública) e `TT` (Tabela de Temporalidade: `tt/origem` + `tt/ponte`).
  - `migrations/embed.go`: os `.sql`.
  - `internal/view/paginas`: o `app.html` protegido.
- **`webapp.Registrar`**: serve `/`. Caminho sem extensão devolve `index.html` com CSP e `no-cache` (o HTML
  sempre revalida); `sw.js` também `no-cache` (versão nova do service worker chega logo); demais arquivos com
  1 h de cache. `/api/...` desconhecido responde 404 (não cai na página).
