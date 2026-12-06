package controller

import (
	"context"
	"fmt"
	"strings"

	"scoaci/internal/model/acesso"
	"scoaci/internal/model/comum"
	"scoaci/internal/model/erros"
	"scoaci/internal/model/notificacoes"
	"scoaci/internal/model/ordens"
	"scoaci/internal/rpc"
	"scoaci/internal/view"
)

func (a *App) registrarOS(api *rpc.Servidor) {
	api.RegistrarRota("os.listar", rpc.Rota{Fn: a.osListar})
	api.RegistrarRota("os.criar", rpc.Rota{Fn: a.osCriar})
	api.RegistrarRota("os.editar", rpc.Rota{Fn: a.osEditar})
	api.RegistrarRota("os.atender", rpc.Rota{Fn: a.osAtender})
	api.RegistrarRota("os.recusar", rpc.Rota{Fn: a.osRecusar})
	api.RegistrarRota("os.agendar", rpc.Rota{Fn: a.osAgendar})
	api.RegistrarRota("os.concluir", rpc.Rota{Fn: a.osConcluir})
	api.RegistrarRota("os.excluir", rpc.Rota{Fn: a.osExcluir, SoAdmin: true})
	api.RegistrarRota("os.comentarios", rpc.Rota{Fn: a.osComentarios})
	api.RegistrarRota("os.comentar", rpc.Rota{Fn: a.osComentar})

	adm := func(fn rpc.Handler) rpc.Rota { return rpc.Rota{Fn: fn, SoAdmin: true} }
	api.RegistrarRota("recorrentes.listar", adm(a.recListar))
	api.RegistrarRota("recorrentes.salvar", adm(a.recSalvar))
	api.RegistrarRota("recorrentes.alternar", adm(a.recAlternar))
	api.RegistrarRota("recorrentes.excluir", adm(a.recExcluir))
	api.RegistrarRota("recorrentes.abrirAgora", adm(a.recAbrirAgora))
	api.RegistrarRota("recorrentes.instalarGatilho", adm(a.recInstalarGatilho))
	api.RegistrarRota("recorrentes.statusGatilho", adm(a.recStatusGatilho))
}

type dadosOS struct {
	ID            any      `json:"id"`
	ClasseServico any      `json:"classeServico"`
	Descricao     any      `json:"descricao"`
	Prioridade    any      `json:"prioridade"`
	Destinos      []string `json:"destinos"`
	Justificativa any      `json:"justificativa"`
	DataHora      string   `json:"dataHora"`
	Observacao    any      `json:"observacao"`
}

func (a *App) listaOS(c *rpc.Chamada) ([]view.M, error) {
	l, err := ordens.Listar(c.Ctx(), a.DB, modelSessao(c.Sessao))
	return view.ListaOS(l), err
}

func (a *App) osListar(c *rpc.Chamada) (rpc.Resultado, error) {
	a.garantirRecorrentes(c.Ctx())
	l, err := a.listaOS(c)
	return rpc.Resultado{Dados: l}, err
}

func (a *App) osCriar(c *rpc.Chamada) (rpc.Resultado, error) {
	var d dadosOS
	if err := c.Decodificar(&d); err != nil {
		return rpc.Resultado{}, err
	}
	ctx := c.Ctx()
	cod, _, err := ordens.Abrir(ctx, a.DB, ordens.Autor{Nome: c.Sessao.Nome, Cargo: c.Sessao.Cargo},
		ordens.Dados{Classe: d.ClasseServico, Descricao: d.Descricao, Prioridade: d.Prioridade, Destinos: d.Destinos}, nil)
	if err != nil {
		return rpc.Resultado{}, err
	}
	a.mudou()
	prio, _ := ordens.Prioridade(d.Prioridade)
	para := ""
	if len(d.Destinos) > 0 {
		para = ", para " + strings.Join(d.Destinos, "/")
	}
	a.auditar(ctx, c.Sessao.Nome, "OS_CRIACAO", fmt.Sprintf("Abriu a OS %s (%s, prioridade %d%s).", cod, comum.Texto(d.ClasseServico), prio, para))
	corpo := fmt.Sprintf("%s · prioridade %d · aberta por %s", comum.Texto(d.ClasseServico), prio, c.Sessao.Nome)
	if len(d.Destinos) > 0 {
		corpo += " · para " + strings.Join(d.Destinos, ", ")
	}
	a.Notif.Notificar(ctx, notificacoes.Evento{Tipo: "os_aberta", Titulo: "Nova OS " + cod, Autor: c.Sessao.Nome, Destinos: d.Destinos,
		Prioridade: notificacoes.PrioridadePush(prio), Corpo: corpo, Tags: []string{"clipboard"}})
	l, err := a.listaOS(c)
	msg := "Ordem de serviço " + cod + " criada"
	if len(d.Destinos) > 0 {
		msg += " para: " + strings.Join(d.Destinos, ", ")
	}
	return rpc.Resultado{Dados: l, Mensagem: msg + "."}, err
}

