# Espelho do SCOACI no Google Sheets

Três funções, um script (`Codigo.gs`) vinculado à planilha **SCOACI - Espelho** (abas: AUDIT, uma aba por tabela do banco com o mesmo nome, e Entrada):

| Função | Como funciona |
|---|---|
| **Espelho total** | Cada tabela de negócio vira uma aba (processos, pendências, pedidos, caixas, setores, perdidos e planos, OS e eventos, recorrentes, usuários, cargos, notificações). Atualiza sozinha quando alguém usa o site. |
| **AUDIT** | Primeira aba. Cada ação registrada no sistema vira uma linha (Data/Hora, Usuário, Ação, Detalhes, **Processos**, IP). Em cadastros em lote/TXT, "Processos" lista cada processo enviado (ex.: `123/2020 · cx 5 · novo`). No banco: tabela `auditoria` (coluna `processos`). |
| **Espelho reverso** | Edições na planilha são gravadas no banco e aparecem no site. Editáveis: **processos** (caixa e linhas novas), **caixas**, **setores** e a aba **Entrada** (pedidos de rearquivo/desarquivo). O resto é somente leitura: a edição é desfeita, com uma nota explicando. |

Segurança e custo:
- Senhas, sessões, telefones e segredos **nunca** saem do banco.
- Toda alteração feita pela planilha passa pelas regras do sistema e fica na auditoria com o e-mail de quem editou.
- O envio acontece só quando o banco já está acordado (alguém usou o site, cron ou menu da planilha): o espelho não gasta a cota do Neon.
- Textos que começam com `=`, `+`, `-` ou `@` entram como texto (sem virar fórmula).

## Ativação (uma vez)

1. **Segredo:** invente um texto aleatório com 24+ caracteres (ex.: gerador de senhas). Ele vai em dois lugares.
2. **Planilha:** no Google Drive, crie uma planilha em branco chamada `SCOACI - Espelho`.
3. **Script:** na planilha, *Extensões → Apps Script*.
   - Apague o conteúdo de `Código.gs` e cole o de `Codigo.gs`.
   - *Configurações do projeto* (engrenagem) → marque *Mostrar o arquivo de manifesto "appsscript.json"* → volte ao editor, abra `appsscript.json` e cole o deste repositório.
   - Salve.
4. **Publicar:** *Implantar → Nova implantação → Tipo: App da Web* → *Executar como: Eu* → *Quem pode acessar: Qualquer pessoa* → *Implantar* → autorize → **copie a URL do App da Web**.
5. **Vercel:** *Settings → Environment Variables* → adicione `ESPELHO_URL` (a URL do passo 4) e `ESPELHO_SEGREDO` (o segredo) em Production → *Deployments → Redeploy*.
6. **Configurar:** recarregue a planilha → menu **SCOACI → 1. Configurar** (endereço do sistema e segredo).
7. **Primeira cópia:** **SCOACI → 2. Copiar tudo do sistema**.

## Uso

- **Linha nova** (processos, caixas, setores): deixe a coluna `pk` (oculta, coluna A) em branco e preencha os campos. Ao completar os obrigatórios, o sistema grava e preenche a linha. Enquanto faltar algo, aparece uma nota "⚠ Ainda não gravado".
- **Aba Entrada:** Tipo (`rearquivo`/`desarquivo`), Número, Ano, Caixa (opcional) → vira pedido no site; a coluna Resultado mostra o que aconteceu.
- **Excluir linhas** na planilha não apaga nada no sistema (a próxima cópia traz a linha de volta).
- Se algo parecer fora de sincronia: **SCOACI → 2. Copiar tudo do sistema**.

## Ao atualizar o script

Depois de colar uma versão nova do `Codigo.gs`: *Implantar → Gerenciar implantações → editar (lápis) → Versão: Nova versão → Implantar* (a URL continua a mesma).
