# 10. Tabela de Temporalidade e assistente de classificação

**Conceito:** a Tabela de Temporalidade (Decreto n. 4.999/2025) diz, para cada **tipologia documental** (código
`000.00.00.000`), quanto tempo o documento fica na fase corrente, quanto na intermediária e qual a destinação final
(eliminação ou guarda permanente). Ela tem **repositório próprio** (site público só de consulta). No SCOACI vira a
tela **Temporalidade**, com o mesmo login, e ganha um **assistente de IA** com **memória validada pelo arquivista**.

## 10.1 Peças e caminho de uma requisição

```
web/tt/origem/      cópia sincronizada do repositório da tabela (não editar à mão)
web/tt/ponte/       adaptação ao SCOACI (tema, modo "só assistente", Certo/Errado, sessão)
web/embed.go        embute as duas pastas no binário (variável TT)
internal/controller/temporalidade.go   serve /app/temporalidade/* e o assistente
internal/model/temporalidade/          tabela oficial, montagem do pedido à IA, memória (casos)
internal/platform/llm/                 cadeia de IA: Gemini (principal) → Groq (reserva), com cota local
web/src/ViewTemporalidade + ScriptTemporalidade   a tela e o botão flutuante
web/src/ViewTTCasos + ScriptTTCasos               a revisão do arquivista
```

## 10.2 Controller `temporalidade.go`

| Rota | Proteção | O que faz |
|---|---|---|
| `GET /app/temporalidade/` | sessão válida (consulta ao banco) | página da tabela com a ponte injetada e CSP própria |
| `GET /app/temporalidade/<arquivo>` | só o **cookie** de sessão | scripts, estilos e JSONs (o conteúdo é público; evita uma consulta ao banco por arquivo) |
| `GET/POST /app/temporalidade/agente` | sessão + mesma origem + JSON | estado e chamadas do assistente |
| `POST /app/temporalidade/feedback` | sessão + mesma origem + JSON | Certo/Errado (não chama a IA) |
| RPC `tt.casosListar/casoAprovar/casoRejeitar` | sessão + **arquivista** (ADM ou peso ≥ 2) | revisão da memória |

### Detalhes

- **`moduloTT.iniciar`** (`sync.Once`): na primeira requisição abre as duas pastas embutidas, lê os prompts
  (`agent/prompts.json`) e a árvore (na raiz ou em `data/`, conforme o formato do outro repositório) e monta a
  **tabela oficial** (`temporalidade.CarregarTabela`). O erro também fica guardado: arquivo embutido quebrado não
  é tentado de novo a cada requisição.
- **`arquivo`** guarda em memória, por arquivo: os bytes, o **ETag** (SHA-256 truncado), o tipo MIME e uma versão
  **gzip** calculada uma vez (só se ficar menor). A árvore de 1,2 MB trafega com ~150 KB.
- **`injetarPonteTT`**: põe no `<head>` o `scoaci.js` da ponte (aplica o tema antes da pintura), a fonte da marca e o
  `scoaci.css`, e prefixa o título com "SCOACI ·".
- **`versionarReferencias`**: acrescenta `?v=<hash>` aos `src`/`href` locais. Um deploy novo **muda o endereço**
  de cada arquivo alterado, então o navegador nunca usa a versão antiga guardada no cache.
- **Cache:** página `no-store`; demais arquivos `private, no-cache` com ETag. O navegador sempre pergunta "mudou?"
  e, se não mudou, recebe um 304 de poucos bytes.
- **`cspTT`**: a página da tabela só carrega arquivos próprios (sem CDN) e só conversa com o próprio servidor;
  `frame-ancestors 'self'` deixa embutir só no SCOACI.
- **Bloqueios em `ttArquivo`:** `fs.ValidPath` impede `../`; arquivos `.txt` e `agent/prompts.json` não são servidos
  (os prompts ficam só no servidor).