// transicao aplica uma mudança de estado e responde a lista atualizada.
func (a *App) transicao(c *rpc.Chamada, id int64, acaoAudit string, fn func(o ordens.OS) (ordens.Transicao, error)) (rpc.Resultado, error) {
	texto, log, err := ordens.Transicionar(c.Ctx(), a.DB, id, c.Sessao.Nome, fn)
	if err != nil {
		return rpc.Resultado{}, err
	}
	a.mudou()
	a.auditar(c.Ctx(), c.Sessao.Nome, "OS_"+acaoAudit, log)
	l, err := a.listaOS(c)
	return rpc.Resultado{Dados: l, Mensagem: texto}, err
}

func (a *App) osAtender(c *rpc.Chamada) (rpc.Resultado, error) {
	var d dadosOS
	if err := c.Decodificar(&d); err != nil {
		return rpc.Resultado{}, err
	}
	s := modelSessao(c.Sessao)
	return a.transicao(c, idDe(d.ID), "ATENDER", func(o ordens.OS) (ordens.Transicao, error) {
		if err := ordens.ExigirDestino(o, s); err != nil {
			return ordens.Transicao{}, err
		}
		if err := ordens.ExigirStatus(o, "atender", ordens.Pendente, ordens.Agendada); err != nil {
			return ordens.Transicao{}, err
		}
		return ordens.Transicao{Acao: "Atendimento iniciado", Para: ordens.Andamento,
			Campos: map[string]any{"status": ordens.Andamento, "atendido_por": s.Nome, "atendido_em": comum.Agora()},
			Texto:  "Atendimento da OS {codigo} iniciado.", Log: "Iniciou o atendimento da OS {codigo}."}, nil
	})
}

func (a *App) osRecusar(c *rpc.Chamada) (rpc.Resultado, error) {
	var d dadosOS
	if err := c.Decodificar(&d); err != nil {
		return rpc.Resultado{}, err
	}
	just := strings.TrimSpace(comum.Texto(d.Justificativa))
	if len([]rune(just)) < ordens.MinJust {
		return rpc.Resultado{}, erros.Novof(erros.DadosInvalidos, "Informe a justificativa da recusa (mínimo %d caracteres).", ordens.MinJust)
	}
	if len([]rune(just)) > ordens.MaxJust {
		return rpc.Resultado{}, erros.Novof(erros.DadosInvalidos, "A justificativa excede %d caracteres.", ordens.MaxJust)
	}
	s := modelSessao(c.Sessao)
	return a.transicao(c, idDe(d.ID), "RECUSAR", func(o ordens.OS) (ordens.Transicao, error) {
		if err := ordens.ExigirDestino(o, s); err != nil {
			return ordens.Transicao{}, err
		}
		if err := ordens.ExigirStatus(o, "recusar", ordens.Pendente, ordens.Agendada); err != nil {
			return ordens.Transicao{}, err
		}
		return ordens.Transicao{Acao: "Recusada", Para: ordens.Recusada, Obs: just,
			Campos: map[string]any{"status": ordens.Recusada, "recusado_por": s.Nome, "recusado_em": comum.Agora(), "justificativa_recusa": just},
			Texto:  "OS {codigo} recusada.", Log: "Recusou a OS {codigo}. Justificativa: " + just}, nil
	})
}

