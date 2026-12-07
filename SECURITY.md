# Segurança e LGPD — SCOACI

## Como relatar uma vulnerabilidade

**Não abra issue pública** e não publique detalhes da falha.

1. Use a aba **Security → Report a vulnerability** deste repositório (relato privado), ou
2. fale diretamente, em particular, com o mantenedor do repositório.

Inclua: o que acontece, como reproduzir e o impacto que você percebeu. Não acesse, altere nem copie dados reais
além do mínimo necessário para demonstrar o problema. Responderemos assim que possível e combinaremos a divulgação
depois da correção.

## Medidas de proteção

| Área | Medida |
|---|---|
| Entrada | Verificação contra robôs (captcha próprio assinado ou reCAPTCHA) antes da lista de usuários e do login. Limite de requisições por IP. |
| Autenticação | Senhas com PBKDF2-SHA256 (600 mil iterações). 5 tentativas erradas bloqueiam o usuário por 15 minutos. Aviso enquanto a senha padrão estiver em uso. |
| Sessão | Token aleatório de 256 bits; o banco guarda só o hash. Cookie `HttpOnly`, `Secure`, `SameSite=Strict`. 6 h, ou 30 dias com "manter conectado" (só com consentimento de cookies). Trocar senha ou cargo encerra as sessões. |
| Telas | A página interna (`/app`) só é entregue com sessão válida; a página pública não contém as telas. |
| Autorização | Permissões conferidas no servidor em todas as rotas (testes cobrem cada rota e perfil). |
| Requisições | Proteção contra CSRF (cabeçalho obrigatório nas escritas, sem CORS), CSP, `X-Frame-Options`, `nosniff`, `Referrer-Policy`. |
| Banco | SQL sempre parametrizado (verificado por teste de arquitetura). Conexão com TLS. |
| Rotas internas | Rotinas agendadas, espelho da planilha e webhook exigem segredos próprios, comparados em tempo constante. |
| Integrações | Web Push só envia para serviços de push oficiais (evita SSRF); conteúdo cifrado ponta a ponta (RFC 8291). |
| Segredos | Nenhum no repositório. Vêm de variáveis de ambiente ou são gerados e guardados no banco (`segredos_sistema`). |
| Erros | O cliente recebe mensagem genérica; o detalhe fica só no log do servidor. |
| Front | Todo texto vindo do servidor é escapado antes de ir para a página. O service worker nunca guarda telas internas nem dados. |

## Dados pessoais tratados (inventário)

O SCOACI é um sistema interno da Prefeitura: os titulares dos dados são, principalmente, os **servidores que o usam**.

| Dado | Onde fica | Para quê | Guarda |
|---|---|---|---|
| Nome e cargo do usuário | `usuarios`, `cargos` | Identificar quem usa e o que pode fazer | Enquanto o usuário existir |
| Senha | `usuarios` (só o hash) | Autenticação | Enquanto o usuário existir |
| Sessões | `sessoes` (hash do token) | Manter o acesso | Até expirar (6 h ou 30 dias) ou sair |
| Tentativas de login | `login_bloqueios` | Bloquear força bruta | Temporário |
| Presença (online/última atividade) | `usuarios` | Mostrar quem está ativo | Atualizado com o uso |
| Auditoria (usuário, ação, detalhes, processos, IP) | `auditoria` | Rastrear quem fez o quê | Somente inserção; prazo de guarda a definir pela Prefeitura |
| Notificações | `notificacoes` | Avisos do sino | 14 dias |
| Inscrições de aviso no aparelho | `usuario_webpush` | Entregar avisos | Até desativar, sair do aparelho ou o navegador cancelar |
| Tópico ntfy / telefone WhatsApp | `usuario_push` | Avisos externos (opcionais) | Até desativar |
| Textos livres de OS e comentários | `ordens_servico`, `os_comentarios` | Pedidos de trabalho | Enquanto a OS existir |

**Números de processo** são registros administrativos, mas podem levar a pessoas quando cruzados com outros sistemas.
Por isso eles **não saem do sistema** nos avisos (Web Push, ntfy, WhatsApp) e não devem aparecer em issues, commits,
capturas de tela ou dados de teste.

### Para onde os dados vão

| Serviço | Papel | O que recebe |
|---|---|---|
| Vercel | Hospedagem do servidor (região São Paulo) | Requisições e logs de acesso |
| Neon | Banco de dados PostgreSQL | Todos os dados do sistema |
| Google (planilha espelho) | Cópia para consulta e auditoria, na conta da Prefeitura | Tabelas de negócio e auditoria — **nunca** senhas, sessões, tokens, inscrições de push nem telefones |
| Serviços de push (Google, Mozilla, Apple, Microsoft) e ntfy | Entrega de avisos | Título e texto curto do aviso, sem processos nem descrições |
| CDNs (Tailwind, cdnjs, jsDelivr, Google Fonts) | Bibliotecas e fontes do front | O IP do navegador de quem acessa |

### Pontos de atenção (pendentes)

- Confirmar no painel do Neon que o banco está na região **São Paulo**.
- Definir o **prazo de guarda** da auditoria e dos registros de presença.
- A planilha espelho deve ficar restrita às pessoas autorizadas (compartilhamento do Google Drive).
- Avaliar hospedar as bibliotecas do front no próprio servidor, para não expor o IP dos usuários às CDNs.
- O plano Hobby da Vercel é de uso não comercial; para a operação oficial, usar contas e contratos da Prefeitura.

## Regras para quem desenvolve

1. Nenhum dado real (nomes, processos, telefones, IPs) em código, testes, migrações, issues ou capturas de tela.
2. Nenhum segredo no repositório. Se vazar, **troque o segredo** — apagar o commit não basta.
3. Avisos externos sem número de processo e sem descrição de OS.
4. Toda tabela nova com dado pessoal: atualize o inventário acima e decida se ela vai (ou não) para a planilha espelho.

Detalhes técnicos no [Manual do desenvolvedor](docs/DESENVOLVIMENTO.md#12-segurança-e-lgpd-no-dia-a-dia).
