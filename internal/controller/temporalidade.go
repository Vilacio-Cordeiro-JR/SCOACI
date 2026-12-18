package controller

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"mime"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"strings"
	"sync"
	"time"

	"scoaci/internal/model/acesso"
	"scoaci/internal/model/erros"
	"scoaci/internal/model/temporalidade"
	"scoaci/internal/platform/httpx"
	"scoaci/internal/platform/llm"
	"scoaci/internal/rpc"
	"scoaci/internal/view"
	"scoaci/web"
)

// Módulo Tabela de Temporalidade (Decreto n. 4.999/2025), aberto dentro da tela "Temporalidade" do /app.
//   GET  /app/temporalidade/            página da tabela (exige sessão válida)
//   GET  /app/temporalidade/<arquivo>   scripts, estilo e JSONs (exige o cookie de sessão; conteúdo é público)
//   GET  /app/temporalidade/_scoaci/... ponte de tema/sessão
//   GET  /app/temporalidade/agente      {ativo}: assistente configurado?
//   POST /app/temporalidade/agente      assistente (exige sessão; limite por usuário/hora)
// O conteúdo vem embutido no binário (web/tt), com ETag e gzip feitos uma vez por instância.

const ttPrefixo = "/app/temporalidade/"

// cspTT: a página da tabela só carrega arquivos próprios (sem CDNs) e só conversa com o próprio servidor.
const cspTT = "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline' https://fonts.googleapis.com; " +
	"font-src 'self' https://fonts.gstatic.com data:; img-src 'self' data:; connect-src 'self'; " +
	"object-src 'none'; base-uri 'self'; form-action 'self'; frame-ancestors 'self'"

type ttArquivo struct {
	dados, gz  []byte
	etag, tipo string
}

type moduloTT struct {
	once     sync.Once
	origem   fs.FS
	ponte    fs.FS
	prompts  temporalidade.Prompts
	tabela   *temporalidade.Tabela
	errIni   error
	mu       sync.Mutex
	arquivos map[string]*ttArquivo
}

func (m *moduloTT) iniciar() error {
	m.once.Do(func() {
		var err error
		if m.origem, err = fs.Sub(web.TT, "tt/origem"); err != nil {
			m.errIni = err
			return
		}
		if m.ponte, err = fs.Sub(web.TT, "tt/ponte"); err != nil {
			m.errIni = err
			return
		}
		b, err := fs.ReadFile(m.origem, "agent/prompts.json")
		if err == nil {
			m.prompts, err = temporalidade.LerPrompts(b)
		}
		if err == nil && (m.prompts.CHAT == "" || m.prompts.PESQUISA == "") {
			err = errors.New("prompts do assistente vazios")
		}
		if err == nil {
			// A árvore fica na raiz (formato atual do repositório da tabela) ou em data/ (formato em camadas).
			arv, e := fs.ReadFile(m.origem, "arvore_temporalidade.json")
			if e != nil {
				arv, e = fs.ReadFile(m.origem, "data/arvore_temporalidade.json")
			}
			if e == nil {
				m.tabela, e = temporalidade.CarregarTabela(arv)
			}
			err = e
		}
		m.errIni = err
		m.arquivos = map[string]*ttArquivo{}
	})
	return m.errIni
}

// arquivo carrega (uma vez) o arquivo, calcula ETag e versão gzip. index.html recebe a ponte do SCOACI.
func (m *moduloTT) arquivo(nome string) (*ttArquivo, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if a, ok := m.arquivos[nome]; ok {
		return a, nil
	}
	var dados []byte
	var err error
	if p, ok := strings.CutPrefix(nome, "_scoaci/"); ok {
		dados, err = fs.ReadFile(m.ponte, p)
	} else {
		dados, err = fs.ReadFile(m.origem, nome)
	}
	if err != nil {
		return nil, err
	}
	if nome == "index.html" {
		dados = m.versionarReferencias(injetarPonteTT(dados))
	}
	soma := sha256.Sum256(dados)
	a := &ttArquivo{dados: dados, etag: `"` + hex.EncodeToString(soma[:8]) + `"`, tipo: mime.TypeByExtension(path.Ext(nome))}
	if a.tipo == "" {
		a.tipo = "application/octet-stream"
	}
	if len(dados) > 1024 {
		var buf bytes.Buffer
		zw, _ := gzip.NewWriterLevel(&buf, gzip.BestCompression)
		_, _ = zw.Write(dados)
		_ = zw.Close()
		if buf.Len() < len(dados) {
			a.gz = buf.Bytes()
		}
	}
	m.arquivos[nome] = a
	return a, nil
}