func (a *App) osAgendar(c *rpc.Chamada) (rpc.Resultado, error) {
	var d dadosOS
	if err := c.Decodificar(&d); err != nil {
		return rpc.Resultado{}, err
	}
	quando, err := comum.DataLocal(d.DataHora)
	if err != nil {
		return rpc.Resultado{}, err
	}
	if quando.Before(comum.Agora().Add(-5 * 60e9)) {
		return rpc.Resultado{}, erros.Novo(erros.DadosInvalidos, "A data/hora do agendamento não pode estar no passado.")
	}
	obs := strings.TrimSpace(comum.Texto(d.Observacao))
	if len([]rune(obs)) > ordens.MaxObs {
		return rpc.Resultado{}, erros.Novof(erros.DadosInvalidos, "A observação excede %d caracteres.", ordens.MaxObs)
	}
	quandoTxt := comum.FmtTs(quando)
	s := modelSessao(c.Sessao)
	return a.transicao(c, idDe(d.ID), "AGENDAR", func(o ordens.OS) (ordens.Transicao, error) {
		if err := ordens.ExigirDestino(o, s); err != nil {
			return ordens.Transicao{}, err
		}
		if err := ordens.ExigirStatus(o, "agendar", ordens.Pendente, ordens.Agendada); err != nil {
			return ordens.Transicao{}, err
		}
		acao := "Agendada"
		if o.Status == ordens.Agendada {
			acao = "Reagendada"
		}
		obsEv, logExtra := quandoTxt, ""
		if obs != "" {
			obsEv += " — " + obs
			logExtra = " (" + obs + ")"
		}
		var obsCol any
		if obs != "" {
			obsCol = obs
		}
		return ordens.Transicao{Acao: acao, Para: ordens.Agendada, Obs: obsEv,
			Campos: map[string]any{"status": ordens.Agendada, "agendado_para": quando, "agendado_por": s.Nome, "agendado_obs": obsCol},
			Texto:  "OS {codigo} agendada para " + quandoTxt + ".", Log: "Agendou a OS {codigo} para " + quandoTxt + logExtra + "."}, nil
	})
}

func (a *App) osConcluir(c *rpc.Chamada) (rpc.Resultado, error) {
	var d dadosOS
	if err := c.Decodificar(&d); err != nil {
		return rpc.Resultado{}, err
	}
	s := modelSessao(c.Sessao)
	return a.transicao(c, idDe(d.ID), "CONCLUIR", func(o ordens.OS) (ordens.Transicao, error) {
		if err := ordens.ExigirDestino(o, s); err != nil {
			return ordens.Transicao{}, err
		}
		if err := ordens.ExigirStatus(o, "concluir", ordens.Andamento); err != nil {
			return ordens.Transicao{}, err
		}
		return ordens.Transicao{Acao: "Concluída", Para: ordens.Concluida,
			Campos: map[string]any{"status": ordens.Concluida, "concluido_por": s.Nome, "concluido_em": comum.Agora()},
			Texto:  "OS {codigo} concluída.", Log: "Concluiu a OS {codigo}."}, nil
	})
}

func (a *App) osEditar(c *rpc.Chamada) (rpc.Resultado, error) {
	var d dadosOS
	if err := c.Decodificar(&d); err != nil {
		return rpc.Resultado{}, err
	}
	classe, err := comum.TextoObrigatorio(d.ClasseServico, "A classe do serviço", ordens.MaxClasse)
	if err != nil {
		return rpc.Resultado{}, err
	}
	descr, err := comum.TextoObrigatorio(d.Descricao, "A descrição", ordens.MaxDescr)
	if err != nil {
		return rpc.Resultado{}, err
	}
	prio, err := ordens.Prioridade(d.Prioridade)
	if err != nil {
		return rpc.Resultado{}, err
	}
	destinos, err := acesso.ValidarDestinos(c.Ctx(), a.DB, d.Destinos)
	if err != nil {
		return rpc.Resultado{}, err
	}
	s := modelSessao(c.Sessao)
	return a.transicao(c, idDe(d.ID), "EDITAR", func(o ordens.OS) (ordens.Transicao, error) {
		if err := ordens.ExigirStatus(o, "editar", ordens.Pendente, ordens.Agendada); err != nil {
			return ordens.Transicao{}, err
		}
		if o.SolicitanteNome != s.Nome && s.Peso < 2 {
			return ordens.Transicao{}, erros.Novo(erros.SemPermissao, "Somente o autor da OS ou um cargo de nível Supervisor/ADM pode editá-la.")
		}
		return ordens.Transicao{Acao: "Editada", Obs: fmt.Sprintf("Prioridade %d (%s)", prio, ordens.Prioridades[prio]),
			Campos: map[string]any{"classe_servico": classe, "descricao": descr, "prioridade": prio, "destinos": destinos},
			Texto:  "OS {codigo} atualizada.", Log: "Editou a OS {codigo}."}, nil
	})
}

func (a *App) osExcluir(c *rpc.Chamada) (rpc.Resultado, error) {
	var d dadosOS
	if err := c.Decodificar(&d); err != nil {
		return rpc.Resultado{}, err
	}
	cod, err := ordens.Excluir(c.Ctx(), a.DB, idDe(d.ID))
	if err != nil {
		return rpc.Resultado{}, err
	}
	a.mudou()
	a.auditar(c.Ctx(), c.Sessao.Nome, "OS_EXCLUSAO", "Excluiu a OS "+cod+".")
	l, err := a.listaOS(c)
	return rpc.Resultado{Dados: l, Mensagem: "OS " + cod + " excluída."}, err
}

