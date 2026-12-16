package controller

import (
	"net/http"
	"strings"

	"scoaci/internal/model/acesso"
	"scoaci/internal/model/erros"
	"scoaci/internal/platform/httpx"
	"scoaci/internal/rpc"
	"scoaci/internal/view"
)

func (a *App) registrarAcesso(api *rpc.Servidor) {
	api.RegistrarPublica("login", a.login)
	api.RegistrarPublica("sessaoAtual", a.sessaoAtual)
	api.RegistrarPublica("logout", a.logout)
	api.RegistrarPublica("listarNomesLogin", a.listarNomesLogin)

	api.RegistrarRota("usuarios.listar", rpc.Rota{Fn: a.usuariosListar, SoAdmin: true})
	api.RegistrarRota("usuarios.salvar", rpc.Rota{Fn: a.usuariosSalvar, SoAdmin: true})
	api.RegistrarRota("usuarios.excluir", rpc.Rota{Fn: a.usuariosExcluir, SoAdmin: true})
	api.RegistrarRota("cargos.listar", rpc.Rota{Fn: a.cargosListar})
	api.RegistrarRota("cargos.salvar", rpc.Rota{Fn: a.cargosSalvar, SoAdmin: true})
	api.RegistrarRota("cargos.excluir", rpc.Rota{Fn: a.cargosExcluir, SoAdmin: true})
	api.RegistrarRota("presenca.atualizar", rpc.Rota{Fn: a.presenca})
	api.RegistrarRota("conta.trocarSenha", rpc.Rota{Fn: a.contaTrocarSenha, NaTrocaDeSenha: true})
}

// exigirPortao: lista de usuários e login só depois do captcha (token no cabeçalho X-Scoaci-Portao).
func (a *App) exigirPortao(c *rpc.Chamada) error {
	if a.Assinador.PortaoValido(c.R.Header.Get("X-Scoaci-Portao"), a.Agora()) {
		return nil
	}
	return erros.Novo(erros.PortaoObrigatorio, "Conclua a verificação de segurança para continuar.")
}

func (a *App) gravarCookie(w http.ResponseWriter, token string, lembrar bool) {
	ck := &http.Cookie{Name: NomeCookie, Value: token, Path: "/", HttpOnly: true, Secure: a.CookieSeguro, SameSite: http.SameSiteStrictMode}
	if lembrar {
		ck.MaxAge = acesso.LembrarDias * 24 * 3600
	}
	http.SetCookie(w, ck)
}

func (a *App) apagarCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{Name: NomeCookie, Value: "", Path: "/", MaxAge: -1, HttpOnly: true, Secure: a.CookieSeguro, SameSite: http.SameSiteStrictMode})
}

func (a *App) listarNomesLogin(c *rpc.Chamada) (rpc.Resultado, error) {
	if err := a.exigirPortao(c); err != nil {
		return rpc.Resultado{}, err
	}
	nomes, err := acesso.NomesLogin(c.Ctx(), a.DB)
	return rpc.Resultado{Dados: nomes}, err
}

func (a *App) login(c *rpc.Chamada) (rpc.Resultado, error) {
	if err := a.exigirPortao(c); err != nil {
		return rpc.Resultado{}, err
	}
	nome, _ := rpc.Arg[string](c.Args, 0)
	senha, _ := rpc.Arg[string](c.Args, 1)
	lembrar, _ := rpc.Arg[bool](c.Args, 2)
	ctx := c.Ctx()
	u, err := acesso.Autenticar(ctx, a.DB, nome, senha, httpx.IPCliente(c.R))
	if err != nil {
		if n := erros.Como(err); n != nil && (n.Codigo == erros.Credenciais || n.Codigo == erros.Bloqueado) {
			a.auditar(ctx, strings.TrimSpace(nome), "LOGIN_FALHA", n.Mensagem+" IP "+httpx.IPCliente(c.R))
		}
		return rpc.Resultado{}, err
	}
	// Senha inicial, definida pelo ADM ou fora da política atual: a sessão só libera a troca (auditoria S2).
	trocar := u.TrocarSenha || acesso.SenhaPrecisaTroca(u.Nome, senha)
	token, _, err := acesso.CriarSessao(ctx, a.DB, u, lembrar, trocar, httpx.IPCliente(c.R), c.R.UserAgent())
	if err != nil {
		return rpc.Resultado{}, err
	}
	a.gravarCookie(c.W, token, lembrar)
	a.auditar(ctx, u.Nome, "LOGIN", "Usuário autenticado com sucesso no sistema (Cargo: "+u.Cargo+").")
	var dash any
	if !trocar {
		s := &rpc.Sessao{UsuarioID: u.ID, Nome: u.Nome, Cargo: u.Cargo, Admin: u.Admin, Peso: u.Peso}
		dash, _ = a.dashboardPara(ctx, s) // como no GAS: falha no dashboard não impede o login
	}
	// O token fica só no cookie HttpOnly; o front recebe o marcador (auditoria S9).
	return rpc.Resultado{Dados: view.M{"token": rpc.MarcadorCookie, "nome": u.Nome, "cargo": u.Cargo, "lembrado": lembrar,
		"lembrarDias": acesso.LembrarDias, "trocarSenha": trocar, "dashboard": dash},
		Mensagem: "Bem-vindo, " + u.Nome + "!"}, nil
}