var reRefLocalTT = regexp.MustCompile(`(src|href)="([A-Za-z0-9_][A-Za-z0-9_./-]*\.(?:js|css))"`)

// versionarReferencias acrescenta ?v=<hash do arquivo> aos scripts e estilos locais da página. Assim um deploy
// novo nunca roda com a ponte ou os scripts antigos guardados no cache do navegador.
func (m *moduloTT) versionarReferencias(html []byte) []byte {
	return reRefLocalTT.ReplaceAllFunc(html, func(ref []byte) []byte {
		sm := reRefLocalTT.FindSubmatch(ref)
		nome := string(sm[2])
		var b []byte
		var err error
		if p, ok := strings.CutPrefix(nome, "_scoaci/"); ok {
			b, err = fs.ReadFile(m.ponte, p)
		} else {
			b, err = fs.ReadFile(m.origem, nome)
		}
		if err != nil {
			return ref
		}
		soma := sha256.Sum256(b)
		return []byte(string(sm[1]) + `="` + nome + "?v=" + hex.EncodeToString(soma[:4]) + `"`)
	})
}

// injetarPonteTT põe a ponte (tema antes da pintura + estilo da marca) no <head> da página da tabela.
func injetarPonteTT(html []byte) []byte {
	cabeca := `<script src="_scoaci/scoaci.js"></script>
    <link rel="stylesheet" href="https://fonts.googleapis.com/css2?family=IBM+Plex+Sans:wght@400;500;600;700&display=swap">
    <link rel="stylesheet" href="_scoaci/scoaci.css">
</head>`
	s := strings.Replace(string(html), "</head>", cabeca, 1)
	s = strings.Replace(s, "<title>", "<title>SCOACI · ", 1)
	return []byte(s)
}

func (a *App) registrarTemporalidade(mux *http.ServeMux) {
	mux.HandleFunc("GET /app/temporalidade", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, ttPrefixo, http.StatusMovedPermanently)
	})
	mux.HandleFunc("GET "+ttPrefixo+"agente", a.ttAgenteEstado)
	mux.HandleFunc("POST "+ttPrefixo+"agente", a.ttAgente)
	mux.HandleFunc("POST "+ttPrefixo+"feedback", a.ttFeedback)
	mux.HandleFunc("GET "+ttPrefixo+"{arquivo...}", a.ttArquivo)
}

func (a *App) sessaoDoCookie(r *http.Request) *acesso.Sessao {
	ck, err := r.Cookie(NomeCookie)
	if err != nil || ck.Value == "" {
		return nil
	}
	s, err := acesso.ValidarSessao(r.Context(), a.DB, ck.Value)
	if err != nil || (s != nil && s.TrocaSenha) { // sessão restrita à troca de senha não usa o módulo
		return nil
	}
	return s
}