// ----------------------------------------------------------------- Recorrentes

func (a *App) listaRec(ctx context.Context) ([]view.M, error) {
	l, err := ordens.ListarRecorrentes(ctx, a.DB, false)
	return view.Recorrentes(l), err
}

func (a *App) recListar(c *rpc.Chamada) (rpc.Resultado, error) {
	l, err := a.listaRec(c.Ctx())
	return rpc.Resultado{Dados: l}, err
}

func (a *App) recSalvar(c *rpc.Chamada) (rpc.Resultado, error) {
	var d struct {
		ID            any       `json:"id"`
		Nome          any       `json:"nome"`
		ClasseServico any       `json:"classeServico"`
		Descricao     any       `json:"descricao"`
		Prioridade    any       `json:"prioridade"`
		Destinos      []string  `json:"destinos"`
		Horarios      []string  `json:"horarios"`
		Dias          []float64 `json:"dias"`
		Ativo         *bool     `json:"ativo"`
	}
	if err := c.Decodificar(&d); err != nil {
		return rpc.Resultado{}, err
	}
	ativo := d.Ativo == nil || *d.Ativo
	id := idDe(d.ID)
	nome, horarios, err := ordens.SalvarRecorrente(c.Ctx(), a.DB, ordens.DadosRec{ID: id, Nome: d.Nome, Classe: d.ClasseServico, Descricao: d.Descricao,
		Prioridade: d.Prioridade, Destinos: d.Destinos, Horarios: d.Horarios, Dias: d.Dias, Ativo: ativo}, ordens.Autor{Nome: c.Sessao.Nome, Cargo: c.Sessao.Cargo})
	if err != nil {
		return rpc.Resultado{}, err
	}
	verbo, msg := "Criou", "OS recorrente criada. Ela abrirá nos horários definidos."
	if id > 0 {
		verbo, msg = "Alterou", "OS recorrente atualizada."
	}
	a.auditar(c.Ctx(), c.Sessao.Nome, "OS_RECORRENTE", fmt.Sprintf("%s a OS recorrente \"%s\" (%s).", verbo, nome, strings.Join(horarios, ", ")))
	l, err := a.listaRec(c.Ctx())
	return rpc.Resultado{Dados: l, Mensagem: msg}, err
}

func (a *App) recAlternar(c *rpc.Chamada) (rpc.Resultado, error) {
	var d dadosOS
	if err := c.Decodificar(&d); err != nil {
		return rpc.Resultado{}, err
	}
	nome, ativo, err := ordens.AlternarRecorrente(c.Ctx(), a.DB, idDe(d.ID))
	if err != nil {
		return rpc.Resultado{}, err
	}
	verbo, msg := "Pausou", "OS recorrente pausada."
	if ativo {
		verbo, msg = "Ativou", "OS recorrente ativada."
	}
	a.auditar(c.Ctx(), c.Sessao.Nome, "OS_RECORRENTE", verbo+" a OS recorrente \""+nome+"\".")
	l, err := a.listaRec(c.Ctx())
	return rpc.Resultado{Dados: l, Mensagem: msg}, err
}

func (a *App) recExcluir(c *rpc.Chamada) (rpc.Resultado, error) {
	var d dadosOS
	if err := c.Decodificar(&d); err != nil {
		return rpc.Resultado{}, err
	}
	nome, err := ordens.ExcluirRecorrente(c.Ctx(), a.DB, idDe(d.ID))
	if err != nil {
		return rpc.Resultado{}, err
	}
	a.auditar(c.Ctx(), c.Sessao.Nome, "OS_RECORRENTE", "Excluiu a OS recorrente \""+nome+"\". (As OS já abertas permanecem.)")
	l, err := a.listaRec(c.Ctx())
	return rpc.Resultado{Dados: l, Mensagem: "OS recorrente excluída. As OS já abertas por ela foram mantidas."}, err
}

