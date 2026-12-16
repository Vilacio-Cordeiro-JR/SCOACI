# 11. Views e montagem do front

## 11.1 `internal/view/`: presenters

A **View** do servidor transforma structs dos models em **exatamente o JSON que o front espera**. O front veio do
Apps Script e não mudou de formato: campos em `camelCase`, datas como texto `dd/mm/aaaa hh:mm` ou ISO, ids como texto.

- **`type M = map[string]any`**: um *alias* curto para montar objetos JSON.
- `presenters.go`, `caixas.go` e `temporalidade.go`: uma função por tela ou objeto (`Cargos`, `Usuarios`,
  `ItemFila`, `Concluidos`, `ResumoPerdido`, `DetalhePerdido`, `OS`, `Recorrentes`, `Dashboard`, `Sincronizacao`,
  `Setores`, `Mapa`, `TTCaso`...).
  - Ponteiro `nil` vira `""` ou `null` (`caixa`, `isoP`, `fmtTsPtr`).
  - Números de processo viram texto (`numero`), porque o front compara como texto.
  - `DetalhePerdido` monta os POPs com o estado de cada caixa (`pendente`, `vazio`, `encontrado`) cruzando o plano
    com o histórico.
  - `Dashboard` aplica a visibilidade por sessão (OS que a pessoa pode ver, permissão do "Rearquivar tudo").
- **`captcha.go`**: desenha o captcha local em **SVG** gerado no servidor. Cada caractere tem posição, tamanho,
  rotação e cor aleatórios, sobre linhas e pontos de ruído; isso atrapalha o OCR simples. `html.EscapeString` em
  cada caractere impede injetar marcação no SVG.
- **`paginas/`**: embute o `app.html` protegido (capítulo 3).

## 11.2 `internal/webbuild/webbuild.go`: o "HtmlService" em tempo de build

No Apps Script, o `HtmlService` montava a página **a cada acesso**, resolvendo `<?!= include('X'); ?>`. Aqui isso
acontece **uma vez, no build**, sem alterar os arquivos originais de `web/src`.

- **Expressões regulares** (L27-35):
  - `reInclude` acha os *includes*;
  - `reUsuarios` troca a lista de usuários, que vinha embutida no HTML, por `[]` (agora vem do servidor
    **depois** do captcha);
  - `reScriptlet` acha qualquer `<? ... ?>` que sobrou;
  - `reView` e `reScriptApp` removem telas e scripts internos da página pública.
- **`Montar`**:
  1. lê o `Index.html`; na página pública remove as telas;
  2. resolve os *includes* **recursivamente** (`resolver`, no máximo 5 níveis, para detectar ciclo);
  3. **falha o build** se sobrou algum scriptlet do Apps Script, para nada de GAS ir para produção;
  4. injeta logo após `<head>` o cabeçalho PWA (título, manifest, ícones, cor do tema) e o `ScriptTransporte`;
  5. injeta antes de `</body>` os scripts finais (portão ou sessão, e PWA).
- **`append(out[:loc[1]:loc[1]], ...)`**: a forma de 3 índices fixa a capacidade da fatia; assim o `append` cria
  um novo vetor e não sobrescreve o resto do HTML.
- **`CopiarPasta`**: copia `web/public` (manifest, ícones, service worker, página offline) para `web/dist`.

Para acrescentar uma tela nova:

1. crie `web/src/ViewX.html` e `ScriptX.html`;
2. inclua os dois no `Index.html`;
3. se o script só serve às telas internas, acrescente `X` à lista do `reScriptApp`;
4. registre os hashes no manifesto (capítulo 13).