func (a *App) ttArquivo(w http.ResponseWriter, r *http.Request) {
	nome := r.PathValue("arquivo")
	if nome == "" {
		nome = "index.html"
	}
	if !fs.ValidPath(nome) || strings.HasPrefix(nome, ".") || strings.HasSuffix(nome, ".txt") || nome == "agent/prompts.json" {
		http.NotFound(w, r)
		return
	}
	if err := a.tt.iniciar(); err != nil {
		slog.ErrorContext(r.Context(), "temporalidade: conteúdo embutido inválido", "erro", err.Error())
		http.Error(w, "Tabela de Temporalidade indisponível.", http.StatusServiceUnavailable)
		return
	}
	if nome == "index.html" {
		// A página exige sessão de verdade; os arquivos de apoio só o cookie (o conteúdo da tabela é público
		// e isso poupa o banco a cada script/JSON).
		w.Header().Set("Cache-Control", "no-store")
		if a.sessaoDoCookie(r) == nil {
			http.Redirect(w, r, "/", http.StatusFound)
			return
		}
	} else if ck, err := r.Cookie(NomeCookie); err != nil || ck.Value == "" {
		http.Error(w, "Sessão necessária.", http.StatusUnauthorized)
		return
	}
	arq, err := a.tt.arquivo(nome)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	h := w.Header()
	if nome != "index.html" {
		// Sempre revalida pelo ETag: sem mudança a resposta é um 304 pequeno; com deploy novo chega o arquivo novo
		// (os JSONs são pedidos pelo app.js sem versão no endereço, então cache "cego" deixaria dados velhos).
		h.Set("Cache-Control", "private, no-cache")
	}
	if nome == "index.html" {
		h.Set("Content-Security-Policy", cspTT)
	}
	h.Set("ETag", arq.etag)
	h.Set("Content-Type", arq.tipo)
	h.Add("Vary", "Accept-Encoding")
	if inm := r.Header.Get("If-None-Match"); inm != "" && strings.Contains(inm, arq.etag) {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	corpo := arq.dados
	if arq.gz != nil && strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
		h.Set("Content-Encoding", "gzip")
		corpo = arq.gz
	}
	http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(corpo))
}

func (a *App) ttAgenteEstado(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if a.sessaoDoCookie(r) == nil {
		httpx.EscreverJSON(w, http.StatusUnauthorized, map[string]any{"ativo": false, "erro": "Entre no SCOACI para usar o assistente."})
		return
	}
	httpx.EscreverJSON(w, http.StatusOK, map[string]any{"ativo": a.llmAtivo() && a.tt.iniciar() == nil})
}

// mesmaOrigem: o assistente só aceita chamadas da própria página (Origin igual ao host) e com corpo JSON,
// o que um formulário de outro site não consegue montar sem CORS.
func mesmaOrigem(r *http.Request) bool {
	if !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
		return false
	}
	if sfs := r.Header.Get("Sec-Fetch-Site"); sfs != "" && sfs != "same-origin" {
		return false
	}
	o := r.Header.Get("Origin")
	if o == "" {
		return true
	}
	u, err := url.Parse(o)
	return err == nil && u.Host == r.Host
}

