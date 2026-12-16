# 5. Controllers

A camada **Controller** (`internal/controller/`) é a porta de entrada das ações. Para cada chamada ela:

1. decodifica e **valida a entrada** (tipos, tamanhos, formatos com `comum.*`);
2. confere **quem pode** (sessão, ADM, peso do cargo, destino da OS);
3. chama o **Model**, que tem a regra e o SQL;
4. registra **auditoria**, **invalida o cache** do dashboard (`a.mudou()`) e dispara **avisos** quando cabe;
5. formata a resposta com a **View** (`view.*`).

O cabeçalho do pacote resume a regra: *nenhuma regra de negócio e nenhum SQL moram aqui*. O teste de arquitetura
confere a parte do SQL.

## 5.1 `app.go`: a estrutura `App`

- **Campos**: as dependências (banco, assinador, captcha, notificações, WhatsApp, espelho, IA, segredos de cron e
  webhook, página protegida, relógio `Agora`) e estados internos pequenos (módulo da tabela, limite do assistente,
  controle das recorrentes e do despachante do espelho).
- **`NomeCookie = "__session"`**: é o único nome de cookie que o Firebase Hosting repassa ao Cloud Run. Ficou por
  compatibilidade com essa hospedagem.
- **`Registrar`**: liga **todos** os controllers e é o único ponto de entrada. Define o validador de sessão do RPC
  (`validarSessao`).
- **`modelSessao`**: converte a sessão do RPC na do model (os pacotes não dependem um do outro).
- **`auditar` / `auditarProcessos`**: atalhos para a auditoria.
- **`mudou`**: invalida o cache do dashboard.
- **`dashboardPara` + `garantirRecorrentes`**: ao abrir o dashboard, gera as OS recorrentes devidas no máximo uma vez
  por minuto. É a **rede de segurança** caso o cron externo falhe.
- **`iguais`**: compara segredos em **tempo constante** (`subtle.ConstantTimeCompare`), para não vazar pelo tempo de
  resposta quantos caracteres batem.

## 5.2 `http.go`: rotas HTTP que não são RPC

- **Portão (captcha):**
  - `GET /api/portao/config` informa o provedor;
  - `GET /api/portao/desafio` devolve id + SVG;
  - `POST /api/portao/verificar` confere e devolve o token de portão (2 h).

  O corpo é limitado a 8 KB. `var _ seguranca.Verificador = (*seguranca.Local)(nil)` é uma checagem **em tempo de
  compilação** de que `Local` implementa a interface.
- **`/app` (`paginaApp`)**:
  - só entrega a página interna com **cookie de sessão válido**; sem ele, apaga o cookie e manda para `/`;
  - `no-store` (nunca fica em cache) e CSP;
  - se o front não foi compilado, a mensagem diz como resolver.
- **Webhook do WhatsApp** (`POST /api/webhooks/evolution`):
  - autenticado por segredo próprio (cabeçalho ou `?segredo=`), corpo de até 256 KB;
  - evento repetido responde 204 sem processar;
  - erro de banco responde 500 para a Evolution **tentar de novo**.
- **Cron** (`/interno/cron/recorrentes` e `/limpeza`, `GET` da Vercel ou `POST` do Cloud Scheduler):
  - `cron(fn)` é um **decorador**: exige o segredo (cabeçalho próprio ou `Authorization: Bearer`) e padroniza log e
    resposta;
  - sem `CRON_SECRET` configurado, recusa tudo;
  - ao terminar, os dois crons despacham o espelho (`defer a.espelharAgora`).

## 5.3 `acesso.go`: login, sessão, usuários e cargos

- **`exigirPortao`**: `login` e `listarNomesLogin` exigem o cabeçalho `X-Scoaci-Portao` com token válido; sem
  passar no captcha, não há lista de usuários nem tentativa de senha.
- **Cookie** (`gravarCookie`):
  - `HttpOnly`: o JavaScript não lê;
  - `Secure`: só por HTTPS;
  - `SameSite=Strict`: o navegador não manda o cookie em requisições vindas de outro site.

  Com "lembrar de mim", 30 dias.