func (a *App) recAbrirAgora(c *rpc.Chamada) (rpc.Resultado, error) {
	var d dadosOS
	if err := c.Decodificar(&d); err != nil {
		return rpc.Resultado{}, err
	}
	ctx := c.Ctx()
	m, err := ordens.BuscarRecorrente(ctx, a.DB, idDe(d.ID))
	if err != nil {
		return rpc.Resultado{}, err
	}
	cod, _, err := ordens.Abrir(ctx, a.DB, ordens.Autor{Nome: m.CriadoPor, Cargo: m.CriadoCargo},
		ordens.Dados{Classe: m.Classe, Descricao: m.Descricao, Prioridade: m.Prioridade, Destinos: m.Destinos},
		&ordens.Recorrencia{ID: m.ID, Nome: m.Nome, Rotulo: "Manual"})
	if err != nil {
		return rpc.Resultado{}, err
	}
	a.mudou()
	a.Notif.Notificar(ctx, notificacoes.Evento{Tipo: "os_recorrente", Titulo: "OS recorrente: " + m.Nome, Autor: c.Sessao.Nome, Destinos: m.Destinos,
		Prioridade: notificacoes.PrioridadePush(m.Prioridade), Corpo: "Aberta manualmente por " + c.Sessao.Nome + " (" + cod + ") · " + m.Classe, Tags: []string{"alarm_clock"}})
	a.auditar(ctx, c.Sessao.Nome, "OS_RECORRENTE", "Abriu manualmente a OS "+cod+" do modelo \""+m.Nome+"\".")
	l, err := a.listaRec(ctx)
	return rpc.Resultado{Dados: l, Mensagem: "OS " + cod + " aberta agora a partir de \"" + m.Nome + "\"."}, err
}

// No Google Cloud o agendamento é do Cloud Scheduler (Terraform). As rotas permanecem para o front não mudar.
func (a *App) recInstalarGatilho(c *rpc.Chamada) (rpc.Resultado, error) {
	return rpc.Resultado{Dados: view.M{"gatilho": true}, Mensagem: "O agendamento é gerenciado pelo Cloud Scheduler: as OS recorrentes são verificadas a cada 5 minutos."}, nil
}

func (a *App) recStatusGatilho(c *rpc.Chamada) (rpc.Resultado, error) {
	return rpc.Resultado{Dados: view.M{"gatilho": true}}, nil
}

func (a *App) avisarRecorrentes(ctx context.Context, criadas []ordens.Gerada) {
	for _, g := range criadas {
		a.Notif.Notificar(ctx, notificacoes.Evento{Tipo: "os_recorrente", Titulo: "OS recorrente: " + g.Modelo, Destinos: g.Destinos,
			Prioridade: notificacoes.PrioridadePush(g.Prioridade), Corpo: "Aberta automaticamente às " + g.Horario + " (" + g.Codigo + ") · " + g.Classe, Tags: []string{"alarm_clock"}})
	}
}

// ----------------------------------------------------------------- Comentários

func (a *App) osComentarios(c *rpc.Chamada) (rpc.Resultado, error) {
	var d struct {
		ID any `json:"id"`
	}
	if err := c.Decodificar(&d); err != nil {
		return rpc.Resultado{}, err
	}
	o, err := ordens.Buscar(c.Ctx(), a.DB, idDe(d.ID), modelSessao(c.Sessao))
	if err != nil {
		return rpc.Resultado{}, err
	}
	l, err := ordens.Comentarios(c.Ctx(), a.DB, o.ID)
	return rpc.Resultado{Dados: view.ComentariosOS(l)}, err
}

// osComentar grava o comentário e avisa quem abriu a OS (aviso pessoal: sino, navegador e push).
func (a *App) osComentar(c *rpc.Chamada) (rpc.Resultado, error) {
	var d struct {
		ID    any    `json:"id"`
		Texto string `json:"texto"`
	}
	if err := c.Decodificar(&d); err != nil {
		return rpc.Resultado{}, err
	}
	ctx := c.Ctx()
	o, err := ordens.Buscar(ctx, a.DB, idDe(d.ID), modelSessao(c.Sessao))
	if err != nil {
		return rpc.Resultado{}, err
	}
	if err := ordens.Comentar(ctx, a.DB, o.ID, c.Sessao.Nome, d.Texto); err != nil {
		return rpc.Resultado{}, err
	}
	a.auditar(ctx, c.Sessao.Nome, "OS_COMENTARIO", fmt.Sprintf("Comentou na OS %s: %s", o.Codigo, strings.TrimSpace(d.Texto)))
	if o.SolicitanteNome != "" && o.SolicitanteNome != c.Sessao.Nome {
		a.Notif.Notificar(ctx, notificacoes.Evento{Tipo: "os_comentario", Titulo: "Comentário na sua OS " + o.Codigo,
			Corpo: c.Sessao.Nome + ": " + strings.TrimSpace(d.Texto), Autor: c.Sessao.Nome,
			Destinos: []string{"@" + o.SolicitanteNome}, Prioridade: 3, Tags: []string{"speech_balloon"}})
	}
	l, err := ordens.Comentarios(ctx, a.DB, o.ID)
	return rpc.Resultado{Dados: view.ComentariosOS(l), Mensagem: "Comentário enviado."}, err
}