func (a *App) sessaoAtual(c *rpc.Chamada) (rpc.Resultado, error) {
	arg, _ := rpc.Arg[string](c.Args, 0)
	token := rpc.TokenDa(c.R, arg, NomeCookie)
	s, err := a.validarSessao(c.Ctx(), token)
	if err != nil {
		return rpc.Resultado{}, err
	}
	if s == nil {
		a.apagarCookie(c.W)
		return rpc.Resultado{}, erros.Novo(erros.SessaoExpirada, "Sua sessão expirou. Faça login novamente.")
	}
	// Cliente antigo (token de verdade guardado no navegador): passa a sessão para o cookie, com validade longa
	// (a validade real é a do banco). Quem já usa o cookie não tem o cookie regravado (auditoria S10).
	if token == strings.TrimSpace(arg) {
		a.gravarCookie(c.W, token, true)
	}
	var dash any
	if !s.TrocaSenha {
		dash, _ = a.dashboardPara(c.Ctx(), s)
	}
	return rpc.Resultado{Dados: view.M{"token": rpc.MarcadorCookie, "nome": s.Nome, "cargo": s.Cargo,
		"trocarSenha": s.TrocaSenha, "dashboard": dash}}, nil
}

// contaTrocarSenha: o próprio usuário troca a senha (obrigatória após senha inicial/definida pelo ADM).
func (a *App) contaTrocarSenha(c *rpc.Chamada) (rpc.Resultado, error) {
	var d struct {
		Atual string `json:"atual"`
		Nova  string `json:"nova"`
	}
	if err := c.Decodificar(&d); err != nil {
		return rpc.Resultado{}, err
	}
	if err := acesso.TrocarPropriaSenha(c.Ctx(), a.DB, c.Sessao.UsuarioID, c.Sessao.Token, d.Atual, d.Nova); err != nil {
		return rpc.Resultado{}, err
	}
	a.auditar(c.Ctx(), c.Sessao.Nome, "SENHA_TROCA", "Trocou a própria senha (as outras sessões foram encerradas).")
	return rpc.Resultado{Mensagem: "Senha alterada. As outras sessões desta conta foram encerradas."}, nil
}

func (a *App) logout(c *rpc.Chamada) (rpc.Resultado, error) {
	arg, _ := rpc.Arg[string](c.Args, 0)
	token := rpc.TokenDa(c.R, arg, NomeCookie)
	if token != "" {
		_ = acesso.RemoverSessao(c.Ctx(), a.DB, token)
	}
	if ck, err := c.R.Cookie(NomeCookie); err == nil && ck.Value != "" && ck.Value != token {
		_ = acesso.RemoverSessao(c.Ctx(), a.DB, ck.Value)
	}
	a.apagarCookie(c.W)
	return rpc.Resultado{Mensagem: "Sessão encerrada."}, nil
}

// ----------------------------------------------------------------- Usuários e cargos

func (a *App) listaUsuarios(c *rpc.Chamada) ([]view.M, error) {
	us, err := acesso.ListarUsuarios(c.Ctx(), a.DB)
	return view.Usuarios(us), err
}

func (a *App) usuariosListar(c *rpc.Chamada) (rpc.Resultado, error) {
	l, err := a.listaUsuarios(c)
	return rpc.Resultado{Dados: l}, err
}

