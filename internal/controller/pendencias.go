package controller

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"scoaci/internal/model/comum"
	"scoaci/internal/model/erros"
	"scoaci/internal/model/notificacoes"
	"scoaci/internal/model/pendencias"
	"scoaci/internal/rpc"
	"scoaci/internal/view"
)

// idDe aceita número ou texto vindo do front.
func idDe(v any) int64 {
	switch x := v.(type) {
	case float64:
		return int64(x)
	case string:
		n, _ := strconv.ParseInt(strings.TrimSpace(x), 10, 64)
		return n
	}
	return 0
}

func (a *App) registrarPendencias(api *rpc.Servidor) {
	api.RegistrarRota("dashboard.carregar", rpc.Rota{Fn: a.dashboardCarregar})
	for _, tipo := range []string{pendencias.Rearquivo, pendencias.Desarquivo} {
		t := tipo
		api.RegistrarRota(t+".listar", rpc.Rota{Fn: func(c *rpc.Chamada) (rpc.Resultado, error) { return a.concluidosListar(c, t) }})
		api.RegistrarRota(t+".salvar", rpc.Rota{Fn: func(c *rpc.Chamada) (rpc.Resultado, error) { return a.concluidoSalvar(c, t) }})
		api.RegistrarRota(t+".excluir", rpc.Rota{Fn: a.pendenciaExcluir, SoAdmin: true})
	}
	api.RegistrarRota("pendencias.cadastrar", rpc.Rota{Fn: a.pendenciasCadastrar})
	api.RegistrarRota("pendencias.importarTxt", rpc.Rota{Fn: a.pendenciasImportar})
	api.RegistrarRota("pendencias.confirmar", rpc.Rota{Fn: a.pendenciasConfirmar})
	api.RegistrarRota("pendencias.confirmarTodos", rpc.Rota{Fn: a.pendenciasConfirmarTodos})
	api.RegistrarRota("pendencias.editar", rpc.Rota{Fn: a.pendenciasEditar})
}

func (a *App) dashboardCarregar(c *rpc.Chamada) (rpc.Resultado, error) {
	d, err := a.dashboardPara(c.Ctx(), c.Sessao)
	return rpc.Resultado{Dados: d}, err
}

func (a *App) concluidos(ctx context.Context, tipo string) (view.M, error) {
	l, total, err := pendencias.Concluidos(ctx, a.DB, tipo)
	return view.Concluidos(l, total), err
}

func (a *App) concluidosListar(c *rpc.Chamada, tipo string) (rpc.Resultado, error) {
	d, err := a.concluidos(c.Ctx(), tipo)
	return rpc.Resultado{Dados: d}, err
}

type dadosProcesso struct {
	ID             any    `json:"id"`
	NumeroProcesso any    `json:"numeroProcesso"`
	AnoProcesso    any    `json:"anoProcesso"`
	Caixa          any    `json:"caixa"`
	DataHora       string `json:"dataHora"`
	Tipo           string `json:"tipo"`
	Raio           any    `json:"raio"`
}

func (a *App) concluidoSalvar(c *rpc.Chamada, tipo string) (rpc.Resultado, error) {
	var d dadosProcesso
	if err := c.Decodificar(&d); err != nil {
		return rpc.Resultado{}, err
	}
	num, ano, err := comum.Processo(d.NumeroProcesso, d.AnoProcesso)
	if err != nil {
		return rpc.Resultado{}, err
	}
	cx, err := comum.CaixaOuNula(d.Caixa)
	if err != nil {
		return rpc.Resultado{}, err
	}
	var data *timeVal
	if strings.TrimSpace(d.DataHora) != "" {
		t, err := comum.DataLocal(d.DataHora)
		if err != nil {
			return rpc.Resultado{}, err
		}
		data = &t
	}
	id := idDe(d.ID)
	if err := pendencias.SalvarConcluido(c.Ctx(), a.DB, id, tipo, num, ano, cx, data, c.Sessao.Nome); err != nil {
		return rpc.Resultado{}, err
	}
	a.mudou()
	msg, acao, verbo := "Registro cadastrado com sucesso!", strings.ToUpper(tipo), "Cadastrou "+tipo+" direto do processo"
	if id > 0 {
		msg, acao, verbo = "Registro atualizado com sucesso!", strings.ToUpper(tipo)+"_EDICAO", "Atualizou "+tipo+" do processo"
	}
	a.auditarProcessos(c.Ctx(), c.Sessao.Nome, acao, fmt.Sprintf("%s %d/%d", verbo, num, ano), fmt.Sprintf("%d/%d", num, ano))
	dados, err := a.concluidos(c.Ctx(), tipo)
	return rpc.Resultado{Dados: dados, Mensagem: msg}, err
}

