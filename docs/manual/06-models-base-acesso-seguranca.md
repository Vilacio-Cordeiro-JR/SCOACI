# 6. Models (1): base, acesso e segurança

A camada **Model** (`internal/model/...`) guarda **todas as regras de negócio e todo o SQL**. Ela não conhece HTTP,
cookies nem HTML; recebe valores simples e devolve valores ou erros. O teste de arquitetura
(`testes/arquitetura`) **falha o build** se aparecer SQL fora de `model/` (ou de `platform/database`, `etl`,
`testsupport`).

Padrões que se repetem em todos os models:

- Funções recebem `ctx context.Context` (cancelamento e tempo limite da requisição chegam até o banco) e um
  `database.Executor` (funcionam com o pool ou dentro de uma transação). Quando a regra precisa de várias escritas
  atômicas, recebem `*sql.DB` e abrem a própria `database.Transacao`.
- Consultas **sempre parametrizadas** (`$1`, `$2`...). Nenhum valor do usuário é concatenado no SQL; é isso que
  impede *SQL injection*.
- Erros esperados são `*erros.Negocio` com mensagem pronta para o usuário; erros inesperados sobem como estão e
  viram "Erro interno" no envelope (o detalhe fica no log).

---

## 6.1 `erros/erros.go`

- **Códigos (L12-30)**: os mesmos do Apps Script. O front escolhe o modal pelo `code` (ex.: `SESSAO_EXPIRADA`
  volta para o login; `COTA_ESGOTADA` abre o modal de cota).
- **`Negocio`**: erro esperado (`Codigo`, `Mensagem`, `Dados` opcionais). `Novo`/`Novof` criam; `Como` extrai com
  `errors.As`, então funciona mesmo com o erro "embrulhado" por `fmt.Errorf("...: %w", err)`.
- **`CodigoSQL`**: lê o SQLSTATE por uma **interface** (`SQLState() string`) em vez do tipo do pgx. Assim o mesmo
  código funciona com o pgx e com o driver de testes.
- **Ajudantes:**
  - `ViolouUnicidade` (23505, com filtro pelo nome da restrição);
  - `ViolouChaveEstrangeira` (23503);
  - `Concorrencia` (40001/40P01, que pode repetir);
  - `CotaBanco`, que reconhece pelo texto a mensagem do Neon "exceeded ... quota".

## 6.2 `comum/comum.go`

Regras **puras** (sem banco) compartilhadas, portadas do `Utils.js`:

- **Constantes**: limite de caixa (999999), raio padrão/máximo dos perdidos, tamanho de listas.
- **`Fuso`**: `America/Sao_Paulo` carregado uma vez (`panic` se falhar: sem fuso o sistema não pode funcionar).
- **`Agora`**: é uma **variável** com `time.Now`. Os testes trocam por um relógio fixo e testam regras de data sem
  depender da hora real.
- **`Norm`**: tira espaços e zeros à esquerda ("00123" → "123").
- **`Processo`**: número só com dígitos e maior que 0; ano de 1900 até o ano seguinte.
- **`ProcessoTexto`**: entende "1234/2020", "1234 20", "1234-2020". Ano com 2 dígitos: acima de 50 vira 19xx,
  senão 20xx.
- **`Caixa` / `CaixaOuNula` / `CaixaTolerante`**: validação estrita, versão que aceita vazio (preservando a caixa
  0) e versão que nunca dá erro (para dados antigos e TXT).
- **`Texto`**: converte o que vem do JSON (`string`, `float64`, `bool`) para texto. Em Go, número de JSON chega
  como `float64`; `FormatFloat(x,'f',-1,64)` evita notação científica.
- **Datas:** `DataLocal` lê o campo `datetime-local` do navegador no fuso de Brasília. `FmtTs`/`FmtDia` formatam
  para tela; `ChaveDia` dá `yyyymmdd` em número; `ISO` imita o `toISOString()` do JavaScript.
- **`NomeSeguro`**: recusa texto que começa com `= + - @`. Esses caracteres viram **fórmula** ao abrir no Sheets/Excel
  (injeção de fórmula ou CSV injection).

## 6.3 `auditoria/auditoria.go`

`Registrar` / `RegistrarProcessos` gravam na tabela `auditoria`, que é somente de inserção. Decisões:

