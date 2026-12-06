package controller

import (
	"scoaci/internal/model/notificacoes"
	"scoaci/internal/model/ordens"
	"scoaci/internal/model/whatsapp"
	"scoaci/internal/rpc"
	"scoaci/internal/view"
)

func (a *App) registrarNotificacoes(api *rpc.Servidor) {
	api.RegistrarRota("notificacoes.sincronizar", rpc.Rota{Fn: a.notifSincronizar})
	api.RegistrarRota("notificacoes.marcarLidas", rpc.Rota{Fn: a.notifMarcar})
	api.RegistrarRota("notificacoes.pushInfo", rpc.Rota{Fn: a.pushInfo})
	api.RegistrarRota("notificacoes.pushConfigurar", rpc.Rota{Fn: a.pushConfigurar})
	api.RegistrarRota("notificacoes.pushTeste", rpc.Rota{Fn: a.pushTeste})
	api.RegistrarRota("notificacoes.whatsappConfigurar", rpc.Rota{Fn: a.whatsappConfigurar})
}

func (a *App) servidorNtfy() string {
	if a.Ntfy == nil {
		return ""
	}
	return a.Ntfy.Servidor
}

func (a *App) notifSincronizar(c *rpc.Chamada) (rpc.Resultado, error) {
	ctx := c.Ctx()
	s := modelSessao(c.Sessao)
	pend, err := notificacoes.Pendentes(ctx, a.DB, s)
	if err != nil {
		return rpc.Resultado{}, err
	}
	abertas, err := ordens.Abertas(ctx, a.DB)
	if err != nil {
		return rpc.Resultado{}, err
	}
	push, err := notificacoes.LerPush(ctx, a.DB, s.UsuarioID, a.servidorNtfy())
	if err != nil {
		return rpc.Resultado{}, err
	}
	return rpc.Resultado{Dados: view.Sincronizacao(pend, abertas, s, push.Ativo)}, nil
}

func (a *App) notifMarcar(c *rpc.Chamada) (rpc.Resultado, error) {
	var d struct {
		Todas bool     `json:"todas"`
		IDs   []string `json:"ids"`
	}
	if err := c.Decodificar(&d); err != nil {
		return rpc.Resultado{}, err
	}
	if err := notificacoes.MarcarLidas(c.Ctx(), a.DB, c.Sessao.UsuarioID, d.Todas, d.IDs); err != nil {
		return rpc.Resultado{}, err
	}
	return a.notifSincronizar(c)
}

func (a *App) pushInfo(c *rpc.Chamada) (rpc.Resultado, error) {
	i, err := notificacoes.LerPush(c.Ctx(), a.DB, c.Sessao.UsuarioID, a.servidorNtfy())
	return rpc.Resultado{Dados: view.PushInfo(i)}, err
}

func (a *App) pushConfigurar(c *rpc.Chamada) (rpc.Resultado, error) {
	var d struct {
		Ativar bool `json:"ativar"`
	}
	if err := c.Decodificar(&d); err != nil {
		return rpc.Resultado{}, err
	}
	i, err := notificacoes.ConfigurarPush(c.Ctx(), a.DB, c.Sessao.UsuarioID, d.Ativar, a.servidorNtfy())
	if err != nil {
		return rpc.Resultado{}, err
	}
	verbo, msg := "Desativou", "Avisos no celular desativados."
	if d.Ativar {
		verbo, msg = "Ativou", "Avisos no celular ativados."
	}
	a.auditar(c.Ctx(), c.Sessao.Nome, "NOTIFICACOES", verbo+" os avisos no celular (ntfy).")
	return rpc.Resultado{Dados: view.PushInfo(i), Mensagem: msg}, nil
}

func (a *App) pushTeste(c *rpc.Chamada) (rpc.Resultado, error) {
	if err := notificacoes.TestarPush(c.Ctx(), a.DB, a.Ntfy, c.Sessao.UsuarioID); err != nil {
		return rpc.Resultado{}, err
	}
	return rpc.Resultado{Mensagem: "Teste enviado. Confira o celular."}, nil
}

// whatsappConfigurar (rota nova, opcional): liga o número do usuário ao bot. Vazio = desliga.
func (a *App) whatsappConfigurar(c *rpc.Chamada) (rpc.Resultado, error) {
	var d struct {
		Numero string `json:"numero"`
	}
	if err := c.Decodificar(&d); err != nil {
		return rpc.Resultado{}, err
	}
	if err := whatsapp.CadastrarNumero(c.Ctx(), a.DB, c.Sessao.UsuarioID, d.Numero); err != nil {
		return rpc.Resultado{}, err
	}
	a.auditar(c.Ctx(), c.Sessao.Nome, "NOTIFICACOES", "Atualizou o número de WhatsApp para avisos.")
	return rpc.Resultado{Mensagem: "WhatsApp atualizado."}, nil
}