func (a *App) ttAgente(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	erro := func(st int, msg string) { httpx.EscreverJSON(w, st, map[string]string{"erro": msg}) }
	if !mesmaOrigem(r) {
		erro(http.StatusForbidden, "Origem não permitida.")
		return
	}
	s := a.sessaoDoCookie(r)
	if s == nil {
		erro(http.StatusUnauthorized, "Sua sessão terminou. Entre de novo no SCOACI para usar o assistente.")
		return
	}
	if !a.llmAtivo() {
		erro(http.StatusServiceUnavailable, "O assistente ainda não foi configurado (falta a chave da API).")
		return
	}
	if err := a.tt.iniciar(); err != nil {
		erro(http.StatusServiceUnavailable, "O assistente está indisponível.")
		return
	}
	if !a.ttLimite.Permitir(s.UsuarioID) {
		erro(http.StatusTooManyRequests, "Limite de perguntas por hora atingido. A pesquisa da tabela continua funcionando.")
		return
	}
	var p temporalidade.Pedido
	if err := json.NewDecoder(io.LimitReader(r.Body, 40<<10)).Decode(&p); err != nil {
		erro(http.StatusBadRequest, "Pedido inválido.")
		return
	}
	msgs, comoJSON, ok := temporalidade.Montar(p, a.tt.prompts)
	if !ok {
		erro(http.StatusBadRequest, "Pedido inválido.")
		return
	}
	// Memória: casos aprovados parecidos com a pergunta entram como exemplos (só no chat).
	usados := []map[string]any{}
	if !comoJSON {
		lemb, err := temporalidade.Lembrar(r.Context(), a.DB, a.tt.tabela, temporalidade.PerguntaDoPedido(p), temporalidade.MaxLembrados)
		if err != nil {
			slog.WarnContext(r.Context(), "temporalidade: memória indisponível", "erro", err.Error())
		}
		msgs = temporalidade.AnexarMemoria(msgs, lemb, a.tt.tabela)
		for _, l := range lemb {
			usados = append(usados, map[string]any{"id": l.ID, "cod": l.CodFinal(), "tipologia": l.TipologiaFinal(), "correcao": l.Resultado == "errado"})
		}
	}
	// Só metadados no log: a pergunta pode conter dados pessoais (LGPD).
	slog.InfoContext(r.Context(), "temporalidade: assistente", "usuario", s.UsuarioID, "modo", map[bool]string{true: "pesquisa", false: "chat"}[comoJSON], "casos", len(usados))
	// A cadeia (Gemini → Groq) já confere o JSON do modo pesquisa e passa ao próximo se vier quebrado.
	txt, modelo, err := a.LLM.Completar(r.Context(), msgs, comoJSON)
	if err == nil && comoJSON {
		var obj map[string]any
		if json.Unmarshal([]byte(txt), &obj) != nil || obj == nil {
			err = &llm.ErroProvedor{Status: 502, Motivo: "JSON inválido"}
		} else {
			httpx.EscreverJSON(w, http.StatusOK, map[string]any{"json": obj, "modelo": modelo})
			return
		}
	}
	if err == nil {
		httpx.EscreverJSON(w, http.StatusOK, map[string]any{"texto": txt, "modelo": modelo, "casos": usados})
		return
	}
	var ep *llm.ErroProvedor
	if errors.As(err, &ep) && ep.Status == http.StatusTooManyRequests {
		erro(http.StatusTooManyRequests, "O limite diário gratuito do assistente acabou. Tente mais tarde; a pesquisa da tabela continua funcionando.")
		return
	}
	slog.WarnContext(r.Context(), "temporalidade: falha no provedor", "erro", err.Error())
	erro(http.StatusBadGateway, "O assistente não respondeu agora. Tente de novo em instantes.")
}

// llmAtivo: há assistente configurado com alguma chave (nil-safe: a interface pode estar vazia nos testes).
func (a *App) llmAtivo() bool { return a.LLM != nil && a.LLM.Ativo() }

// ConfigurarTemporalidade define o limite de perguntas ao assistente por usuário por hora (0 = padrão 30).
func (a *App) ConfigurarTemporalidade(limiteHora int) {
	if limiteHora <= 0 {
		limiteHora = 30
	}
	a.ttLimite.Max = limiteHora
}

// ttFeedback: Certo/Errado numa resposta do assistente. Não chama a IA; aplica as regras de discernimento
// (temporalidade.Registrar) e grava como PENDENTE para o arquivista.
func (a *App) ttFeedback(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	erro := func(st int, msg string) { httpx.EscreverJSON(w, st, map[string]string{"erro": msg}) }
	if !mesmaOrigem(r) {
		erro(http.StatusForbidden, "Origem não permitida.")
		return
	}
	s := a.sessaoDoCookie(r)
	if s == nil {
		erro(http.StatusUnauthorized, "Sua sessão terminou. Entre de novo no SCOACI.")
		return
	}
	if err := a.tt.iniciar(); err != nil {
		erro(http.StatusServiceUnavailable, "A tabela está indisponível.")
		return
	}
	var f temporalidade.Feedback
	if err := json.NewDecoder(io.LimitReader(r.Body, 16<<10)).Decode(&f); err != nil {
		erro(http.StatusBadRequest, "Pedido inválido.")
		return
	}
	reg, err := temporalidade.Registrar(r.Context(), a.DB, a.tt.tabela, f, s.UsuarioID)
	if err != nil {
		if e := erros.Como(err); e != nil && e.Codigo != erros.Interno {
			st := http.StatusBadRequest
			if e.Codigo == erros.LimiteExcedido {
				st = http.StatusTooManyRequests
			}
			erro(st, e.Mensagem)
			return
		}
		slog.ErrorContext(r.Context(), "temporalidade: feedback", "erro", err.Error())
		erro(http.StatusInternalServerError, "Não foi possível registrar agora.")
		return
	}
	if reg.Acao == "pendente" {
		a.auditar(r.Context(), s.Nome, "TT_CASO_MARCADO", fmt.Sprintf("Caso #%d (%s) enviado para validação.", reg.ID, f.Resultado))
	}
	httpx.EscreverJSON(w, http.StatusOK, reg)
}