- **Falha de auditoria nunca derruba a operação principal**: o erro vira um aviso no log (`slog.Warn`). A ação do
  usuário já foi validada e confirmada; perder uma linha de log é melhor do que recusar o trabalho.
- `arrayPG` monta o literal de array do PostgreSQL (`{"a","b"}`) escapando aspas e barras. O valor ainda vai como
  **parâmetro** (`$4::text[]`), nunca concatenado no SQL.

## 6.4 `seguranca/`: captcha, portão e segredos

### `seguranca.go`

- **`Assinador`**: assina e confere tokens com **HMAC-SHA256** usando `SEGREDO_APP`. Não guarda nada no servidor
  (*stateless*), então funciona com várias instâncias. `mac` separa as partes com um byte zero para que
  `("ab","c")` e `("a","bc")` não gerem a mesma assinatura.
- **Portão** (`EmitirPortao`/`PortaoValido`): token = `base64(expiração‖nonce).base64(HMAC("portao", ...))`.
  Prova que o visitante passou pelo captcha nas últimas 2 h, sem guardar estado. `hmac.Equal` compara em **tempo
  constante** (não vaza, pelo tempo de resposta, quantos bytes acertou).
- **Captcha local** (`Local`): gera 5 caracteres de um alfabeto **sem** caracteres confundíveis (0/O, 1/I/L), com
  `crypto/rand`.
  - O **id do desafio carrega o HMAC da resposta**, então o servidor não precisa lembrar a resposta: só confere.
  - A resposta é normalizada (maiúsculas, sem espaços).
  - **Anti-replay** (cada desafio vale uma vez): com `Banco` definido (produção), o id aceito vai para a tabela
    `captcha_usados` com `INSERT ... ON CONFLICT DO NOTHING`; zero linhas inseridas = desafio já usado. Assim a regra
    vale para **todas** as instâncias serverless (auditoria S5). Sem banco (testes de unidade), o mapa `usados` em
    memória faz o mesmo papel. `LimparCaptchasUsados` apaga os vencidos no cron de limpeza.
  - `FixarResposta` existe **só para testes** e o `config` recusa em produção.
- **`ReCaptcha`**: alternativa com o Google reCAPTCHA v2. Envia `secret`, `response` e o IP ao `siteverify`, com
  timeout de 8 s. Falha de rede vira `OCUPADO` (tente de novo), não "captcha errado".
- **Interface `Verificador`**: o controller não sabe qual captcha está ativo; troca-se o provedor só pela
  configuração.

### `segredos.go`

`SegredoPersistente`: tenta inserir 32 bytes aleatórios com `ON CONFLICT DO NOTHING` e depois lê o que ficou.
Se várias instâncias sobem juntas, **uma** insere e **todas** leem o mesmo valor (sem condição de corrida).

## 6.5 `acesso/acesso.go`: usuários, cargos, senhas e sessões

### Senhas

- **`HashSenha`**: **PBKDF2-HMAC-SHA256 com 600.000 iterações** e sal de 16 bytes aleatórios (recomendação OWASP
  para PBKDF2). Formato autodescritivo `pbkdf2_sha256$iter$sal$hash`: o número de iterações pode subir no futuro
  sem invalidar senhas antigas.
- **`ConferirSenha`**: compara em tempo constante (`subtle.ConstantTimeCompare`). Aceita também os formatos
  **legados** do Apps Script (`sha256(sal:senha)` e `sha256(senha)`), só para a migração.
- **`Autenticar`**: quando o login de uma senha legada dá certo, ela é **regravada** em PBKDF2 (*rehash* no login).
  Com o tempo, os hashes fracos somem sem pedir troca de senha a ninguém.
- **`ValidarSenha` / `ValidarSenhaDe(nome, senha)`**: política de senha (auditoria S1): **8+ caracteres**, fora
  da lista `senhasComuns` (as mais vazadas e variações locais como "bertioga123"), sem ser um único caractere
  repetido e diferente do nome do usuário.
- **`SenhaPrecisaTroca`**: a senha conferiu no login, mas é a padrão ou não passa na política atual. Serve para
  forçar a troca de quem tem senha antiga fraca, sem precisar saber a senha (o banco só tem o hash).
