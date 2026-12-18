// Package config lê a configuração do processo a partir de variáveis de ambiente.
// Em produção (Vercel) os valores vêm das variáveis de ambiente do projeto e, sem elas, de segredos guardados no
// banco; no caminho alternativo (Cloud Run), do Secret Manager; localmente, de um .env.
package config

import (
	"crypto/rand"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

type Ambiente string

const (
	Desenvolvimento Ambiente = "desenvolvimento"
	Homologacao     Ambiente = "homologacao"
	Producao        Ambiente = "producao"
)

type Config struct {
	Ambiente    Ambiente
	Porta       string
	NivelLog    string
	Fuso        *time.Location
	DirWeb      string // pasta do front compilado no disco; vazio = usa o front embutido no binário (web.Dist)
	VersaoBuild string

	// Banco: DATABASE_URL completo OU partes (Cloud SQL via socket /cloudsql/<instância>).
	BancoURL         string
	BancoMaxConexoes int32

	// Tempo limite de leitura de cada requisição HTTP.
	TimeoutRequisicao time.Duration

	// Segurança
	SegredoApp           []byte // HMAC do captcha/portão (variável de ambiente ou, se ausente em produção, gerado e guardado no banco)
	SegredoDoBanco       bool   // true = SegredoApp será carregado do banco na inicialização (seguranca.SegredoPersistente)
	CaptchaProvedor      string // local | recaptcha
	RecaptchaSite        string
	RecaptchaSegredo     string
	CaptchaRespostaTeste string // SÓ testes automatizados; proibido em produção
	CookieSeguro         bool
	CronSegredo          string
	WebhookSegredo       string

	ProxiesConfiaveis int // saltos de proxy confiáveis no X-Forwarded-For (produção: Firebase Hosting + Google)

	// Integrações
	EspelhoURL         string // URL do Web App do Apps Script da planilha (vazio = espelho desligado)
	EspelhoSegredo     string // segredo compartilhado com a planilha
	NtfyURL            string
	LinkSite           string
	EvolutionURL       string
	EvolutionAPIKey    string
	EvolutionInstancia string

	// Assistente da Tabela de Temporalidade: Gemini (principal) e Groq (reserva), ambos pela API compatível com a
	// OpenAI. Sem nenhuma das chaves, o assistente fica desligado.
	GeminiChave, GeminiURL, GeminiModelo, GeminiReserva, GeminiRaciocinio string
	LLMChave, LLMURL, LLMModelo, LLMReserva, LLMRaciocinio                string
	LLMLimiteHora                                                         int // perguntas por usuário por hora
}

// Carregar lê e valida o ambiente. Erros de configuração abortam a inicialização.
func Carregar() (Config, error) {
	c := Config{
		Ambiente:          Ambiente(valor("AMBIENTE", string(ambientePadrao()))),
		Porta:             valor("PORT", "8080"),
		NivelLog:          valor("LOG_LEVEL", "info"),
		DirWeb:            os.Getenv("WEB_DIR"),
		VersaoBuild:       valor("VERSAO_BUILD", valor("VERCEL_DEPLOYMENT_ID", "dev")),
		BancoMaxConexoes:  int32(inteiro("DB_MAX_CONEXOES", 5)),
		TimeoutRequisicao: time.Duration(inteiro("HTTP_TIMEOUT_SEG", 30)) * time.Second,
	}

	// Na Vercel (VERCEL=1) o X-Forwarded-For chega com 1 salto confiável (o edge da Vercel).
	naVercel := os.Getenv("VERCEL") == "1"
	c.ProxiesConfiaveis = inteiro("PROXIES_CONFIAVEIS", map[bool]int{true: 1, false: 0}[naVercel])
	c.CaptchaProvedor = valor("CAPTCHA_PROVEDOR", "local")
	c.RecaptchaSite, c.RecaptchaSegredo = os.Getenv("RECAPTCHA_SITE_KEY"), os.Getenv("RECAPTCHA_SEGREDO")
	c.CaptchaRespostaTeste = os.Getenv("CAPTCHA_RESPOSTA_TESTE")
	c.CookieSeguro = valor("COOKIE_SEGURO", map[bool]string{true: "false", false: "true"}[c.Ambiente == Desenvolvimento]) == "true"
	// CRON_SECRET é o nome que a Vercel usa no cabeçalho "Authorization: Bearer" dos Cron Jobs.
	c.CronSegredo, c.WebhookSegredo = valor("CRON_SEGREDO", os.Getenv("CRON_SECRET")), os.Getenv("WEBHOOK_SEGREDO")
	c.NtfyURL, c.LinkSite = valor("NTFY_URL", "https://ntfy.sh"), os.Getenv("LINK_SITE")
	if c.LinkSite == "" && naVercel && os.Getenv("VERCEL_PROJECT_PRODUCTION_URL") != "" {
		c.LinkSite = "https://" + os.Getenv("VERCEL_PROJECT_PRODUCTION_URL") + "/app"
	}
	c.EspelhoURL, c.EspelhoSegredo = strings.TrimSpace(os.Getenv("ESPELHO_URL")), os.Getenv("ESPELHO_SEGREDO")
	c.EvolutionURL, c.EvolutionAPIKey, c.EvolutionInstancia = os.Getenv("EVOLUTION_URL"), os.Getenv("EVOLUTION_APIKEY"), os.Getenv("EVOLUTION_INSTANCIA")

	c.GeminiChave = strings.TrimSpace(os.Getenv("GEMINI_API_KEY"))
	c.GeminiURL = valor("GEMINI_API_URL", "https://generativelanguage.googleapis.com/v1beta/openai")
	c.GeminiModelo = valor("GEMINI_MODELO", "gemini-3.8-flash")
	c.GeminiReserva = valor("GEMINI_MODELO_RESERVA", "gemini-3.5-flash-lite")
	c.GeminiRaciocinio = valor("GEMINI_RACIOCINIO", "low")
	c.LLMChave = strings.TrimSpace(valor("LLM_API_KEY", os.Getenv("GROQ_API_KEY")))
	c.LLMURL = valor("LLM_API_URL", "https://api.groq.com/openai/v1")
	c.LLMModelo, c.LLMReserva = valor("LLM_MODELO", "openai/gpt-oss-20b"), os.Getenv("LLM_MODELO_RESERVA")
	c.LLMRaciocinio, c.LLMLimiteHora = valor("LLM_RACIOCINIO", "low"), inteiro("LLM_LIMITE_HORA", 30)

	var errs []error
	if seg := os.Getenv("SEGREDO_APP"); seg != "" {
		c.SegredoApp = []byte(seg)
	} else if c.Ambiente == Producao || c.Ambiente == Homologacao {
		// Sem variável: o servidor gera 32 bytes aleatórios uma única vez e guarda no banco (estável entre
		// instâncias e deploys). Evita ter de cadastrar segredos à mão no painel da hospedagem.
		c.SegredoDoBanco = true
	} else {
		c.SegredoApp = make([]byte, 32) // dev: segredo aleatório por processo
		_, _ = rand.Read(c.SegredoApp)
	}
	if len(c.SegredoApp) > 0 && len(c.SegredoApp) < 32 {
		errs = append(errs, errors.New("SEGREDO_APP deve ter ao menos 32 caracteres"))
	}
	switch c.CaptchaProvedor {
	case "local":
	case "recaptcha":
		if c.RecaptchaSite == "" || c.RecaptchaSegredo == "" {
			errs = append(errs, errors.New("CAPTCHA_PROVEDOR=recaptcha exige RECAPTCHA_SITE_KEY e RECAPTCHA_SEGREDO"))
		}
	default:
		errs = append(errs, fmt.Errorf("CAPTCHA_PROVEDOR inválido: %q (local | recaptcha)", c.CaptchaProvedor))
	}
	if c.CaptchaRespostaTeste != "" && c.Ambiente == Producao {
		errs = append(errs, errors.New("CAPTCHA_RESPOSTA_TESTE é proibido em produção"))
	}
	// Sem CRON_SEGREDO/CRON_SECRET os endpoints de cron recusam tudo (as recorrentes seguem sendo geradas
	// durante o uso). Se informado, precisa ser forte.
	if c.EspelhoURL != "" && len(c.EspelhoSegredo) < 24 {
		errs = append(errs, errors.New("ESPELHO_URL exige ESPELHO_SEGREDO com 24+ caracteres"))
	}
	if c.CronSegredo != "" && len(c.CronSegredo) < 24 {
		errs = append(errs, errors.New("CRON_SEGREDO/CRON_SECRET precisa de 24+ caracteres"))
	}
	if c.Ambiente == Producao && !c.CookieSeguro {
		errs = append(errs, errors.New("produção exige cookies seguros (COOKIE_SEGURO=true)"))
	}
	switch c.Ambiente {
	case Desenvolvimento, Homologacao, Producao:
	default:
		errs = append(errs, fmt.Errorf("AMBIENTE inválido: %q", c.Ambiente))
	}

	fuso, err := time.LoadLocation(valor("FUSO", "America/Sao_Paulo"))
	if err != nil {
		errs = append(errs, fmt.Errorf("FUSO inválido: %w", err))
	}
	c.Fuso = fuso

	c.BancoURL, err = montarURLBanco()
	if err != nil {
		errs = append(errs, err)
	}
	if c.BancoMaxConexoes < 1 || c.BancoMaxConexoes > 20 {
		errs = append(errs, errors.New("DB_MAX_CONEXOES deve ficar entre 1 e 20 (o Neon 0,25 CU aceita ~100 no total)"))
	}
	return c, errors.Join(errs...)
}

// montarURLBanco aceita DATABASE_URL_UNPOOLED (integração Neon da Vercel, conexão direta — preferida),
// DATABASE_URL pronto ou monta a partir de DB_USER/DB_PASS/DB_NAME e
// DB_HOST (TCP) ou INSTANCE_CONNECTION_NAME (socket Unix do Cloud SQL no Cloud Run).
func montarURLBanco() (string, error) {
	for _, chave := range []string{"DATABASE_URL_UNPOOLED", "DATABASE_URL"} {
		if u := os.Getenv(chave); u != "" {
			return u, nil
		}
	}
	usuario, senha, nome := os.Getenv("DB_USER"), os.Getenv("DB_PASS"), valor("DB_NAME", "scoaci")
	if usuario == "" {
		return "", errors.New("defina DATABASE_URL ou DB_USER/DB_PASS/DB_NAME")
	}
	q := url.Values{}
	q.Set("search_path", "scoaci,public")
	if inst := os.Getenv("INSTANCE_CONNECTION_NAME"); inst != "" {
		q.Set("host", "/cloudsql/"+inst)
		return fmt.Sprintf("postgres://%s:%s@/%s?%s", url.PathEscape(usuario), url.PathEscape(senha), nome, q.Encode()), nil
	}
	host := valor("DB_HOST", "localhost:5432")
	q.Set("sslmode", valor("DB_SSLMODE", "disable"))
	return fmt.Sprintf("postgres://%s:%s@%s/%s?%s", url.PathEscape(usuario), url.PathEscape(senha), host, nome, q.Encode()), nil
}

func (c Config) EmProducao() bool { return c.Ambiente == Producao }

func valor(chave, padrao string) string {
	if v := strings.TrimSpace(os.Getenv(chave)); v != "" {
		return v
	}
	return padrao
}

func inteiro(chave string, padrao int) int {
	if v, err := strconv.Atoi(os.Getenv(chave)); err == nil {
		return v
	}
	return padrao
}

// ambientePadrao: na Vercel o ambiente vem de VERCEL_ENV (production → producao, preview → homologacao).
func ambientePadrao() Ambiente {
	switch os.Getenv("VERCEL_ENV") {
	case "production":
		return Producao
	case "preview":
		return Homologacao
	}
	return Desenvolvimento
}