func (a *App) pendenciaExcluir(c *rpc.Chamada) (rpc.Resultado, error) {
	var d dadosProcesso
	if err := c.Decodificar(&d); err != nil {
		return rpc.Resultado{}, err
	}
	tipo, proc, err := pendencias.Excluir(c.Ctx(), a.DB, idDe(d.ID))
	if err != nil {
		return rpc.Resultado{}, err
	}
	a.mudou()
	a.auditarProcessos(c.Ctx(), c.Sessao.Nome, "EXCLUSAO", "Excluiu o registro de "+tipo+" do processo "+proc, proc)
	dados, err := a.concluidos(c.Ctx(), tipo)
	return rpc.Resultado{Dados: dados, Mensagem: "Registro excluído!"}, err
}

func (a *App) avisarLista(ctx context.Context, s *rpc.Sessao, tipo string, total int, r pendencias.ResultadoPedidos) {
	corpo := fmt.Sprintf("%d processo(s) registrado(s) por %s", total, s.Nome)
	if r.Repetidos > 0 {
		corpo += fmt.Sprintf(" (%d já constava(m) na fila)", r.Repetidos)
	}
	a.Notif.Notificar(ctx, notificacoes.Evento{Tipo: "lista_" + tipo, Autor: s.Nome, Prioridade: 3, Tags: []string{"page_facing_up"},
		Titulo: "Nova lista de " + tipo, Corpo: corpo})
}

func (a *App) pendenciasCadastrar(c *rpc.Chamada) (rpc.Resultado, error) {
	var d struct {
		Tipo      string          `json:"tipo"`
		Processos []dadosProcesso `json:"processos"`
	}
	if err := c.Decodificar(&d); err != nil {
		return rpc.Resultado{}, err
	}
	if err := pendencias.ValidarTipo(d.Tipo); err != nil {
		return rpc.Resultado{}, err
	}
	if len(d.Processos) == 0 {
		return rpc.Resultado{}, erros.Novo(erros.DadosInvalidos, "Informe ao menos um processo.")
	}
	if len(d.Processos) > pendencias.MaxLote {
		return rpc.Resultado{}, erros.Novo(erros.DadosInvalidos, "Limite de 200 processos por lote.")
	}
	itens := make([]pendencias.Item, 0, len(d.Processos))
	for _, p := range d.Processos {
		n, ano, err := comum.Processo(p.NumeroProcesso, p.AnoProcesso)
		if err != nil {
			return rpc.Resultado{}, err
		}
		cx, err := comum.CaixaOuNula(p.Caixa) // cadastro unitário pode informar a caixa (0 é válida)
		if err != nil {
			return rpc.Resultado{}, err
		}
		if cx != nil {
			if ok, err := pendencias.CaixaExiste(c.Ctx(), a.DB, *cx); err != nil {
				return rpc.Resultado{}, err
			} else if !ok {
				return rpc.Resultado{}, erros.Novof(erros.DadosInvalidos, "A caixa %d não está cadastrada. Cadastre-a na tela Caixas.", *cx)
			}
		}
		itens = append(itens, pendencias.Item{Numero: n, Ano: ano, Caixa: cx})
	}
	return a.registrarPedidos(c, d.Tipo, "lote", itens, "PENDENTE_CADASTRO", "Cadastrou")
}

func (a *App) pendenciasImportar(c *rpc.Chamada) (rpc.Resultado, error) {
	var d struct {
		Tipo        string `json:"tipo"`
		ConteudoTxt string `json:"conteudoTxt"`
	}
	if err := c.Decodificar(&d); err != nil {
		return rpc.Resultado{}, err
	}
	if err := pendencias.ValidarTipo(d.Tipo); err != nil {
		return rpc.Resultado{}, err
	}
	itens := pendencias.LerTxt(d.ConteudoTxt)
	if len(itens) == 0 {
		return rpc.Resultado{}, erros.Novo(erros.DadosInvalidos, "Nenhum processo válido encontrado no arquivo.")
	}
	if len(itens) > pendencias.MaxTxt {
		return rpc.Resultado{}, erros.Novo(erros.DadosInvalidos, "Limite de 2000 processos por arquivo.")
	}
	return a.registrarPedidos(c, d.Tipo, "txt", itens, "IMPORTACAO_TXT", "Importou TXT com")
}

func (a *App) registrarPedidos(c *rpc.Chamada, tipo, origem string, itens []pendencias.Item, acao, verbo string) (rpc.Resultado, error) {
	ctx := c.Ctx()
	r, err := pendencias.RegistrarPedidos(ctx, a.DB, tipo, c.Sessao.Nome, origem, itens)
	if err != nil {
		return rpc.Resultado{}, err
	}
	a.mudou()
	a.avisarLista(ctx, c.Sessao, tipo, len(itens), r)
	a.auditarProcessos(ctx, c.Sessao.Nome, acao, fmt.Sprintf("%s %d pedido(s) de %s (%d novo(s), %d repetido(s)).", verbo, len(itens), tipo, r.Novos, r.Repetidos), r.Processos...)
	dash, err := a.dashboardPara(ctx, c.Sessao)
	return rpc.Resultado{Dados: dash, Mensagem: pendencias.MensagemPedidos(tipo, r)}, err
}