- **`mesmaOrigem`**: proteção CSRF dos `POST`.
  - exige `Content-Type: application/json`, que um formulário de outro site não consegue enviar sem CORS;
  - recusa `Sec-Fetch-Site` diferente de `same-origin`;
  - se houver `Origin`, ele tem de ser o próprio host.
- **`ttAgente`**:
  1. checa origem, sessão, configuração e o **limite por usuário por hora** (`temporalidade.Limite`);
  2. decodifica com teto de 40 KB e monta as mensagens (`temporalidade.Montar`);
  3. no modo chat, **lembra casos aprovados** parecidos e os anexa (`Lembrar` + `AnexarMemoria`);
  4. chama a IA pela cadeia Gemini → Groq (`a.LLM.Completar`, ver 3.11) e, no modo pesquisa, confere se a
     resposta é um objeto JSON;
  5. devolve `texto`/`json`, o `modelo` e os **`casos`** usados.

  O log guarda **só usuário, modo e quantos casos**, nunca a pergunta (LGPD).
- **`ttFeedback`**: decodifica (até 16 KB), chama `temporalidade.Registrar`, traduz o limite para HTTP 429 e audita
  `TT_CASO_MARCADO`.
- **Revisão (RPC):** `exigirArquivista` + `Listar`/`Contagens`/`Aprovar`/`Rejeitar`, com auditoria
  `TT_CASO_APROVADO`/`TT_CASO_REJEITADO`.

## 10.3 Model `temporalidade/`

### `tabela.go`

- **`CarregarTabela`**: percorre a árvore recursivamente e indexa as **folhas** com `documento` e código válido
  (`ReCodigo`). Para cada uma guarda descrição, prazos, destino e o **caminho** (função > subfunção > atividade),
  no mesmo formato que o `agente.js` usa (`LinhaCandidata`).
  - O truque `append(caminho[:len(caminho):len(caminho)], n)` limita a capacidade da fatia (*slice*) para que
    ramos irmãos não sobrescrevam o caminho um do outro.
- **Semelhança de textos** (sem IA, sem banco):
  - `Normalizar`: minúsculas, sem acento, só letras e números;
  - `Termos`: tira palavras muito comuns e reduz plural simples;
  - `Semelhanca`: coeficiente de **Dice**, `2·|A∩B| / (|A|+|B|)`, de 0 (nada em comum) a 1 (iguais);
  - `Obvio`: a descrição já contém o nome da tipologia.

### `agente.go`

- **`Montar`**: porta fiel do `api/agente.js` do outro repositório.
  - Corta e normaliza as candidatas (no máximo 14, 420 caracteres cada).
  - **Pesquisa:** pede JSON com a consulta e as candidatas.
  - **Chat:**
    - mantém só os papéis `user`/`assistant`, porque um papel `system` vindo do navegador seria uma tentativa de
      trocar as regras;
    - guarda as 6 mensagens finais (pergunta até 1000 caracteres);
    - exige que a última seja do usuário e anexa as candidatas a ela.
- **`Limite`**: janela deslizante de 1 hora por usuário, em memória. O mapa é zerado se passar de 5000 usuários
  (proteção de memória).
- **`PerguntaDoPedido`**: o texto usado para lembrar casos (a última pergunta; se for curta, junto com a anterior).
- **`AnexarMemoria`**: põe uma segunda mensagem de sistema com a regra de uso da memória e acrescenta à pergunta as
  **linhas oficiais da tabela** das tipologias lembradas (a IA só pode citar candidatas) e o bloco "CASOS VALIDADOS
  PELO ARQUIVISTA". A memória ajuda a escolher, mas **nunca cria código nem prazo**.

### `casos.go`: a memória validada

Ciclo de vida: `pendente` → `aprovado` (ou `rejeitado`); um `aprovado` pode ganhar `revisar` se uma correção
nova o contradisser.

**`Registrar`**, as regras de discernimento, na ordem:

