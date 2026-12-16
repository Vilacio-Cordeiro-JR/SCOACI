package controller

import (
	"fmt"
	"time"

	"scoaci/internal/model/comum"
	"scoaci/internal/model/perdidos"
	"scoaci/internal/rpc"
	"scoaci/internal/view"
)

type timeVal = time.Time

func (a *App) registrarPerdidos(api *rpc.Servidor) {
	api.RegistrarRota("perdidos.registrar", rpc.Rota{Fn: a.perdidoRegistrar})
	api.RegistrarRota("perdidos.listar", rpc.Rota{Fn: a.perdidosListar})
	api.RegistrarRota("perdidos.detalhe", rpc.Rota{Fn: a.perdidoDetalhe})
	api.RegistrarRota("perdidos.verificar", rpc.Rota{Fn: a.perdidoVerificar})
	api.RegistrarRota("perdidos.criar", rpc.Rota{Fn: a.perdidoCriar})
	api.RegistrarRota("perdidos.editar", rpc.Rota{Fn: a.perdidoEditar})
	api.RegistrarRota("perdidos.addCaixa", rpc.Rota{Fn: a.perdidoAddCaixa})
	api.RegistrarRota("perdidos.removerCaixa", rpc.Rota{Fn: a.perdidoRemoverCaixa})
	api.RegistrarRota("perdidos.excluir", rpc.Rota{Fn: a.perdidoExcluir, SoAdmin: true})
	api.RegistrarRota("perdidos.reprocurar", rpc.Rota{Fn: a.perdidoReprocurar})
}

func (a *App) detalhe(c *rpc.Chamada, id int64, msg string) (rpc.Resultado, error) {
	d, err := perdidos.CarregarDetalhe(c.Ctx(), a.DB, id)
	if err != nil {
		return rpc.Resultado{}, err
	}
	return rpc.Resultado{Dados: view.DetalhePerdido(d), Mensagem: msg}, nil
}

func (a *App) perdidoRegistrar(c *rpc.Chamada) (rpc.Resultado, error) {
	var d dadosProcesso
	if err := c.Decodificar(&d); err != nil {
		return rpc.Resultado{}, err
	}
	n, err := perdidos.RegistrarDaFila(c.Ctx(), a.DB, idDe(d.ID), d.Caixa, perdidos.RaioValido(comum.Texto(d.Raio)), c.Sessao.Nome)
	if err != nil {
		return rpc.Resultado{}, err
	}
	a.mudou()
	a.auditar(c.Ctx(), c.Sessao.Nome, "PERDIDO_REGISTRO", n.Mensagem())
	dash, err := a.dashboardPara(c.Ctx(), c.Sessao)
	return rpc.Resultado{Dados: dash, Mensagem: n.Mensagem()}, err
}

func (a *App) perdidoCriar(c *rpc.Chamada) (rpc.Resultado, error) {
	var d dadosProcesso
	if err := c.Decodificar(&d); err != nil {
		return rpc.Resultado{}, err
	}
	num, ano, err := comum.Processo(d.NumeroProcesso, d.AnoProcesso)
	if err != nil {
		return rpc.Resultado{}, err
	}
	n, err := perdidos.Criar(c.Ctx(), a.DB, num, ano, d.Caixa, perdidos.RaioValido(comum.Texto(d.Raio)), c.Sessao.Nome)
	if err != nil {
		return rpc.Resultado{}, err
	}
	a.mudou()
	a.auditarProcessos(c.Ctx(), c.Sessao.Nome, "PERDIDO_REGISTRO", fmt.Sprintf("Processo %d/%d: %s", num, ano, n.Mensagem()), fmt.Sprintf("%d/%d", num, ano))
	return a.detalhe(c, n.ID, n.Mensagem())
}

func (a *App) perdidosListar(c *rpc.Chamada) (rpc.Resultado, error) {
	l, err := perdidos.Listar(c.Ctx(), a.DB)
	return rpc.Resultado{Dados: view.ResumosPerdidos(l)}, err
}

func (a *App) perdidoDetalhe(c *rpc.Chamada) (rpc.Resultado, error) {
	var d dadosProcesso
	if err := c.Decodificar(&d); err != nil {
		return rpc.Resultado{}, err
	}
	return a.detalhe(c, idDe(d.ID), "")
}

func (a *App) perdidoVerificar(c *rpc.Chamada) (rpc.Resultado, error) {
	var d struct {
		ID         any `json:"id"`
		Caixa      any `json:"caixa"`
		Encontrado any `json:"encontrado"`
	}
	if err := c.Decodificar(&d); err != nil {
		return rpc.Resultado{}, err
	}
	cx, err := comum.Caixa(d.Caixa)
	if err != nil {
		return rpc.Resultado{}, err
	}
	achou := d.Encontrado == true || d.Encontrado == "true"
	id := idDe(d.ID)
	msg, err := perdidos.Verificar(c.Ctx(), a.DB, id, cx, achou, c.Sessao.Nome)
	if err != nil {
		return rpc.Resultado{}, err
	}
	a.mudou()
	a.auditar(c.Ctx(), c.Sessao.Nome, "PERDIDO_VERIFICACAO", fmt.Sprintf("Busca %d, caixa %d: %s", id, cx, msg))
	return a.detalhe(c, id, msg)
}

