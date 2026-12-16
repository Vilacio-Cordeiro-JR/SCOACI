# 12. Front-end

O front é uma **SPA** (aplicação de página única) em HTML, CSS e JavaScript **sem framework e sem etapa de
build de JS**. Veio do Google Apps Script e foi preservado para o usuário não sentir a migração. Bibliotecas por CDN:

- **Tailwind CSS**, para os utilitários de layout (`flex`, `p-4`...);
- **Font Awesome 6.0**, para os ícones;
- **Chart.js 4.4.1** (versão fixa, auditoria F1), para os gráficos do dashboard;
- **IBM Plex**, a fonte da marca.

## 12.1 Organização dos arquivos (`web/src/`)

| Tipo | Arquivos | Papel |
|---|---|---|
| Esqueleto | `Index.html` | cabeçalho, menu lateral, área principal e os *includes* de todas as telas e scripts |
| Estilo | `Style.html` | tokens de tema claro/escuro (`html[data-tema=...]`), animações, componentes próprios (`sca-*`), menu em grupos, botão do assistente |
| Núcleo | `ScriptCore.html` | `Store` (cache com TTL), `Utils`, `Sessao`, `Views`, `esc`, `$`, `Loading`, `Modal`, `Cota`, `Api`, `Auth`, `Tema`, `MenuGrupos`, navegação, menu responsivo, `parseProcessoEAno` |
| Armazenamento | `ScriptStorage.html` | `Armazenamento` (cookie + localStorage com `try/catch`) e `Consentimento` (LGPD: nada é guardado sem aceite) |
| Telas | `View<X>.html` + `Script<X>.html` | Dashboard, Rearquivo, Desarquivo, Perdidos, Caixas, Mapa, Temporalidade, Casos do assistente, Usuários, OS, Notificações, Manual |
| Sinais de fundo | `ScriptPresence.html`, parte de `ScriptNotificacoes.html` | presença online e sincronização do sino a cada 45 s, em modo silencioso |

`web/transporte/` são os scripts **do back-end novo** que o build injeta:

- **`ScriptTransporte`**: recria `google.script.run` com um `Proxy` que transforma
  `google.script.run.withSuccessHandler(ok).funcao(a, b)` em `POST /api/rpc/funcao {"args":[a,b]}`. Detalhes:
  - manda `X-Requested-With: scoaci` (CSRF) e o token do portão;
  - tempo limite de 60 s com `AbortController`;
  - adia a sincronização do sino com a aba oculta ou parada há 10 min (economia de cota do banco).
- **`ScriptPortao`**: a tela de captcha antes do login (local ou reCAPTCHA).
- **`ScriptSessao`**: na página protegida, troca "mostrar login" por "voltar para `/`" e faz o logout com
  `fetch(..., {keepalive:true})`, que sobrevive à troca de página.
- **`ScriptPWA`**: registra o service worker.

`web/public/`:

- `manifest.webmanifest` (instalável como app; `start_url: /app`);
- ícones;
- `offline.html`;
- **`sw.js`**:
  - **nunca** guarda `/app`, `/api` ou `/interno` em cache (dados e telas internas sempre da rede);
  - guarda só os arquivos estáticos públicos;
  - mostra `offline.html` sem rede;
  - trata os avisos **Web Push**: com o site em primeiro plano, delega ao próprio site; senão, mostra a notificação
    do sistema; o clique abre ou foca o `/app`.

## 12.2 Padrões do JavaScript

- **Uma tela = `Views.<nome> = { aoAbrir() {...} }`**. `navegarPara('nome')` esconde as outras seções, mostra
  `#view-nome`, marca o item do menu e chama `aoAbrir`.
- **Toda chamada ao servidor passa por `Api.chamar(rota, dados, opções)`**:
  - mostra o *loading* (a não ser `silencioso`) e trata o erro com o modal certo pelo `code`;
  - devolve `null` em erro, então o padrão nas telas é `const res = await Api.chamar(...); if (!res) return;`;
  - `_emVoo` **deduplica** chamadas idênticas simultâneas (um duplo clique não dispara duas gravações).