// ------------------------------------------------------------- revisão do arquivista (RPC)

// podeValidarTT: quem revisa a memória do assistente (arquivista): ADM ou Supervisor (peso 2+).
func podeValidarTT(s *rpc.Sessao) bool { return s != nil && (s.Admin || s.Peso >= 2) }

func (a *App) registrarTTCasos(api *rpc.Servidor) {
	api.RegistrarRota("tt.casosListar", rpc.Rota{Fn: a.ttCasosListar})
	api.RegistrarRota("tt.casoAprovar", rpc.Rota{Fn: a.ttCasoAprovar})
	api.RegistrarRota("tt.casoRejeitar", rpc.Rota{Fn: a.ttCasoRejeitar})
}

func (a *App) exigirArquivista(c *rpc.Chamada) error {
	if !podeValidarTT(c.Sessao) {
		return erros.Novo(erros.SemPermissao, "Só o arquivista (Supervisor ou ADM) revisa os casos do assistente.")
	}
	if err := a.tt.iniciar(); err != nil {
		return erros.Novo(erros.RegraNegocio, "A tabela está indisponível.")
	}
	return nil
}

func (a *App) ttCasosListar(c *rpc.Chamada) (rpc.Resultado, error) {
	if err := a.exigirArquivista(c); err != nil {
		return rpc.Resultado{}, err
	}
	var d struct {
		Filtro string `json:"filtro"`
	}
	if err := c.Decodificar(&d); err != nil {
		return rpc.Resultado{}, err
	}
	if d.Filtro == "" {
		d.Filtro = "pendente"
	}
	casos, err := temporalidade.Listar(c.Ctx(), a.DB, d.Filtro, 300)
	if err != nil {
		return rpc.Resultado{}, err
	}
	cont, err := temporalidade.Contagens(c.Ctx(), a.DB)
	if err != nil {
		return rpc.Resultado{}, err
	}
	return rpc.Resultado{Dados: view.TTCasos(casos, cont)}, nil
}

func (a *App) ttCasoAprovar(c *rpc.Chamada) (rpc.Resultado, error) {
	if err := a.exigirArquivista(c); err != nil {
		return rpc.Resultado{}, err
	}
	var d struct {
		ID any `json:"id"`
		temporalidade.Ajuste
	}
	if err := c.Decodificar(&d); err != nil {
		return rpc.Resultado{}, err
	}
	caso, err := temporalidade.Aprovar(c.Ctx(), a.DB, a.tt.tabela, idDe(d.ID), c.Sessao.UsuarioID, d.Ajuste)
	if err != nil {
		return rpc.Resultado{}, err
	}
	a.auditar(c.Ctx(), c.Sessao.Nome, "TT_CASO_APROVADO", fmt.Sprintf("Caso #%d aprovado: %s (%s).", caso.ID, caso.CodFinal(), caso.Resultado))
	return rpc.Resultado{Dados: view.TTCaso(caso), Mensagem: "Caso aprovado: o assistente passa a usá-lo."}, nil
}

func (a *App) ttCasoRejeitar(c *rpc.Chamada) (rpc.Resultado, error) {
	if err := a.exigirArquivista(c); err != nil {
		return rpc.Resultado{}, err
	}
	var d struct {
		ID any `json:"id"`
	}
	if err := c.Decodificar(&d); err != nil {
		return rpc.Resultado{}, err
	}
	caso, err := temporalidade.Rejeitar(c.Ctx(), a.DB, idDe(d.ID), c.Sessao.UsuarioID)
	if err != nil {
		return rpc.Resultado{}, err
	}
	a.auditar(c.Ctx(), c.Sessao.Nome, "TT_CASO_REJEITADO", fmt.Sprintf("Caso #%d rejeitado.", caso.ID))
	return rpc.Resultado{Dados: view.TTCaso(caso), Mensagem: "Caso rejeitado."}, nil
}
