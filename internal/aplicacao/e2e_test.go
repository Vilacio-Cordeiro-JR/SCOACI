package aplicacao_test

// Testes PONTA A PONTA (camada Controller + View + Model + banco real) e de SEGURANÇA,
// usando exatamente a mesma montagem de produção (aplicacao.Handler).

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"scoaci/internal/aplicacao"
	"scoaci/internal/config"
	"scoaci/internal/controller"
	"scoaci/internal/model/acesso"
	"scoaci/internal/testsupport"
)

const respostaCaptcha = "TESTE"

type ambiente struct {
	t   *testing.T
	srv *httptest.Server
	app *controller.App
	// trocadas: senha nova de quem passou pela troca obrigatória nos testes (nome -> senha atual).
	trocadas   map[string]string
	trocadasDe map[string]string // nome -> senha original usada pelo teste
}

type envelope struct {
	OK      bool            `json:"ok"`
	Code    string          `json:"code"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data"`
}

func novoAmbiente(t *testing.T) *ambiente {
	t.Helper()
	db := testsupport.Banco(t)
	if err := acesso.GarantirAdminPadrao(context.Background(), db); err != nil {
		t.Fatal(err)
	}
	cfg := config.Config{Ambiente: config.Desenvolvimento, SegredoApp: bytes.Repeat([]byte("s"), 32), CaptchaProvedor: "local",
		CaptchaRespostaTeste: respostaCaptcha, CronSegredo: "cron-segredo-de-teste-123456", WebhookSegredo: "wh-segredo", NtfyURL: "http://127.0.0.1:1"}
	app, err := aplicacao.Construir(cfg, db)
	if err != nil {
		t.Fatal(err)
	}
	app.PaginaApp = func() ([]byte, error) { return []byte("<html><body>APP PROTEGIDO</body></html>"), nil }
	srv := httptest.NewServer(aplicacao.Handler(cfg, app))
	t.Cleanup(srv.Close)
	return &ambiente{t: t, srv: srv, app: app, trocadas: map[string]string{}, trocadasDe: map[string]string{}}
}

// cliente simula um navegador (cookies) que já passou ou não pelo captcha.
type cliente struct {
	a      *ambiente
	http   *http.Client
	portao string
	token  string
}