- **Texto do usuário em HTML sempre com `esc()`**, que troca `& < > " '` por entidades. Os modais usam
  `textContent`, que nunca interpreta HTML. Esses são os cuidados contra **XSS**.
- **Sessão sem token no JavaScript** (auditoria S9): `Sessao.token`, `sca_token` e `sca_rt` guardam só o
  **marcador** `"cookie"`. O token de verdade fica no cookie HttpOnly e o servidor lê de lá. `Auth.guardarToken`
  grava o marcador; `Auth.iniciar` troca um token antigo, de antes da mudança, pelo marcador que o servidor devolve.
- **Troca de senha** (`ViewConta` + `ScriptConta`, objeto `Conta`):
  - voluntária pelo menu Usuário → Trocar minha senha;
  - obrigatória quando o login ou a `sessaoAtual` trazem `trocarSenha: true`, ou quando alguma rota responde
    `TROCA_SENHA`. Nesse caso o modal abre sem Cancelar (só Sair), `Auth.aplicar` não inicia os sinais de fundo e,
    depois da troca, a página recarrega já liberada. A trava de verdade é no servidor; o modal é só a interface.
- **`localStorage`/`sessionStorage` sempre dentro de `try/catch`**: navegação privada ou bloqueio não pode quebrar
  a tela.
- **Tema**:
  - um script no `<head>` lê o cookie `sca_tema` **antes do CSS** (a página não pisca em claro);
  - `Tema.alternar()` troca o tema e dispara o evento `sca-tema`, que as telas embutidas (tabela) escutam;
  - `Tema.cor('--var')` lê cores do tema para gráficos e PDF.
- **Ícones do Font Awesome 6.0**: confira se o ícone existe nessa versão (alguns nomes só existem em 6.1+).

## 12.3 Telas com lógica própria

- **Dashboard**:
  - quatro indicadores, as filas de rearquivo e desarquivo (lançamento manual, em lote ou por TXT) e
    "Rearquivar tudo";
  - perdidos em pesquisa e OS abertas;
  - os gráficos são desenhados **por último**, dentro de `try/catch`; um erro de gráfico não quebra a tela.
- **Perdidos**:
  - cards que carregam o detalhe ao abrir e uma linha de ações (PDF, Reprocurar, Editar, Excluir);
  - caixa Procurar e filtro de situação;
  - **gerador de PDF próprio** (`PrDoc`), com A4, várias páginas, Helvetica e quebra de linha pela largura real
    das letras (tabela de larguras AFM).
- **Caixas**: visão por setor (pastas e setores recolhíveis, estado salvo no navegador) ou paginada; o modal da caixa
  tem os processos e as sugestões de busca.
- **Mapa**:
  - planta em **SVG** gerada a partir de coordenadas fixas (`MAPA_ANDARES`);
  - estantes clicáveis com a sigla escrita na orientação da estante;
  - *zoom* e arraste com gestos, troca de andar com animação e PDF A4.
- **Temporalidade**: a tabela embutida em `<iframe>` com altura calculada para a página não rolar, e o **botão
  flutuante** do assistente (`AgenteFab`), que acompanha o teclado no celular pela `visualViewport`.
- **Casos do assistente**: revisão do arquivista; o item do menu aparece só se o servidor responder que a pessoa pode
  revisar.
- **Manual**: conteúdo gerado em HTML fixo, com índice, destaque do tópico visível (`IntersectionObserver`) e busca.

## 12.4 Manifesto de hashes (front "congelado")

`testes/arquitetura/testdata/gas_front.sha256` guarda o SHA-256 de cada arquivo de `web/src`. O teste
`TestFrontOriginalIntocado` falha se um arquivo mudar sem o manifesto ser atualizado. É um **portão consciente**:
mudança no front precisa ser intencional e revisada. Depois de editar `web/src/X.html`:

```bash
h=$(sha256sum web/src/X.html | cut -d' ' -f1)
sed -i "s/^[0-9a-f]\{64\}\(  *X.html\)$/$h\1/" testes/arquitetura/testdata/gas_front.sha256
```

Arquivo novo: acrescente a linha `<hash>  NovoArquivo.html` mantendo a ordem alfabética.