- **`login`**:
  - autentica e cria a sessão;
  - audita sucesso e falha (com IP);
  - bloqueio por nome + IP (`acesso.Autenticar`);
  - decide se a sessão nasce restrita à troca de senha: `u.TrocarSenha` (senha inicial ou definida pelo ADM) ou
    `SenhaPrecisaTroca` (padrão ou fora da política). Nesse caso não monta o dashboard;
  - devolve o **marcador** `"cookie"` no lugar do token (o token fica só no cookie HttpOnly), `trocarSenha` e os
    dados da tela inicial.

  Falha no dashboard **não** impede o login.
- **`sessaoAtual`**: revalida a sessão (pelo cookie, ou por um token antigo guardado no navegador) e devolve
  `trocarSenha`. Só regrava o cookie quando recebe um token antigo, migrando-o para o cookie; quem já usa o cookie
  não tem a validade do "lembrar de mim" apagada (auditoria S10). **`logout`** apaga a sessão e o cookie.
- **`conta.trocarSenha`**: única rota liberada para a sessão restrita (`NaTrocaDeSenha`). Chama
  `acesso.TrocarPropriaSenha` e audita `SENHA_TROCA`.
- **Usuários e cargos**: rotas `SoAdmin` que chamam `acesso.SalvarUsuario`/`ExcluirUsuario`/`SalvarCargo`/...
  `cargos.listar` é aberta a todos os logados (a tela de OS precisa da lista de cargos).
- **`presenca`**: online/offline do usuário.

## 5.4 Demais controllers (padrão de cada rota)

| Arquivo | Rotas | Permissões relevantes |
|---|---|---|
| `pendencias.go` | `dashboard.carregar`, `rearquivo/desarquivo.listar/salvar/excluir`, `pendencias.cadastrar/importarTxt/confirmar/confirmarTodos/editar` | excluir = ADM; "Rearquivar tudo" de todos = ADM ou Supervisor, senão só o que a pessoa lançou; lote de até 200 itens, TXT até 2000 linhas |
| `perdidos.go` | `perdidos.registrar/listar/detalhe/verificar/criar/editar/addCaixa/removerCaixa/excluir/reprocurar` | excluir = ADM; todas auditadas com a lista de processos |
| `os.go` | `os.*` e `recorrentes.*` | recorrentes = ADM (`adm(...)`); editar OS = autor ou peso ≥ 2; agir = destinos ou ADM (`ExigirDestino`) |
| `caixas.go` | `caixas.*` | alterar cadastro = ADM; consultar e pôr processo na caixa = todos |
| `mapa.go` | `mapa.carregar`, `mapa.salvar` | salvar = ADM |
| `notificacoes.go` | sino, ntfy, WhatsApp, Web Push (`aparelho*`) | cada um mexe só nas próprias inscrições (`c.Sessao.UsuarioID`) |
| `espelho.go` | `/interno/espelho/*` | segredo compartilhado com a planilha (`espelhoAuth`); `Espelhar` despacha em segundo plano |
| `temporalidade.go` | `/app/temporalidade/*`, `tt.*` | capítulo 10 |

Padrões que aparecem em todas:

- **`c.Decodificar(&d)`** com uma `struct` local por rota: só os campos esperados são lidos.
- **`idDe(any)`**: aceita id como número ou texto, porque o front antigo misturava os dois.
- **Mensagens prontas** no `rpc.Resultado{Mensagem: ...}`, que o front mostra no modal de sucesso.
- **Avisos** (`a.Notif.Notificar`) depois da escrita confirmada, nunca antes.
- **`a.transicao(...)`** (em `os.go`): embrulha `ordens.Transicionar` e acrescenta auditoria e aviso.

## 5.5 Como acrescentar uma rota nova

1. Escreva a regra no model (com teste).
2. No controller, crie `func (a *App) nomeDaRota(c *rpc.Chamada) (rpc.Resultado, error)`:
   - decodifique com uma `struct` local e valide;
   - confira a permissão (`SoAdmin` na rota ou checagem por peso/destino);
   - chame o model, audite, chame `a.mudou()` se alterou indicadores e devolva com a View.
3. Registre em `registrarX` com `api.RegistrarRota("modulo.acao", rpc.Rota{Fn: ..., SoAdmin: ...})`.
4. No front, chame `Api.chamar('modulo.acao', {...})`.
5. Rode `go test ./...`. Os testes de segurança percorrem **todas** as rotas e conferem que sem sessão nada passa.