- **`TrocarPropriaSenha`**: o próprio usuário troca a senha, numa transação:
  - confere a senha atual e recusa nova igual à atual ou fora da política;
  - grava o hash novo, tira a marca `trocar_senha` e soma 1 em `sessao_versao`, o que **derruba as outras
    sessões** da conta;
  - atualiza a sessão atual para a versão nova e tira a restrição `troca_senha`: quem trocou continua logado.

### Cargos (RBAC)

- **`ListarCargos`** ordena os cargos de sistema primeiro (Operador, Supervisor, ADM) e depois os criados pelo ADM.
- **`PesosCargos`** dá o mapa nome → peso (1, 2 ou 3), usado para decidir quem vê ou faz o quê.
- **`SalvarCargo`**:
  - cria o cargo ou altera o peso dele;
  - recusa cargo de sistema e nome inseguro;
  - normaliza espaços com `strings.Join(strings.Fields(...))`.
- **`ExcluirCargo`** não exclui cargo de sistema nem cargo com usuários.
- **`ValidarDestinos`**: confere se os cargos de destino de um aviso ou de uma OS existem e remove repetidos.

### Usuários

- **`selUsuario`** + **`scanUsuario`**: a consulta e a leitura ficam num lugar só; todas as buscas de usuário usam
  as mesmas colunas.
- **`NomesLogin`** ordena com `COLLATE "C"` (ordem estável, independente do idioma do servidor).
- **`GarantirAdminPadrao`**: banco sem usuário nenhum ganha `Administrador`/`1234`, como no primeiro uso do sistema
  antigo, já com `trocar_senha = true` (troca obrigatória no primeiro login).
- **`SalvarUsuario`**, numa transação:
  - valida o nome e o cargo e confere se o nome está duplicado;
  - usuário novo precisa de senha, que nasce **provisória** (`trocar_senha = true`);
  - senha definida pelo ADM para **outra** pessoa também é provisória; o ADM alterando o próprio cadastro
    (`PeloProprio`) não;
  - na alteração, impede tirar o último ADM;
  - trocar a senha ou o cargo soma 1 em `sessao_versao`, o que **derruba todas as sessões** daquele usuário
    (permissão nova vale na hora).
- **`ExcluirUsuario`**:
  - confere `id` **e** `nome` juntos; se a lista da tela estava desatualizada, a resposta é `DESATUALIZADO` em vez
    de apagar a pessoa errada;
  - impede excluir a si mesmo e o último ADM. O gatilho `garante_adm` do banco é a segunda barreira.
- **`AtualizarPresenca`**: online ou offline, com o horário da última atividade.

### Login e bloqueio

`Autenticar`:

- consulta `login_bloqueios`; se a chave **nome em minúsculas + IP** está bloqueada, responde `BLOQUEADO`. A chave
  inclui o IP (auditoria S3): erros vindos de outro aparelho não trancam o dono da conta. Contra tentativas
  espalhadas por muitos IPs valem o captcha, o limite por IP e o custo do PBKDF2;
- a cada erro, um único `INSERT ... ON CONFLICT DO UPDATE` soma a tentativa e, ao chegar a 5, bloqueia por
  15 min. Se o bloqueio anterior já venceu, recomeça do 1. Fazer tudo num comando só evita corrida entre duas
  tentativas simultâneas;
- no acerto, apaga o contador e faz o *rehash* se precisar;
- erro de usuário e erro de senha dão a **mesma** mensagem ("Usuário ou senha incorretos").

### Sessões

- **`NovoToken`**: 256 bits aleatórios em hexadecimal.
- **`CriarSessao`**: grava **só o SHA-256 do token** (`idToken`), a versão de sessão do usuário, a expiração (6 h,
  ou 30 dias com "lembrar de mim"), o IP, o *user agent* (cortado em 300 caracteres) e `troca_senha`: a sessão
  nasce **restrita** quando a senha precisa ser trocada, e o despachante do RPC só libera a rota de troca.
- **`ValidarSessao`**:
  - rejeita token de tamanho absurdo antes de ir ao banco;
  - exige que a sessão não tenha expirado, que a versão da sessão bata com a do usuário e que ele esteja ativo;
  - devolve também `TrocaSenha` (sessão restrita);
  - atualiza `ultimo_uso_em` **no máximo a cada 5 min**, porque o front consulta o servidor periodicamente
    (*polling*) e uma escrita a cada consulta manteria o Neon acordado.
- **`RemoverSessao`** (sair) e **`LimparSessoesExpiradas`** (rodada pelo cron de limpeza).