1. Limite de 20 marcações gravadas por usuário por hora, contadas **no banco** (vale entre instâncias).
2. **Coerência:** o código sugerido existe na tabela **e** o nome bate. Senão, `descartado`.
3. **Errado:** o código correto precisa existir, ser diferente do sugerido e vir com motivo.
4. **Certo óbvio** (sem ambiguidade e sem caso lembrado): `descartado`, porque não ensina nada.
5. **Duplicado:** mesma tipologia final e descrição com semelhança de 0,8 ou mais.
   - Se o caso existente está aprovado, só soma `confirmacoes` (`confirmado`).
   - Se está pendente, devolve `repetido` e não grava nada.
6. **Origem:** se a resposta usou um caso lembrado e confirmou a mesma tipologia, o caso novo nasce ligado a ele.
7. Grava como **pendente**.
8. Se for correção, `marcarContradicoes` põe em `revisar` os aprovados parecidos (0,6 ou mais) que apontavam para a
   tipologia agora dada como errada.

Demais funções:

- **`Lembrar`**:
  - usa só casos aprovados, fora de revisão, com código ainda existente na tabela e semelhança de 0,34 ou mais;
  - correções ganham +0,15 de prioridade e confirmações um pequeno bônus;
  - devolve até 4.
- **`Listar`**:
  - filtros por situação;
  - em "para revisar", os casos marcados vêm primeiro.
- **`Contagens`**:
  - devolve os totais por situação;
  - alimenta o selo do menu.
- **`Aprovar`**:
  - vale para casos pendentes e para os marcados "para revisar";
  - aceita **ajuste**: um código diferente do sugerido transforma o acerto em correção e exige motivo;
  - confere de novo se a tipologia ainda existe na tabela.
- **`Rejeitar`** tira o caso da memória; o registro fica no histórico.

## 10.4 Ponte `web/tt/ponte/`

### `scoaci.js`

Carregado no `<head>`, **antes** dos scripts da tabela.

- **Tema:**
  - aplica o `sca_tema` do cookie antes da pintura, sem "piscar" claro e escuro;
  - acompanha as trocas da tela principal por `postMessage`, aceitando **só** mensagens da mesma origem.
- **Embutido:**
  - a classe `no-scoaci` marca que a tabela está dentro do SCOACI e esconde a barra e o botão próprios dela;
  - `?agente=1` liga o modo "só assistente" (classe `so-agente`), usado na janela do botão flutuante.
- **Conversa persistente:** a ponte troca `Storage.prototype.getItem/setItem/removeItem` **só para a chave**
  `agente_conversa` da `sessionStorage`. Ela passa a ficar em `localStorage` (`sca_tt_agente`), sem editar o
  código da tabela. O SCOACI apaga ao sair.
- **Sessão expirada:** intercepta `fetch`. Um 401 do assistente avisa a tela principal, que leva ao login.
- **Memória (`Memoria`):**
  - captura `casos` das respostas do assistente;
  - observa a lista de mensagens com `MutationObserver` e acrescenta, em cada resposta com tipologia, os botões
    **Certo/Errado**, o formulário de correção (prévia do nome pelo `docByCod` da tabela) e a nota "Baseado em caso
    semelhante validado...";
  - identifica cada resposta por **posição + hash** do texto (`k`), para respostas iguais não dividirem o mesmo
    estado;
  - "Perguntar ao assistente" é a **única** ação daqui que chama a IA, e a resposta dela, se confirmada, vira a
    correção.

### `scoaci.css`

- paleta da marca no tema claro;
- tema escuro inteiro;
- modo "só assistente" (esconde tudo menos o painel);
- estilos dos botões Certo/Errado;
- impressão sempre clara.

## 10.5 Sincronização com o repositório da tabela

Capítulo 2, `scripts/sincronizar-temporalidade.sh`. Rode o script, revise o diff e faça commit. O build não busca
nada fora do repositório.
