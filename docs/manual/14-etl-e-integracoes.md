# 14. Migração de dados (ETL) e integrações externas

## 14.1 `internal/etl/etl.go`: Firestore → PostgreSQL

Usado uma vez na virada do sistema antigo (Apps Script + Firestore) para o novo, e repetível em ensaio.

- **`Decodificar` / `valor`**: a API REST do Firestore devolve cada campo **tipado**
  (`{"stringValue":"x"}`, `{"integerValue":"5"}`, `{"timestampValue":...}`, `arrayValue`, `mapValue`). O ETL
  converte para valores Go simples, recursivamente.
- **Ajudantes de `Doc`** (`txt`, `num`, `caixa`, `data`, `lista`): leitura tolerante. Os dados antigos misturam
  texto e número, e campo ausente não derruba a carga.
- **`Carregar`**: **uma transação** para tudo. Com `-substituir`, esvazia as tabelas antes, e os gatilhos de
  `TRUNCATE` avisam o espelho. A ordem respeita as chaves estrangeiras: cargos → usuários → processos → pendências →
  perdidos (com o plano reconstruído, `planoDoGAS`) → recorrentes → OS. Devolve um **relatório origem × destino** e
  avisos (registros pulados e por quê).
- Não migra sessões (todos entram de novo), notificações (retenção curta) nem estatísticas (agora são calculadas
  por consulta).
- `etl_test.go` cobre a decodificação e a carga.

## 14.2 Planilha espelho: `integracoes/planilha/`

`Codigo.gs` é o Apps Script **vinculado à planilha** "SCOACI - Espelho". `LEIAME.md` explica a instalação.

- **Menu** (`onOpen`): configurar, ressincronizar tudo e enviar pendentes agora.
- **`configurar`**: pede o endereço do sistema e o **segredo** (o mesmo `ESPELHO_SEGREDO` da Vercel) e guarda nas
  *Script Properties*, fora das células.
- **`doPost`**: recebe os lotes do servidor, confere o segredo e aplica:
  - a aba `AUDIT` é só de acréscimo;
  - as outras abas são atualizadas por chave, inserindo, alterando ou apagando a linha;
  - `seguro_` neutraliza texto que começaria uma fórmula.
- **`aoEditar`**:
  - edição numa aba editável (processos, caixas, setores) é enviada à API, e o servidor valida;
  - edição em aba somente leitura é **desfeita** (`desfazer_`) com um aviso;
  - a aba **Entrada** aceita pedidos de rearquivo e desarquivo, que passam pela mesma regra do site.
- `appsscript.json`:
  - fuso de São Paulo e motor V8;
  - escopos mínimos (planilha, chamada externa, e-mail de quem editou);
  - o Web App executa como quem implantou e aceita chamadas anônimas. Por isso a proteção é o **segredo
    compartilhado**.

## 14.3 Outras integrações (resumo)

| Integração | Onde | Ligada por |
|---|---|---|
| Neon (PostgreSQL) | `config.montarURLBanco`, `platform/database` | `DATABASE_URL_UNPOOLED` / `DATABASE_URL` |
| ntfy (avisos no celular) | `model/notificacoes` | `NTFY_URL` (padrão ntfy.sh) |
| Web Push | `platform/webpush`, `model/notificacoes/webpush.go`, `web/public/sw.js` | sempre ligado; chave VAPID gerada no banco |
| WhatsApp (Evolution API) | `model/whatsapp`, `controller/http.go` | `EVOLUTION_URL`, `EVOLUTION_APIKEY`, `EVOLUTION_INSTANCIA`, `WEBHOOK_SEGREDO` |
| IA do assistente: Gemini (principal) e Groq (reserva) | `platform/llm` | `GEMINI_API_KEY` (+ `GEMINI_*`), `LLM_API_KEY` (+ `LLM_*`) |
| reCAPTCHA (opcional) | `model/seguranca` | `CAPTCHA_PROVEDOR=recaptcha` + chaves |
| Cron | `vercel.json`, `controller/http.go` | `CRON_SECRET` |