func (a *ambiente) cliente() *cliente {
	jar, _ := cookiejar.New(nil)
	return &cliente{a: a, http: &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}

func (c *cliente) req(metodo, caminho string, corpo any, cab map[string]string) (*http.Response, []byte) {
	c.a.t.Helper()
	var r io.Reader
	if corpo != nil {
		b, _ := json.Marshal(corpo)
		r = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(metodo, c.a.srv.URL+caminho, r)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Requested-With", "scoaci")
	if c.portao != "" {
		req.Header.Set("X-Scoaci-Portao", c.portao)
	}
	for k, v := range cab {
		if v == "" {
			req.Header.Del(k)
		} else {
			req.Header.Set(k, v)
		}
	}
	resp, err := c.http.Do(req)
	if err != nil {
		c.a.t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp, b
}

func (c *cliente) rpc(funcao string, args ...any) envelope {
	c.a.t.Helper()
	_, b := c.req("POST", "/api/rpc/"+funcao, map[string]any{"args": args}, nil)
	var e envelope
	if err := json.Unmarshal(b, &e); err != nil {
		c.a.t.Fatalf("%s: resposta não é envelope: %s", funcao, b)
	}
	return e
}

func (c *cliente) api(rota string, dados any) envelope { return c.rpc("api", c.token, rota, dados) }

func (c *cliente) passarCaptcha() {
	c.a.t.Helper()
	_, b := c.req("GET", "/api/portao/desafio", nil, nil)
	var d struct{ Data struct{ ID, Svg string } }
	_ = json.Unmarshal(b, &d)
	if !strings.HasPrefix(d.Data.Svg, "<svg") {
		c.a.t.Fatalf("desafio sem imagem: %s", b)
	}
	_, b = c.req("POST", "/api/portao/verificar", map[string]string{"id": d.Data.ID, "resposta": strings.ToLower(respostaCaptcha)}, nil)
	var v struct {
		OK   bool
		Data struct{ Portao string }
	}
	_ = json.Unmarshal(b, &v)
	if !v.OK {
		c.a.t.Fatalf("captcha: %s", b)
	}
	c.portao = v.Data.Portao
}

func (c *cliente) entrar(nome, senha string) {
	c.a.t.Helper()
	if c.portao == "" {
		c.passarCaptcha()
	}
	if nova, ok := c.a.trocadas[nome]; ok && senha == c.a.trocadasDe[nome] {
		senha = nova
	}
	e := c.rpc("login", nome, senha, false)
	if !e.OK {
		c.a.t.Fatalf("login %s: %+v", nome, e)
	}
	var d struct {
		Token       string
		TrocarSenha bool
	}
	_ = json.Unmarshal(e.Data, &d)
	c.token = d.Token
	// Senha inicial ou definida pelo ADM: a sessão só libera a troca (auditoria S2). Os testes trocam e
	// seguem; um novo "entrar" com a senha antiga usa a nova, de forma transparente.
	if d.TrocarSenha {
		nova := "Nova-" + senha + "-2026"
		if r := c.api("conta.trocarSenha", map[string]any{"atual": senha, "nova": nova}); !r.OK {
			c.a.t.Fatalf("troca obrigatória de %s: %+v", nome, r)
		}
		if _, ja := c.a.trocadasDe[nome]; !ja {
			c.a.trocadasDe[nome] = senha
		}
		c.a.trocadas[nome] = nova
	}
}

func dados[T any](t *testing.T, e envelope) T {
	t.Helper()
	if !e.OK {
		t.Fatalf("esperava ok: %+v", e)
	}
	var v T
	if err := json.Unmarshal(e.Data, &v); err != nil {
		t.Fatalf("data: %v %s", err, e.Data)
	}
	return v
}

// ================================================================ PARIDADE COM O GAS

// Tabela de rotas do Code.js (rotas_) — todas precisam existir, com o mesmo perfil.
var rotasGAS = map[string]bool{ // true = só ADM
	"dashboard.carregar": false, "rearquivo.listar": false, "rearquivo.salvar": false, "rearquivo.excluir": true,
	"desarquivo.listar": false, "desarquivo.salvar": false, "desarquivo.excluir": true,
	"pendencias.cadastrar": false, "pendencias.importarTxt": false, "pendencias.confirmar": false, "pendencias.editar": false,
	"perdidos.registrar": false, "perdidos.listar": false, "perdidos.detalhe": false, "perdidos.verificar": false, "perdidos.criar": false,
	"perdidos.editar": false, "perdidos.addCaixa": false, "perdidos.removerCaixa": false, "perdidos.excluir": true,
	"os.listar": false, "os.criar": false, "os.editar": false, "os.atender": false, "os.recusar": false, "os.agendar": false, "os.concluir": false, "os.excluir": true,
	"recorrentes.listar": true, "recorrentes.salvar": true, "recorrentes.alternar": true, "recorrentes.excluir": true,
	"recorrentes.abrirAgora": true, "recorrentes.instalarGatilho": true, "recorrentes.statusGatilho": true,
	"cargos.listar": false, "cargos.salvar": true, "cargos.excluir": true,
	"notificacoes.sincronizar": false, "notificacoes.marcarLidas": false, "notificacoes.pushInfo": false, "notificacoes.pushConfigurar": false, "notificacoes.pushTeste": false,
	"presenca.atualizar": false, "usuarios.listar": true, "usuarios.salvar": true, "usuarios.excluir": true,
}

func TestParidadeDeRotasComOGAS(t *testing.T) {
	a := novoAmbiente(t)
	api := aplicacao.Rotas(a.app)
	for rota, soAdm := range rotasGAS {
		if !slices.Contains(api.Rotas(), rota) {
			t.Errorf("rota do GAS ausente: %s", rota)
		} else if api.SoAdmin(rota) != soAdm {
			t.Errorf("perfil diferente do GAS em %s (ADM=%v)", rota, soAdm)
		}
	}
	for _, f := range []string{"login", "sessaoAtual", "logout", "listarNomesLogin"} {
		if !slices.Contains(api.Publicas(), f) {
			t.Errorf("função pública ausente: %s", f)
		}
	}
}

// ================================================================ JORNADA COMPLETA (todas as fases)

func TestJornadaCompleta(t *testing.T) {
	a := novoAmbiente(t)
	adm := a.cliente()
	adm.entrar("Administrador", "1234")

	// F1: usuários e cargos
	dados[[]map[string]any](t, adm.api("cargos.salvar", map[string]any{"nome": "Digitalizador", "peso": 2}))
	us := dados[[]map[string]any](t, adm.api("usuarios.salvar", map[string]any{"nome": "Ana", "cargo": "Operador", "senha": "Ana-Senha-123"}))
	if len(us) != 2 {
		t.Fatalf("usuários: %v", us)
	}
	ana := a.cliente()
	ana.entrar("Ana", "Ana-Senha-123")

	// F2: pendências + dashboard (formato idêntico ao GAS)
	e := ana.api("pendencias.cadastrar", map[string]any{"tipo": "desarquivo", "processos": []map[string]any{{"numeroProcesso": "0777", "anoProcesso": 2025}, {"numeroProcesso": "777", "anoProcesso": "2025"}}})
	if !e.OK || !strings.Contains(e.Message, "1 processo(s) adicionado(s)") || !strings.Contains(e.Message, "1 já constava") {
		t.Fatalf("cadastro: %+v", e)
	}
	dash := dados[map[string]any](t, e)
	pet := dash["peticoes"].([]any)[0].(map[string]any)
	if pet["numeroProcesso"] != "777" || pet["pedidoVezes"].(float64) != 2 || pet["solicitante"] != "Ana" {
		t.Fatalf("item da fila: %v", pet)
	}
	for _, k := range []string{"totalRearquivados", "totalDesarquivados", "totalPendentes", "grafico", "graficoDesarquivados", "pendentes", "peticoes", "perdidos", "graficoPerdidos", "os"} {
		if _, ok := dash[k]; !ok {
			t.Errorf("dashboard sem %s", k)
		}
	}
	e = ana.api("pendencias.importarTxt", map[string]any{"tipo": "rearquivo", "conteudoTxt": "Processo  Ano  Local\n100  2024  Caixa: 5\n"})
	dash = dados[map[string]any](t, e)
	pid := dash["pendentes"].([]any)[0].(map[string]any)["id"]
	dados[map[string]any](t, ana.api("pendencias.confirmar", map[string]any{"id": pid, "tipo": "rearquivo"}))
	conc := dados[map[string]any](t, ana.api("rearquivo.listar", nil))
	if conc["total"].(float64) != 1 || conc["limite"].(float64) != 500 {
		t.Fatalf("concluídos: %v", conc)
	}

	// F3: perdido a partir da fila de desarquivo, com POPs
	det := dados[map[string]any](t, ana.api("perdidos.registrar", map[string]any{"id": pet["id"], "caixa": "1234", "raio": "2"}))
	_ = det
	lista := dados[[]map[string]any](t, ana.api("perdidos.listar", nil))
	if len(lista) != 1 || lista[0]["status"] != "Em Pesquisa" {
		t.Fatalf("perdidos: %v", lista)
	}
	d := dados[map[string]any](t, ana.api("perdidos.detalhe", map[string]any{"id": lista[0]["id"]}))
	etapas := d["etapas"].([]any)
	if len(etapas) != 4 || etapas[0].(map[string]any)["titulo"] != "POP 1 — Caixas vizinhas (incremento/decremento)" {
		t.Fatalf("etapas: %v", etapas)
	}
	e = ana.api("perdidos.verificar", map[string]any{"id": lista[0]["id"], "caixa": 1235, "encontrado": true})
	if !e.OK || e.Message != "Processo encontrado na caixa 1235!" {
		t.Fatalf("verificar: %+v", e)
	}
	if adm.api("perdidos.excluir", map[string]any{"id": lista[0]["id"]}).Code != "OK" {
		t.Fatal("ADM exclui perdido")
	}

	// F4: OS direcionada + fila
	l := dados[[]map[string]any](t, ana.api("os.criar", map[string]any{"classeServico": "Higienização", "descricao": "Caixas 1-10", "prioridade": "4", "destinos": []string{"Supervisor"}}))
	if l[0]["status"] != "Pendente" || l[0]["podeAgir"] != false || l[0]["posicaoFila"].(float64) != 1 {
		t.Fatalf("OS: %v", l[0])
	}
	if e := ana.api("os.atender", map[string]any{"id": l[0]["id"]}); e.Code != "SEM_PERMISSAO" {
		t.Fatalf("Operador não atende OS do Supervisor: %+v", e)
	}
	l = dados[[]map[string]any](t, adm.api("os.atender", map[string]any{"id": l[0]["id"]}))
	if l[0]["status"] != "Em Andamento" || l[0]["atendidoPor"] != "Administrador" {
		t.Fatalf("atender: %v", l[0])
	}
	l = dados[[]map[string]any](t, adm.api("os.concluir", map[string]any{"id": l[0]["id"]}))
	if l[0]["status"] != "Concluída" || len(l[0]["historico"].([]any)) != 3 {
		t.Fatalf("concluir: %v", l[0])
	}
	rec := dados[[]map[string]any](t, adm.api("recorrentes.salvar", map[string]any{"nome": "Ronda", "classeServico": "Vistoria", "descricao": "Ronda diária", "prioridade": 2, "horarios": []string{"08:00"}, "dias": []int{1, 2, 3, 4, 5}}))
	dados[[]map[string]any](t, adm.api("recorrentes.abrirAgora", map[string]any{"id": rec[0]["id"]}))

	// F5: sino recebe eventos de outros usuários
	s := dados[map[string]any](t, adm.api("notificacoes.sincronizar", nil))
	if len(s["pendentes"].([]any)) == 0 {
		t.Fatal("o ADM deveria ter avisos das ações da Ana")
	}
	n0 := s["pendentes"].([]any)[0].(map[string]any)
	if !strings.HasPrefix(n0["id"].(string), "NT_") {
		t.Fatalf("id de notificação no formato do GAS: %v", n0["id"])
	}
	s = dados[map[string]any](t, adm.api("notificacoes.marcarLidas", map[string]any{"todas": true}))
	if len(s["pendentes"].([]any)) != 0 {
		t.Fatal("marcar todas")
	}
	if p := dados[map[string]any](t, ana.api("presenca.atualizar", map[string]any{"status": "online"})); p["status"] != "online" {
		t.Fatal(p)
	}

	// auditoria registrou a jornada
	var n int
	_ = a.app.DB.QueryRow(`SELECT count(*) FROM auditoria`).Scan(&n)
	if n < 10 {
		t.Fatalf("auditoria: %d registros", n)
	}

	// logout encerra a sessão
	ana.rpc("logout", ana.token)
	if e := ana.api("dashboard.carregar", nil); e.Code != "SESSAO_EXPIRADA" {
		t.Fatalf("após logout: %+v", e)
	}
}

// ================================================================ SEGURANÇA

func TestSegurancaCaptchaAntesDoLogin(t *testing.T) {
	a := novoAmbiente(t)
	c := a.cliente()
	if e := c.rpc("listarNomesLogin"); e.Code != "PORTAO_OBRIGATORIO" {
		t.Fatalf("lista de usuários sem captcha: %+v", e)
	}
	if e := c.rpc("login", "Administrador", "1234", false); e.Code != "PORTAO_OBRIGATORIO" {
		t.Fatalf("login sem captcha: %+v", e)
	}
	c.portao = "forjado.token"
	if e := c.rpc("login", "Administrador", "1234", false); e.Code != "PORTAO_OBRIGATORIO" {
		t.Fatal("portão forjado aceito")
	}
	_, b := c.req("GET", "/api/portao/desafio", nil, nil)
	var d struct{ Data struct{ ID string } }
	_ = json.Unmarshal(b, &d)
	_, b = c.req("POST", "/api/portao/verificar", map[string]string{"id": d.Data.ID, "resposta": "errada"}, nil)
	if !strings.Contains(string(b), `"ok":false`) {
		t.Fatal("captcha errado aceito")
	}
	c.portao = ""
	c.passarCaptcha()
	if e := c.rpc("listarNomesLogin"); !e.OK {
		t.Fatal("após o captcha a lista é liberada")
	}
}

func TestSegurancaViewsSoComSessao(t *testing.T) {
	a := novoAmbiente(t)
	c := a.cliente()
	resp, _ := c.req("GET", "/app", nil, nil)
	if resp.StatusCode != http.StatusFound || resp.Header.Get("Location") != "/" {
		t.Fatalf("/app sem sessão deve redirecionar: %d %s", resp.StatusCode, resp.Header.Get("Location"))
	}
	c.http.Jar.SetCookies(mustURL(a.srv.URL), []*http.Cookie{{Name: controller.NomeCookie, Value: strings.Repeat("a", 64)}})
	if resp, _ := c.req("GET", "/app", nil, nil); resp.StatusCode != http.StatusFound {
		t.Fatal("cookie forjado não pode abrir as telas")
	}
	c.entrar("Administrador", "1234")
	resp, b := c.req("GET", "/app", nil, nil)
	if resp.StatusCode != 200 || !strings.Contains(string(b), "APP PROTEGIDO") || resp.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("/app com sessão: %d %s", resp.StatusCode, resp.Header.Get("Cache-Control"))
	}
	if !strings.Contains(resp.Header.Get("Content-Security-Policy"), "frame-ancestors 'self'") {
		t.Fatal("CSP ausente na página")
	}
	c.rpc("logout", c.token)
	if resp, _ := c.req("GET", "/app", nil, nil); resp.StatusCode != http.StatusFound {
		t.Fatal("após logout /app deve fechar")
	}
}

func TestSegurancaCookieDeSessao(t *testing.T) {
	a := novoAmbiente(t)
	a.app.CookieSeguro = true
	c := a.cliente()
	c.passarCaptcha()
	b, _ := json.Marshal(map[string]any{"args": []any{"Administrador", "1234", false}})
	req, _ := http.NewRequest("POST", a.srv.URL+"/api/rpc/login", bytes.NewReader(b))
	req.Header.Set("X-Requested-With", "scoaci")
	req.Header.Set("X-Scoaci-Portao", c.portao)
	resp, _ := http.DefaultClient.Do(req)
	resp.Body.Close()
	ck := resp.Header.Get("Set-Cookie")
	for _, f := range []string{"__session=", "HttpOnly", "Secure", "SameSite=Strict", "Path=/"} {
		if !strings.Contains(ck, f) {
			t.Errorf("cookie sem %s: %s", f, ck)
		}
	}
}

func TestSegurancaCSRF(t *testing.T) {
	a := novoAmbiente(t)
	c := a.cliente()
	c.entrar("Administrador", "1234")
	resp, _ := c.req("POST", "/api/rpc/api", map[string]any{"args": []any{c.token, "usuarios.salvar", map[string]any{"nome": "Hacker", "cargo": "ADM", "senha": "1234"}}},
		map[string]string{"X-Requested-With": ""})
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("POST sem X-Requested-With deve ser bloqueado (CSRF): %d", resp.StatusCode)
	}
}

// Auditoria S2: a senha inicial só libera a troca de senha; nada mais funciona até trocar.
func TestSegurancaTrocaDeSenhaObrigatoria(t *testing.T) {
	a := novoAmbiente(t)
	c := a.cliente()
	c.passarCaptcha()
	e := c.rpc("login", "Administrador", "1234", false)
	var d struct {
		Token       string
		TrocarSenha bool
		Dashboard   any
	}
	_ = json.Unmarshal(e.Data, &d)
	if !e.OK || !d.TrocarSenha || d.Dashboard != nil {
		t.Fatalf("login com a senha padrão deve exigir a troca (sem dados do sistema): %+v %+v", e, d)
	}
	c.token = d.Token
	if r := c.api("dashboard.carregar", map[string]any{}); r.Code != "TROCA_SENHA" {
		t.Fatalf("rota comum antes da troca: %s", r.Code)
	}
	if r := c.rpc("sessaoAtual", c.token); !r.OK || !strings.Contains(string(r.Data), `"trocarSenha":true`) {
		t.Fatalf("sessaoAtual deve avisar a troca pendente: %+v", r)
	}
	if resp, _ := c.req("GET", "/app/temporalidade/", nil, nil); resp.StatusCode == http.StatusOK {
		t.Fatal("módulo de temporalidade liberado antes da troca")
	}
	if r := c.api("conta.trocarSenha", map[string]any{"atual": "1234", "nova": "12345678"}); r.Code != "DADOS_INVALIDOS" {
		t.Fatalf("senha fraca aceita: %+v", r)
	}
	if r := c.api("conta.trocarSenha", map[string]any{"atual": "1234", "nova": "Arquivo-Corrente-9"}); !r.OK {
		t.Fatalf("troca: %+v", r)
	}
	if r := c.api("dashboard.carregar", map[string]any{}); !r.OK {
		t.Fatalf("depois da troca a sessão é liberada: %+v", r)
	}
	// ADM define a senha de outra pessoa: ela troca no primeiro login; o ADM não fica sabendo a senha final.
	if r := c.api("usuarios.salvar", map[string]any{"nome": "Bia", "cargo": "Operador", "senha": "Senha-Provisoria-1"}); !r.OK {
		t.Fatal(r)
	}
	b := a.cliente()
	b.passarCaptcha()
	if r := b.rpc("login", "Bia", "Senha-Provisoria-1", false); !r.OK || !strings.Contains(string(r.Data), `"trocarSenha":true`) {
		t.Fatalf("senha definida pelo ADM deve ser trocada: %+v", r)
	}
}

// Auditoria S9/S10: o token da sessão nunca chega ao JavaScript; o RPC se autentica pelo cookie HttpOnly.
func TestSegurancaTokenSoNoCookie(t *testing.T) {
	a := novoAmbiente(t)
	c := a.cliente()
	c.entrar("Administrador", "1234")
	if c.token != "cookie" {
		t.Fatalf("o login devolveu o token ao front: %q", c.token)
	}
	if r := c.rpc("api", "", "dashboard.carregar", map[string]any{}); !r.OK {
		t.Fatalf("RPC pelo cookie: %+v", r)
	}
	resp, _ := c.req("POST", "/api/rpc/sessaoAtual", map[string]any{"args": []any{"cookie"}}, nil)
	if len(resp.Cookies()) != 0 {
		t.Fatal("sessaoAtual não deve regravar o cookie (perderia a validade do lembrar-me)")
	}
	anon := a.cliente()
	if r := anon.rpc("api", "cookie", "dashboard.carregar", map[string]any{}); r.Code != "SESSAO_EXPIRADA" {
		t.Fatalf("marcador sem cookie: %s", r.Code)
	}
	if r := c.rpc("logout", "cookie"); !r.OK {
		t.Fatal(r)
	}
	if r := c.rpc("api", "cookie", "dashboard.carregar", map[string]any{}); r.Code != "SESSAO_EXPIRADA" {
		t.Fatalf("depois do logout: %s", r.Code)
	}
}

// Perfil esperado de TODAS as rotas registradas (true = só ADM). Rota nova sem entrada aqui reprova o teste:
// quem cria a rota precisa decidir, por escrito, quem pode chamá-la (auditoria T4).
var rotasPerfis = map[string]bool{
	"conta.trocarSenha":               false,
	"caixas.achar":                    true,
	"caixas.adicionarProcesso":        false,
	"caixas.detalhe":                  false,
	"caixas.excluir":                  true,
	"caixas.faixa":                    true,
	"caixas.listar":                   false,
	"caixas.pastaExcluir":             true,
	"caixas.pastaSalvar":              true,
	"caixas.perder":                   true,
	"caixas.salvar":                   true,
	"caixas.setorExcluir":             true,
	"caixas.setorSalvar":              true,
	"caixas.setores":                  false,
	"cargos.excluir":                  true,
	"cargos.listar":                   false,
	"cargos.salvar":                   true,
	"dashboard.carregar":              false,
	"desarquivo.excluir":              true,
	"desarquivo.listar":               false,
	"desarquivo.salvar":               false,
	"mapa.carregar":                   false,
	"mapa.salvar":                     true,
	"notificacoes.aparelhoChave":      false,
	"notificacoes.aparelhoInscrever":  false,
	"notificacoes.aparelhoRemover":    false,
	"notificacoes.aparelhoTeste":      false,
	"notificacoes.marcarLidas":        false,
	"notificacoes.pushConfigurar":     false,
	"notificacoes.pushInfo":           false,
	"notificacoes.pushTeste":          false,
	"notificacoes.sincronizar":        false,
	"notificacoes.whatsappConfigurar": false,
	"os.agendar":                      false,
	"os.atender":                      false,
	"os.comentar":                     false,
	"os.comentarios":                  false,
	"os.concluir":                     false,
	"os.criar":                        false,
	"os.editar":                       false,
	"os.excluir":                      true,
	"os.listar":                       false,
	"os.recusar":                      false,
	"pendencias.cadastrar":            false,
	"pendencias.confirmar":            false,
	"pendencias.confirmarTodos":       false,
	"pendencias.editar":               false,
	"pendencias.importarTxt":          false,
	"perdidos.addCaixa":               false,
	"perdidos.criar":                  false,
	"perdidos.detalhe":                false,
	"perdidos.editar":                 false,
	"perdidos.excluir":                true,
	"perdidos.listar":                 false,
	"perdidos.registrar":              false,
	"perdidos.removerCaixa":           false,
	"perdidos.reprocurar":             false,
	"perdidos.verificar":              false,
	"presenca.atualizar":              false,
	"rearquivo.excluir":               true,
	"rearquivo.listar":                false,
	"rearquivo.salvar":                false,
	"recorrentes.abrirAgora":          true,
	"recorrentes.alternar":            true,
	"recorrentes.excluir":             true,
	"recorrentes.instalarGatilho":     true,
	"recorrentes.listar":              true,
	"recorrentes.salvar":              true,
	"recorrentes.statusGatilho":       true,
	"tt.casoAprovar":                  false,
	"tt.casoRejeitar":                 false,
	"tt.casosListar":                  false,
	"usuarios.excluir":                true,
	"usuarios.listar":                 true,
	"usuarios.salvar":                 true,
}

func TestSegurancaPerfisEmTodasAsRotas(t *testing.T) {
	a := novoAmbiente(t)
	api := aplicacao.Rotas(a.app)
	for _, rota := range api.Rotas() {
		soAdm, declarada := rotasPerfis[rota]
		if !declarada {
			t.Errorf("rota %s sem perfil declarado em rotasPerfis", rota)
		} else if api.SoAdmin(rota) != soAdm {
			t.Errorf("rota %s: SoAdmin=%v, esperado %v", rota, api.SoAdmin(rota), soAdm)
		}
	}
	for rota := range rotasPerfis {
		if !slices.Contains(api.Rotas(), rota) {
			t.Errorf("rotasPerfis cita %s, que não está registrada", rota)
		}
	}
	adm := a.cliente()
	adm.entrar("Administrador", "1234")
	adm.api("usuarios.salvar", map[string]any{"nome": "Op", "cargo": "Operador", "senha": "Op-Senha-1234"})
	op := a.cliente()
	op.entrar("Op", "Op-Senha-1234")
	anon := a.cliente()
	// São ~200 chamadas do mesmo IP: passada a rajada do limitador (120), segue no ritmo dele (10/s).
	n := 0
	ritmo := func() {
		if n++; n > 100 {
			time.Sleep(105 * time.Millisecond)
		}
	}
	for rota, soAdm := range rotasPerfis {
		ritmo()
		if e := anon.rpc("api", "", rota, map[string]any{}); e.Code != "SESSAO_EXPIRADA" {
			t.Errorf("%s sem sessão: %s", rota, e.Code)
		}
		ritmo()
		if e := anon.rpc("api", strings.Repeat("f", 64), rota, map[string]any{}); e.Code != "SESSAO_EXPIRADA" {
			t.Errorf("%s com token falso: %s", rota, e.Code)
		}
		if soAdm {
			ritmo()
			if e := op.api(rota, map[string]any{"id": 1}); e.Code != "SEM_PERMISSAO" {
				t.Errorf("%s: Operador deveria receber SEM_PERMISSAO, veio %s", rota, e.Code)
			}
		}
	}
}

func TestSegurancaForcaBrutaEInjecao(t *testing.T) {
	a := novoAmbiente(t)
	c := a.cliente()
	c.passarCaptcha()
	for i := 0; i < 5; i++ {
		c.rpc("login", "Administrador", "errada", false)
	}
	if e := c.rpc("login", "Administrador", "1234", false); e.Code != "BLOQUEADO" {
		t.Fatalf("bloqueio por tentativas: %+v", e)
	}
	// IP forjado no X-Forwarded-For não escapa do limite (sem proxy confiável configurado)
	bloqueou := false
	for i := 0; i < 15; i++ {
		r, _ := c.req("POST", "/api/rpc/login", map[string]any{"args": []any{"x", "y", false}}, map[string]string{"X-Forwarded-For": "10.0.0." + string(rune('a'+i))})
		bloqueou = bloqueou || r.StatusCode == http.StatusTooManyRequests
	}
	if !bloqueou {
		t.Fatal("X-Forwarded-For forjado burlou o limite de requisições")
	}
}

func TestSegurancaInjecaoSQL(t *testing.T) {
	a := novoAmbiente(t)
	c := a.cliente()
	c.passarCaptcha()
	if e := c.rpc("login", "x' OR '1'='1", "' OR 1=1 --", false); e.Code != "CREDENCIAIS_INVALIDAS" {
		t.Fatalf("injeção no login: %+v", e)
	}
	adm := a.cliente()
	adm.entrar("Administrador", "1234")
	e := adm.api("perdidos.criar", map[string]any{"numeroProcesso": "1; DROP TABLE usuarios", "anoProcesso": 2024, "caixa": 1})
	if e.Code != "DADOS_INVALIDOS" {
		t.Fatalf("número com SQL: %+v", e)
	}
	var existe bool
	_ = a.app.DB.QueryRow(`SELECT to_regclass('scoaci.usuarios') IS NOT NULL`).Scan(&existe)
	if !existe {
		t.Fatal("tabela apagada!")
	}
}

func TestSegurancaErrosNaoVazamDetalhes(t *testing.T) {
	a := novoAmbiente(t)
	c := a.cliente()
	_, b := c.req("POST", "/api/rpc/api", "{malformado", nil)
	if strings.Contains(string(b), "goroutine") || strings.Contains(string(b), "pq:") || strings.Contains(strings.ToLower(string(b)), "sql") {
		t.Fatalf("vazamento: %s", b)
	}
}

func TestSegurancaCabecalhosLimiteECorpoGrande(t *testing.T) {
	a := novoAmbiente(t)
	c := a.cliente()
	resp, _ := c.req("GET", "/healthz", nil, nil)
	for _, h := range []string{"X-Content-Type-Options", "Referrer-Policy", "X-Frame-Options", "X-Request-Id"} {
		if resp.Header.Get(h) == "" {
			t.Errorf("cabeçalho ausente: %s", h)
		}
	}
	grande := map[string]any{"args": []any{strings.Repeat("x", 3<<20)}}
	if _, b := c.req("POST", "/api/rpc/listarNomesLogin", grande, nil); !strings.Contains(string(b), "DADOS_INVALIDOS") {
		t.Fatalf("corpo acima de 2 MB deve ser recusado: %.100s", b)
	}
	bloqueado := false
	for i := 0; i < 40; i++ { // captcha: 20/min por IP com rajada 10
		if r, _ := c.req("GET", "/api/portao/desafio", nil, nil); r.StatusCode == http.StatusTooManyRequests {
			bloqueado = true
			break
		}
	}
	if !bloqueado {
		t.Fatal("limite de requisições no captcha não atuou")
	}
}

func TestSegurancaWebhookECron(t *testing.T) {
	a := novoAmbiente(t)
	c := a.cliente()
	if r, _ := c.req("POST", "/api/webhooks/evolution", map[string]any{}, map[string]string{"X-Requested-With": ""}); r.StatusCode != http.StatusUnauthorized {
		t.Fatalf("webhook sem segredo: %d", r.StatusCode)
	}
	if r, _ := c.req("POST", "/api/webhooks/evolution", map[string]any{"event": "connection.update"}, map[string]string{"X-Webhook-Segredo": "wh-segredo", "X-Requested-With": ""}); r.StatusCode != http.StatusNoContent {
		t.Fatalf("webhook com segredo: %d", r.StatusCode)
	}
	if r, _ := c.req("POST", "/interno/cron/recorrentes", nil, nil); r.StatusCode != http.StatusUnauthorized {
		t.Fatalf("cron sem segredo: %d", r.StatusCode)
	}
	if r, b := c.req("POST", "/interno/cron/recorrentes", nil, map[string]string{"X-Cron-Segredo": "cron-segredo-de-teste-123456"}); r.StatusCode != 200 {
		t.Fatalf("cron: %d %s", r.StatusCode, b)
	}
	// Vercel Cron Jobs: GET + Authorization: Bearer <CRON_SECRET>.
	if r, _ := c.req("GET", "/interno/cron/limpeza", nil, map[string]string{"Authorization": "Bearer errado"}); r.StatusCode != http.StatusUnauthorized {
		t.Fatalf("cron Vercel com segredo errado: %d", r.StatusCode)
	}
	if r, b := c.req("GET", "/interno/cron/limpeza", nil, map[string]string{"Authorization": "Bearer cron-segredo-de-teste-123456"}); r.StatusCode != 200 {
		t.Fatalf("cron Vercel: %d %s", r.StatusCode, b)
	}
}

func TestPaginaPublicaEmbutida(t *testing.T) {
	a := novoAmbiente(t)
	c := a.cliente()
	r, b := c.req("GET", "/", nil, nil)
	if r.StatusCode != 200 || !strings.Contains(string(b), "<html") || r.Header.Get("Content-Security-Policy") == "" {
		t.Fatalf("página pública embutida: %d csp=%q", r.StatusCode, r.Header.Get("Content-Security-Policy"))
	}
	if r, _ := c.req("GET", "/manifest.webmanifest", nil, nil); r.StatusCode != 200 {
		t.Fatalf("manifest embutido: %d", r.StatusCode)
	}
}

func TestConfigProducaoRecusaInseguro(t *testing.T) {
	t.Setenv("AMBIENTE", "producao")
	t.Setenv("DATABASE_URL", "postgres://x@y/z")
	t.Setenv("SEGREDO_APP", "curto")
	t.Setenv("CAPTCHA_RESPOSTA_TESTE", "ABC")
	t.Setenv("CRON_SEGREDO", "fraco")
	t.Setenv("COOKIE_SEGURO", "false")
	_, err := config.Carregar()
	if err == nil {
		t.Fatal("produção com segredos fracos / captcha fixo / cookie inseguro deve falhar")
	}
	for _, trecho := range []string{"SEGREDO_APP", "CAPTCHA_RESPOSTA_TESTE", "CRON_SEGREDO", "COOKIE_SEGURO"} {
		if !strings.Contains(err.Error(), trecho) {
			t.Errorf("faltou validar %s", trecho)
		}
	}
}

func TestConfigVercelSemSegredosUsaBanco(t *testing.T) {
	t.Setenv("AMBIENTE", "")
	t.Setenv("VERCEL", "1")
	t.Setenv("VERCEL_ENV", "production")
	t.Setenv("DATABASE_URL", "postgres://x@y/z")
	t.Setenv("SEGREDO_APP", "")
	t.Setenv("CRON_SEGREDO", "")
	t.Setenv("CRON_SECRET", "")
	t.Setenv("COOKIE_SEGURO", "")
	t.Setenv("CAPTCHA_RESPOSTA_TESTE", "")
	c, err := config.Carregar()
	if err != nil {
		t.Fatal(err)
	}
	if c.Ambiente != config.Producao || !c.SegredoDoBanco || !c.CookieSeguro || c.ProxiesConfiaveis != 1 {
		t.Fatalf("padrões da Vercel errados: %+v", c)
	}
}

func mustURL(s string) *urlT { u, _ := parseURL(s); return u }

type urlT = url.URL

func parseURL(s string) (*url.URL, error) { return url.Parse(s) }
