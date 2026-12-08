package controller

import (
	"fmt"

	"scoaci/internal/model/caixas"
	"scoaci/internal/model/comum"
	"scoaci/internal/model/erros"
	"scoaci/internal/rpc"
	"scoaci/internal/view"
)

// Caixas e setores: todos veem e cadastram processos numa caixa; só ADM cria, altera, exclui e marca
// caixa como perdida/achada.
func (a *App) registrarCaixas(api *rpc.Servidor) {
	api.RegistrarRota("caixas.setores", rpc.Rota{Fn: a.caixasSetores})
	api.RegistrarRota("caixas.setorSalvar", rpc.Rota{Fn: a.caixasSetorSalvar, SoAdmin: true})
	api.RegistrarRota("caixas.setorExcluir", rpc.Rota{Fn: a.caixasSetorExcluir, SoAdmin: true})
	api.RegistrarRota("caixas.pastaSalvar", rpc.Rota{Fn: a.caixasPastaSalvar, SoAdmin: true})
	api.RegistrarRota("caixas.pastaExcluir", rpc.Rota{Fn: a.caixasPastaExcluir, SoAdmin: true})
	api.RegistrarRota("caixas.listar", rpc.Rota{Fn: a.caixasListar})
	api.RegistrarRota("caixas.detalhe", rpc.Rota{Fn: a.caixasDetalhe})
	api.RegistrarRota("caixas.salvar", rpc.Rota{Fn: a.caixasSalvar, SoAdmin: true})
	api.RegistrarRota("caixas.excluir", rpc.Rota{Fn: a.caixasExcluir, SoAdmin: true})
	api.RegistrarRota("caixas.faixa", rpc.Rota{Fn: a.caixasFaixa, SoAdmin: true})
	api.RegistrarRota("caixas.perder", rpc.Rota{Fn: a.caixasPerder, SoAdmin: true})
	api.RegistrarRota("caixas.achar", rpc.Rota{Fn: a.caixasAchar, SoAdmin: true})
	api.RegistrarRota("caixas.adicionarProcesso", rpc.Rota{Fn: a.caixasAdicionarProcesso})
}

type dadosCaixa struct {
	ID          any    `json:"id"`
	Numero      any    `json:"numero"`
	Novo        bool   `json:"novo"`
	SetorID     any    `json:"setorId"`
	PastaID     any    `json:"pastaId"`
	Nome        string `json:"nome"`
	Grupo       string `json:"grupo"`
	Sigla       string `json:"sigla"`
	Assunto     string `json:"assunto"`
	Localizacao string `json:"localizacao"`
	Observacao  string `json:"observacao"`
	De          any    `json:"de"`
	Ate         any    `json:"ate"`
	Busca       string `json:"busca"`
	Perdidas    bool   `json:"perdidas"`
	Pagina      int    `json:"pagina"`
	PorPagina   int    `json:"porPagina"`
	Processo    string `json:"processo"`
	Caixa       any    `json:"caixa"`
}

func (a *App) caixasSetores(c *rpc.Chamada) (rpc.Resultado, error) {
	l, err := caixas.Setores(c.Ctx(), a.DB)
	if err != nil {
		return rpc.Resultado{}, err
	}
	p, err := caixas.Pastas(c.Ctx(), a.DB)
	if err != nil {
		return rpc.Resultado{}, err
	}
	var semSetor int
	_, semSetor, _ = caixas.Listar(c.Ctx(), a.DB, caixas.Filtro{SetorID: -1, PorPagina: 1})
	return rpc.Resultado{Dados: view.M{"setores": view.Setores(l), "pastas": view.Pastas(p), "semSetor": semSetor}}, nil
}

func (a *App) caixasSetorSalvar(c *rpc.Chamada) (rpc.Resultado, error) {
	var d dadosCaixa
	if err := c.Decodificar(&d); err != nil {
		return rpc.Resultado{}, err
	}
	id := int(idDe(d.ID))
	novoID, err := caixas.SalvarSetor(c.Ctx(), a.DB, id, d.Nome, d.Grupo, d.Sigla, int(idDe(d.PastaID)))
	if err != nil {
		return rpc.Resultado{}, err
	}
	acao, msg := "SETOR_EDICAO", "Setor atualizado."
	if id == 0 {
		acao, msg = "SETOR_CRIACAO", "Setor criado."
	}
	a.mudou()
	a.auditar(c.Ctx(), c.Sessao.Nome, acao, fmt.Sprintf("Setor %q (id %d).", d.Nome, novoID))
	return rpc.Resultado{Dados: view.M{"id": novoID}, Mensagem: msg}, nil
}