func (a *App) usuariosSalvar(c *rpc.Chamada) (rpc.Resultado, error) {
	var d struct {
		Nome       string `json:"nome"`
		Cargo      string `json:"cargo"`
		Senha      string `json:"senha"`
		IndexLinha any    `json:"indexLinha"`
	}
	if err := c.Decodificar(&d); err != nil {
		return rpc.Resultado{}, err
	}
	id := idDe(d.IndexLinha)
	msg, err := acesso.SalvarUsuario(c.Ctx(), a.DB, acesso.DadosUsuario{ID: id, Nome: d.Nome, Cargo: d.Cargo, Senha: d.Senha,
		PeloProprio: id == c.Sessao.UsuarioID})
	if err != nil {
		return rpc.Resultado{}, err
	}
	acao := "USUARIO_CRIAR"
	if id > 0 {
		acao = "USUARIO_EDITAR"
	}
	a.auditar(c.Ctx(), c.Sessao.Nome, acao, "Usuário \""+strings.TrimSpace(d.Nome)+"\" (cargo "+d.Cargo+").")
	l, err := a.listaUsuarios(c)
	return rpc.Resultado{Dados: l, Mensagem: msg}, err
}

func (a *App) usuariosExcluir(c *rpc.Chamada) (rpc.Resultado, error) {
	var d struct {
		Linha any    `json:"linha"`
		Nome  string `json:"nome"`
	}
	if err := c.Decodificar(&d); err != nil {
		return rpc.Resultado{}, err
	}
	if err := acesso.ExcluirUsuario(c.Ctx(), a.DB, idDe(d.Linha), d.Nome, c.Sessao.Nome); err != nil {
		return rpc.Resultado{}, err
	}
	a.auditar(c.Ctx(), c.Sessao.Nome, "USUARIO_EXCLUIR", "Excluiu o usuário \""+d.Nome+"\".")
	l, err := a.listaUsuarios(c)
	return rpc.Resultado{Dados: l, Mensagem: "Usuário excluído!"}, err
}

func (a *App) cargosListar(c *rpc.Chamada) (rpc.Resultado, error) {
	cs, err := acesso.ListarCargos(c.Ctx(), a.DB)
	return rpc.Resultado{Dados: view.Cargos(cs)}, err
}

func (a *App) cargosSalvar(c *rpc.Chamada) (rpc.Resultado, error) {
	var d struct {
		Nome string `json:"nome"`
		Peso any    `json:"peso"`
	}
	if err := c.Decodificar(&d); err != nil {
		return rpc.Resultado{}, err
	}
	criado, err := acesso.SalvarCargo(c.Ctx(), a.DB, d.Nome, int(idDe(d.Peso)), c.Sessao.Nome)
	if err != nil {
		return rpc.Resultado{}, err
	}
	a.mudou()
	verbo, msg := "Alterou", "Cargo atualizado."
	if criado {
		verbo, msg = "Criou", "Cargo \""+strings.TrimSpace(d.Nome)+"\" criado."
	}
	a.auditar(c.Ctx(), c.Sessao.Nome, "CARGO_SALVAR", verbo+" o cargo \""+strings.TrimSpace(d.Nome)+"\".")
	cs, err := acesso.ListarCargos(c.Ctx(), a.DB)
	return rpc.Resultado{Dados: view.Cargos(cs), Mensagem: msg}, err
}

func (a *App) cargosExcluir(c *rpc.Chamada) (rpc.Resultado, error) {
	var d struct {
		Nome string `json:"nome"`
	}
	if err := c.Decodificar(&d); err != nil {
		return rpc.Resultado{}, err
	}
	if err := acesso.ExcluirCargo(c.Ctx(), a.DB, d.Nome); err != nil {
		return rpc.Resultado{}, err
	}
	a.mudou()
	a.auditar(c.Ctx(), c.Sessao.Nome, "CARGO_EXCLUIR", "Excluiu o cargo \""+d.Nome+"\".")
	cs, err := acesso.ListarCargos(c.Ctx(), a.DB)
	return rpc.Resultado{Dados: view.Cargos(cs), Mensagem: "Cargo excluído."}, err
}

func (a *App) presenca(c *rpc.Chamada) (rpc.Resultado, error) {
	var d struct {
		Status string `json:"status"`
	}
	_ = c.Decodificar(&d)
	st, err := acesso.AtualizarPresenca(c.Ctx(), a.DB, c.Sessao.UsuarioID, d.Status != "offline")
	return rpc.Resultado{Dados: view.M{"status": st}}, err
}