func (a *App) perdidoEditar(c *rpc.Chamada) (rpc.Resultado, error) {
	var d dadosProcesso
	if err := c.Decodificar(&d); err != nil {
		return rpc.Resultado{}, err
	}
	num, ano, err := comum.Processo(d.NumeroProcesso, d.AnoProcesso)
	if err != nil {
		return rpc.Resultado{}, err
	}
	cx, err := comum.Caixa(d.Caixa)
	if err != nil {
		return rpc.Resultado{}, err
	}
	id := idDe(d.ID)
	if err := perdidos.Editar(c.Ctx(), a.DB, id, num, ano, cx, comum.Texto(d.Raio), c.Sessao.Nome); err != nil {
		return rpc.Resultado{}, err
	}
	a.mudou()
	a.auditarProcessos(c.Ctx(), c.Sessao.Nome, "PERDIDO_EDICAO", fmt.Sprintf("Editou a busca do processo %d/%d (caixa %d).", num, ano, cx), fmt.Sprintf("%d/%d · cx %d", num, ano, cx))
	return a.detalhe(c, id, "Processo perdido atualizado.")
}

func (a *App) perdidoAddCaixa(c *rpc.Chamada) (rpc.Resultado, error) {
	var d dadosProcesso
	if err := c.Decodificar(&d); err != nil {
		return rpc.Resultado{}, err
	}
	cx, err := comum.Caixa(d.Caixa)
	if err != nil {
		return rpc.Resultado{}, err
	}
	id := idDe(d.ID)
	if err := perdidos.AdicionarCaixa(c.Ctx(), a.DB, id, cx, c.Sessao.Nome); err != nil {
		return rpc.Resultado{}, err
	}
	a.mudou()
	return a.detalhe(c, id, fmt.Sprintf("Caixa %d adicionada ao POP 4.", cx))
}

func (a *App) perdidoRemoverCaixa(c *rpc.Chamada) (rpc.Resultado, error) {
	var d dadosProcesso
	if err := c.Decodificar(&d); err != nil {
		return rpc.Resultado{}, err
	}
	cx, err := comum.Caixa(d.Caixa)
	if err != nil {
		return rpc.Resultado{}, err
	}
	id := idDe(d.ID)
	if err := perdidos.RemoverCaixa(c.Ctx(), a.DB, id, cx, c.Sessao.Nome); err != nil {
		return rpc.Resultado{}, err
	}
	a.mudou()
	return a.detalhe(c, id, fmt.Sprintf("Caixa %d removida do POP 4.", cx))
}

func (a *App) perdidoExcluir(c *rpc.Chamada) (rpc.Resultado, error) {
	var d dadosProcesso
	if err := c.Decodificar(&d); err != nil {
		return rpc.Resultado{}, err
	}
	id := idDe(d.ID)
	proc, err := perdidos.Excluir(c.Ctx(), a.DB, id)
	if err != nil {
		return rpc.Resultado{}, err
	}
	a.mudou()
	a.auditarProcessos(c.Ctx(), c.Sessao.Nome, "PERDIDO_EXCLUSAO", "Excluiu a busca do processo "+proc+".", proc)
	return rpc.Resultado{Dados: view.M{"id": id}, Mensagem: "Processo excluído."}, nil
}

// perdidoReprocurar: processo extraviado volta para a pesquisa, com as caixas já verificadas mantidas.
// raio (opcional) maior que o atual amplia o plano com caixas novas.
func (a *App) perdidoReprocurar(c *rpc.Chamada) (rpc.Resultado, error) {
	var d struct {
		ID   any `json:"id"`
		Raio any `json:"raio"`
	}
	if err := c.Decodificar(&d); err != nil {
		return rpc.Resultado{}, err
	}
	id := idDe(d.ID)
	b, err := perdidos.Reprocurar(c.Ctx(), a.DB, id, comum.Texto(d.Raio), c.Sessao.Nome)
	if err != nil {
		return rpc.Resultado{}, err
	}
	a.mudou()
	proc := fmt.Sprintf("%d/%d", b.Numero, b.Ano)
	a.auditarProcessos(c.Ctx(), c.Sessao.Nome, "PERDIDO_REPROCURAR",
		fmt.Sprintf("Reabriu a busca do processo %s (reprocura nº %d, raio %d).", proc, b.Reprocuras, b.Raio), proc+fmt.Sprintf(" · cx %d", b.CaixaOrigem))
	msg := "Processo de volta à pesquisa. As caixas já verificadas continuam marcadas."
	if b.Verificadas >= b.TotalPlano {
		msg += " Todas as caixas do plano já foram verificadas: aumente o raio (editar) ou acrescente caixas personalizadas no POP 4."
	}
	return a.detalhe(c, id, msg)
}