func (a *App) caixasSetorExcluir(c *rpc.Chamada) (rpc.Resultado, error) {
	var d dadosCaixa
	if err := c.Decodificar(&d); err != nil {
		return rpc.Resultado{}, err
	}
	nome, n, err := caixas.ExcluirSetor(c.Ctx(), a.DB, int(idDe(d.ID)))
	if err != nil {
		return rpc.Resultado{}, err
	}
	a.mudou()
	a.auditar(c.Ctx(), c.Sessao.Nome, "SETOR_EXCLUSAO", fmt.Sprintf("Excluiu o setor %q (%d caixa(s) ficaram sem setor).", nome, n))
	return rpc.Resultado{Mensagem: fmt.Sprintf("Setor excluído. %d caixa(s) ficaram sem setor.", n)}, nil
}

func (a *App) caixasPastaSalvar(c *rpc.Chamada) (rpc.Resultado, error) {
	var d dadosCaixa
	if err := c.Decodificar(&d); err != nil {
		return rpc.Resultado{}, err
	}
	id := int(idDe(d.ID))
	novoID, err := caixas.SalvarPasta(c.Ctx(), a.DB, id, d.Nome)
	if err != nil {
		return rpc.Resultado{}, err
	}
	acao, msg := "PASTA_EDICAO", "Pasta renomeada."
	if id == 0 {
		acao, msg = "PASTA_CRIACAO", "Pasta criada."
	}
	a.auditar(c.Ctx(), c.Sessao.Nome, acao, fmt.Sprintf("Pasta de setores %q (id %d).", d.Nome, novoID))
	return rpc.Resultado{Dados: view.M{"id": novoID}, Mensagem: msg}, nil
}

func (a *App) caixasPastaExcluir(c *rpc.Chamada) (rpc.Resultado, error) {
	var d dadosCaixa
	if err := c.Decodificar(&d); err != nil {
		return rpc.Resultado{}, err
	}
	nome, n, err := caixas.ExcluirPasta(c.Ctx(), a.DB, int(idDe(d.ID)))
	if err != nil {
		return rpc.Resultado{}, err
	}
	a.auditar(c.Ctx(), c.Sessao.Nome, "PASTA_EXCLUSAO", fmt.Sprintf("Excluiu a pasta %q (%d setor(es) ficaram sem pasta).", nome, n))
	return rpc.Resultado{Mensagem: fmt.Sprintf("Pasta excluída. %d setor(es) ficaram sem pasta.", n)}, nil
}

func (a *App) caixasListar(c *rpc.Chamada) (rpc.Resultado, error) {
	var d dadosCaixa
	if err := c.Decodificar(&d); err != nil {
		return rpc.Resultado{}, err
	}
	l, total, err := caixas.Listar(c.Ctx(), a.DB, caixas.Filtro{SetorID: int(idDe(d.SetorID)), Busca: d.Busca, Perdidas: d.Perdidas,
		Pagina: d.Pagina, PorPagina: d.PorPagina})
	if err != nil {
		return rpc.Resultado{}, err
	}
	return rpc.Resultado{Dados: view.M{"caixas": view.Caixas(l), "total": total}}, nil
}

func (a *App) caixaDe(v any) (int, error) {
	if !comum.TemValor(v) {
		return 0, erros.Novo(erros.DadosInvalidos, "Informe o número da caixa.")
	}
	return comum.Caixa(v)
}

func (a *App) caixasDetalhe(c *rpc.Chamada) (rpc.Resultado, error) {
	var d dadosCaixa
	if err := c.Decodificar(&d); err != nil {
		return rpc.Resultado{}, err
	}
	n, err := a.caixaDe(d.Numero)
	if err != nil {
		return rpc.Resultado{}, err
	}
	det, err := caixas.Ler(c.Ctx(), a.DB, n)
	if err != nil {
		return rpc.Resultado{}, err
	}
	return rpc.Resultado{Dados: view.DetalheCaixa(det)}, nil
}

func (a *App) caixasSalvar(c *rpc.Chamada) (rpc.Resultado, error) {
	var d dadosCaixa
	if err := c.Decodificar(&d); err != nil {
		return rpc.Resultado{}, err
	}
	n, err := a.caixaDe(d.Numero)
	if err != nil {
		return rpc.Resultado{}, err
	}
	var setor *int
	if s := int(idDe(d.SetorID)); s > 0 {
		setor = &s
	}
	if err := caixas.Salvar(c.Ctx(), a.DB, caixas.Dados{Numero: n, SetorID: setor, Assunto: d.Assunto, Localizacao: d.Localizacao, Observacao: d.Observacao}, d.Novo); err != nil {
		return rpc.Resultado{}, err
	}
	acao, msg := "CAIXA_EDICAO", fmt.Sprintf("Caixa %d atualizada.", n)
	if d.Novo {
		acao, msg = "CAIXA_CRIACAO", fmt.Sprintf("Caixa %d cadastrada.", n)
	}
	a.mudou()
	a.auditar(c.Ctx(), c.Sessao.Nome, acao, msg)
	return rpc.Resultado{Mensagem: msg}, nil
}