func (a *App) pendenciasConfirmar(c *rpc.Chamada) (rpc.Resultado, error) {
	var d dadosProcesso
	if err := c.Decodificar(&d); err != nil {
		return rpc.Resultado{}, err
	}
	r, err := pendencias.Confirmar(c.Ctx(), a.DB, idDe(d.ID), c.Sessao.Nome)
	if err != nil {
		return rpc.Resultado{}, err
	}
	a.mudou()
	proc := fmt.Sprintf("%d/%d", r.Numero, r.Ano)
	a.auditarProcessos(c.Ctx(), c.Sessao.Nome, "PENDENTE_CONFIRMAR", "Confirmou a pendência de "+r.Tipo+" do processo "+proc, proc)
	dash, err := a.dashboardPara(c.Ctx(), c.Sessao)
	return rpc.Resultado{Dados: dash, Mensagem: "Processo " + proc + " concluído por " + c.Sessao.Nome + "."}, err
}

// podeConfirmarTodaFila: Supervisor e ADM (mesmo critério de nível da edição de OS) rearquivam a fila inteira;
// os demais só o que eles mesmos lançaram.
func podeConfirmarTodaFila(s *rpc.Sessao) bool { m := modelSessao(s); return m.Admin || m.Peso >= 2 }

func (a *App) pendenciasConfirmarTodos(c *rpc.Chamada) (rpc.Resultado, error) {
	var d struct {
		Tipo   string `json:"tipo"`
		Escopo string `json:"escopo"` // "meus" ou "todos"
	}
	if err := c.Decodificar(&d); err != nil {
		return rpc.Resultado{}, err
	}
	if d.Tipo != "rearquivo" {
		return rpc.Resultado{}, erros.Novo(erros.DadosInvalidos, "Só a fila de rearquivo pode ser concluída de uma vez.")
	}
	lancadasPor := c.Sessao.Nome
	switch d.Escopo {
	case "meus", "":
	case "todos":
		if !podeConfirmarTodaFila(c.Sessao) {
			return rpc.Resultado{}, erros.Novo(erros.SemPermissao, "Só Supervisor ou ADM podem rearquivar a fila inteira. Você pode rearquivar o que você lançou.")
		}
		lancadasPor = ""
	default:
		return rpc.Resultado{}, erros.Novo(erros.DadosInvalidos, "Escolha o que rearquivar.")
	}
	procs, err := pendencias.ConfirmarTodos(c.Ctx(), a.DB, d.Tipo, lancadasPor, c.Sessao.Nome)
	if err != nil {
		return rpc.Resultado{}, err
	}
	msg := "Nenhum processo seu na fila de rearquivo."
	if lancadasPor == "" {
		msg = "A fila de rearquivo já está vazia."
	}
	if len(procs) > 0 {
		a.mudou()
		quem := "que lançou"
		if lancadasPor == "" {
			quem = "da fila inteira"
		}
		a.auditarProcessos(c.Ctx(), c.Sessao.Nome, "PENDENTE_CONFIRMAR_LOTE",
			fmt.Sprintf("Rearquivou de uma vez %d processo(s) %s.", len(procs), quem), procs...)
		msg = fmt.Sprintf("%d processo(s) rearquivado(s) por %s.", len(procs), c.Sessao.Nome)
	}
	dash, err := a.dashboardPara(c.Ctx(), c.Sessao)
	return rpc.Resultado{Dados: dash, Mensagem: msg}, err
}

func (a *App) pendenciasEditar(c *rpc.Chamada) (rpc.Resultado, error) {
	var d dadosProcesso
	if err := c.Decodificar(&d); err != nil {
		return rpc.Resultado{}, err
	}
	num, ano, err := comum.Processo(d.NumeroProcesso, d.AnoProcesso)
	if err != nil {
		return rpc.Resultado{}, err
	}
	cx, err := comum.CaixaOuNula(d.Caixa)
	if err != nil {
		return rpc.Resultado{}, err
	}
	if err := pendencias.EditarPendente(c.Ctx(), a.DB, idDe(d.ID), num, ano, cx); err != nil {
		return rpc.Resultado{}, err
	}
	a.mudou()
	a.auditarProcessos(c.Ctx(), c.Sessao.Nome, "PENDENTE_EDICAO", fmt.Sprintf("Editou a pendência do processo %d/%d", num, ano), fmt.Sprintf("%d/%d", num, ano))
	dash, err := a.dashboardPara(c.Ctx(), c.Sessao)
	return rpc.Resultado{Dados: dash, Mensagem: "Pendência atualizada com sucesso!"}, err
}