func (a *App) caixasExcluir(c *rpc.Chamada) (rpc.Resultado, error) {
	var d dadosCaixa
	if err := c.Decodificar(&d); err != nil {
		return rpc.Resultado{}, err
	}
	n, err := a.caixaDe(d.Numero)
	if err != nil {
		return rpc.Resultado{}, err
	}
	procs, err := caixas.Excluir(c.Ctx(), a.DB, n)
	if err != nil {
		return rpc.Resultado{}, err
	}
	a.mudou()
	msg := fmt.Sprintf("Caixa %d excluída.", n)
	if procs > 0 {
		msg += fmt.Sprintf(" %d processo(s) ficaram sem caixa.", procs)
	}
	a.auditar(c.Ctx(), c.Sessao.Nome, "CAIXA_EXCLUSAO", msg)
	return rpc.Resultado{Mensagem: msg}, nil
}

func (a *App) caixasFaixa(c *rpc.Chamada) (rpc.Resultado, error) {
	var d dadosCaixa
	if err := c.Decodificar(&d); err != nil {
		return rpc.Resultado{}, err
	}
	de, err := a.caixaDe(d.De)
	if err != nil {
		return rpc.Resultado{}, err
	}
	ate, err := a.caixaDe(d.Ate)
	if err != nil {
		return rpc.Resultado{}, err
	}
	criadas, noSetor, err := caixas.CriarFaixa(c.Ctx(), a.DB, de, ate, int(idDe(d.SetorID)))
	if err != nil {
		return rpc.Resultado{}, err
	}
	a.mudou()
	msg := fmt.Sprintf("Faixa %d a %d: %d caixa(s) nova(s) cadastrada(s)", min(de, ate), max(de, ate), criadas)
	if noSetor > 0 {
		msg += fmt.Sprintf(", %d no setor", noSetor)
	}
	msg += "."
	a.auditar(c.Ctx(), c.Sessao.Nome, "CAIXA_FAIXA", msg)
	return rpc.Resultado{Mensagem: msg}, nil
}

func (a *App) caixasPerder(c *rpc.Chamada) (rpc.Resultado, error) { return a.caixasMarcar(c, true) }
func (a *App) caixasAchar(c *rpc.Chamada) (rpc.Resultado, error)  { return a.caixasMarcar(c, false) }

func (a *App) caixasMarcar(c *rpc.Chamada, perdida bool) (rpc.Resultado, error) {
	var d dadosCaixa
	if err := c.Decodificar(&d); err != nil {
		return rpc.Resultado{}, err
	}
	n, err := a.caixaDe(d.Numero)
	if err != nil {
		return rpc.Resultado{}, err
	}
	if err := caixas.MarcarPerdida(c.Ctx(), a.DB, n, perdida, c.Sessao.Nome); err != nil {
		return rpc.Resultado{}, err
	}
	acao, msg := "CAIXA_ACHADA", fmt.Sprintf("Caixa %d marcada como achada.", n)
	if perdida {
		acao, msg = "CAIXA_PERDIDA", fmt.Sprintf("Caixa %d marcada como perdida.", n)
	}
	a.mudou()
	a.auditar(c.Ctx(), c.Sessao.Nome, acao, msg)
	det, err := caixas.Ler(c.Ctx(), a.DB, n)
	if err != nil {
		return rpc.Resultado{}, err
	}
	return rpc.Resultado{Dados: view.DetalheCaixa(det), Mensagem: msg}, nil
}

func (a *App) caixasAdicionarProcesso(c *rpc.Chamada) (rpc.Resultado, error) {
	var d dadosCaixa
	if err := c.Decodificar(&d); err != nil {
		return rpc.Resultado{}, err
	}
	cx, err := a.caixaDe(d.Caixa)
	if err != nil {
		return rpc.Resultado{}, err
	}
	num, ano, err := comum.ProcessoTexto(d.Processo)
	if err != nil {
		return rpc.Resultado{}, err
	}
	ant, err := caixas.AdicionarProcesso(c.Ctx(), a.DB, cx, num, ano)
	if err != nil {
		return rpc.Resultado{}, err
	}
	proc := fmt.Sprintf("%d/%d", num, ano)
	msg := fmt.Sprintf("Processo %s colocado na caixa %d.", proc, cx)
	if ant != nil && *ant != cx {
		msg = fmt.Sprintf("Processo %s movido da caixa %d para a caixa %d.", proc, *ant, cx)
	} else if ant != nil {
		msg = fmt.Sprintf("O processo %s já estava na caixa %d.", proc, cx)
	}
	a.mudou()
	a.auditarProcessos(c.Ctx(), c.Sessao.Nome, "CAIXA_PROCESSO", msg, fmt.Sprintf("%s · cx %d", proc, cx))
	det, err := caixas.Ler(c.Ctx(), a.DB, cx)
	if err != nil {
		return rpc.Resultado{}, err
	}
	return rpc.Resultado{Dados: view.DetalheCaixa(det), Mensagem: msg}, nil
}
