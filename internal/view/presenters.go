package view

import (
	"fmt"
	"strconv"
	"time"

	"scoaci/internal/model/acesso"
	"scoaci/internal/model/comum"
	"scoaci/internal/model/dashboard"
	"scoaci/internal/model/notificacoes"
	"scoaci/internal/model/ordens"
	"scoaci/internal/model/pendencias"
	"scoaci/internal/model/perdidos"
)

// M é um objeto JSON. Os nomes de campos seguem EXATAMENTE os do Apps Script (o front depende deles).
type M = map[string]any

func caixa(c *int) any {
	if c == nil {
		return nil
	}
	return *c
}

func numero(n int64) string { return strconv.FormatInt(n, 10) }

// ----------------------------------------------------------------- Acesso

func Cargos(cs []acesso.Cargo) []M {
	out := make([]M, 0, len(cs))
	for _, c := range cs {
		out = append(out, M{"nome": c.Nome, "peso": c.Peso, "sistema": c.Sistema})
	}
	return out
}

func Usuarios(us []acesso.Usuario) []M {
	out := make([]M, 0, len(us))
	for _, u := range us {
		out = append(out, M{"linha": u.ID, "nome": u.Nome, "cargo": u.Cargo, "adulterado": false})
	}
	return out
}

// ----------------------------------------------------------------- Pendências

func ItemFila(r pendencias.Registro, comSolicitante bool) M {
	m := M{"id": r.ID, "ts": comum.ISO(r.CriadoEm), "dataHora": comum.FmtTs(r.CriadoEm), "numeroProcesso": numero(r.Numero),
		"anoProcesso": r.Ano, "caixa": caixa(r.Caixa), "pedidoVezes": r.PedidoVezes}
	if comSolicitante {
		m["solicitante"] = r.Registrado
	}
	if u := r.UltimoDesarq; u != nil {
		m["ultimoDesarquivo"] = M{"dias": u.Dias, "quando": pendencias.QuandoDias(u.Dias), "data": comum.FmtTs(u.Em),
			"por": u.Por, "recente": u.Dias <= pendencias.DiasDesarquivoRecente}
	}
	return m
}

func Concluidos(l []pendencias.Registro, total int) M {
	lista := make([]M, 0, len(l))
	for _, r := range l {
		quando := r.CriadoEm
		if r.AtendidoEm != nil {
			quando = *r.AtendidoEm
		}
		nome := r.AtendidoPor
		if nome == "" {
			nome = r.Registrado
		}
		if nome == "" {
			nome = "Sistema"
		}
		lista = append(lista, M{"id": r.ID, "dataHora": comum.FmtTs(quando), "nome": nome, "numeroProcesso": numero(r.Numero),
			"anoProcesso": r.Ano, "caixa": caixa(r.Caixa), "pedidoVezes": r.PedidoVezes})
	}
	return M{"lista": lista, "total": total, "limite": comum.LimiteLista}
}

// ----------------------------------------------------------------- Perdidos

func ResumoPerdido(b perdidos.Busca) M {
	var anterior any
	if b.Anterior != nil {
		anterior = M{"status": perdidos.Rotulo[b.Anterior.Status], "data": comum.FmtDia(b.Anterior.Fim), "caixa": caixa(b.Anterior.Caixa)}
	}
	return M{"id": b.ID, "numeroProcesso": numero(b.Numero), "anoProcesso": b.Ano, "caixaOrigem": b.CaixaOrigem,
		"status": perdidos.Rotulo[b.Status], "totalPlano": b.TotalPlano, "verificadas": b.Verificadas, "registradoPor": b.RegistradoPor,
		"registradoEm": comum.FmtTs(b.CriadoEm), "ts": comum.ISO(b.CriadoEm), "caixaEncontrada": caixa(b.CaixaEncontrada),
		"requisitadoVezes": b.RequisitadoVezes, "buscaAnterior": anterior,
		"reprocuras": b.Reprocuras, "reprocuradoEm": fmtTsPtr(b.ReprocuradoEm), "reprocuradoPor": b.ReprocuradoPor}
}

func fmtTsPtr(t *time.Time) string {
	if t == nil {
		return ""
	}
	return comum.FmtTs(*t)
}

func ResumosPerdidos(l []perdidos.Busca) []M {
	out := make([]M, 0, len(l))
	for _, b := range l {
		out = append(out, ResumoPerdido(b))
	}
	return out
}

func DetalhePerdido(d *perdidos.Detalhe) M {
	r := ResumoPerdido(d.Busca)
	feitas := map[int]bool{}
	achou := map[int]bool{}
	for _, v := range d.Historico {
		feitas[v.Caixa] = true
		achou[v.Caixa] = v.Encontrado
	}
	v2 := d.PlanoVersao >= 2
	sequencial := d.CaixaOrigem == 0
	pops := []int{1, 2, 3}
	if v2 {
		pops = append(pops, 4)
	}
	etapas := make([]M, 0, len(pops))
	for _, n := range pops {
		caixas := make([]M, 0, len(d.Plano[n]))
		nFeitas := 0
		for _, c := range d.Plano[n] {
			estado := "pendente"
			if feitas[c.Caixa] {
				nFeitas++
				estado = "vazio"
				if achou[c.Caixa] {
					estado = "encontrado"
				}
			}
			caixas = append(caixas, M{"caixa": c.Caixa, "motivo": c.Motivo, "manual": c.Manual, "estado": estado})
		}
		desativado := v2 && sequencial && (n == 2 || n == 3)
		aviso := ""
		if desativado {
			aviso = "Não se aplica a caixa sequencial (0): não há numeração para permutar ou variar."
		}
		titulo := perdidos.TitulosV1[n]
		if v2 {
			titulo = perdidos.TitulosPOP[n]
		}
		etapas = append(etapas, M{"etapa": n, "titulo": titulo, "total": len(caixas), "feitas": nFeitas, "caixas": caixas,
			"desativado": desativado, "aviso": aviso, "permiteAdicionar": v2 && n == 4})
	}
	hist := make([]M, 0, len(d.Historico))
	for _, v := range d.Historico {
		res := perdidos.ResVazio
		if v.Encontrado {
			res = perdidos.ResAchou
		}
		hist = append(hist, M{"dataHora": comum.FmtTs(v.Em), "operador": v.Operador, "etapa": v.Etapa, "caixa": v.Caixa, "resultado": res})
	}
	r["raio"] = d.Raio
	r["planoVersao"] = d.PlanoVersao
	r["etapas"] = etapas
	r["historico"] = hist
	return r
}

// ----------------------------------------------------------------- OS

func isoP(t *time.Time) string {
	if t == nil {
		return ""
	}
	return comum.ISO(*t)
}

func OS(o ordens.OS) M {
	hist := make([]M, 0, len(o.Historico))
	for _, e := range o.Historico {
		hist = append(hist, M{"ts": comum.ISO(e.TS), "usuario": e.Usuario, "acao": e.Acao, "de": e.De, "para": e.Para, "obs": e.Obs})
	}
	var pos any
	if o.PosicaoFila > 0 {
		pos = o.PosicaoFila
	}
	recID := any("")
	if o.RecorrenteID > 0 {
		recID = o.RecorrenteID
	}
	destinos := o.Destinos
	if destinos == nil {
		destinos = []string{}
	}
	return M{"id": idTexto(o.ID), "codigo": o.Codigo, "sequencial": o.Sequencial, "classeServico": o.Classe, "descricao": o.Descricao,
		"prioridade": ordens.Prioridades[o.Prioridade], "prioridadeValor": o.Prioridade, "status": ordens.Rotulo[o.Status],
		"solicitanteNome": o.SolicitanteNome, "solicitanteCargo": o.SolicitanteCargo, "solicitantePeso": o.SolicitantePeso,
		"criadoEm": comum.ISO(o.CriadoEm), "atualizadoEm": comum.ISO(o.AtualizadoEm),
		"atendidoPor": o.AtendidoPor, "atendidoEm": isoP(o.AtendidoEm),
		"agendadoPara": isoP(o.AgendadoPara), "agendadoPor": o.AgendadoPor, "agendadoObs": o.AgendadoObs,
		"recusadoPor": o.RecusadoPor, "recusadoEm": isoP(o.RecusadoEm), "justificativaRecusa": o.Justificativa,
		"concluidoPor": o.ConcluidoPor, "concluidoEm": isoP(o.ConcluidoEm), "destinos": destinos,
		"recorrenteId": recID, "recorrenteNome": o.RecorrenteNome, "ocorrencia": o.Ocorrencia, "recorrente": o.RecorrenteID > 0,
		"historico": hist, "podeAgir": o.PodeAgir, "posicaoFila": pos, "comentarios": o.Comentarios}
}

func ListaOS(l []ordens.OS) []M {
	out := make([]M, 0, len(l))
	for _, o := range l {
		out = append(out, OS(o))
	}
	return out
}

func Recorrentes(l []ordens.Recorrente) []M {
	out := make([]M, 0, len(l))
	for _, r := range l {
		dias := r.Dias
		if dias == nil {
			dias = []int{}
		}
		out = append(out, M{"id": idTexto(r.ID), "nome": r.Nome, "classeServico": r.Classe, "descricao": r.Descricao,
			"prioridadeValor": r.Prioridade, "prioridade": ordens.Prioridades[r.Prioridade], "destinos": r.Destinos, "horarios": r.Horarios,
			"dias": dias, "ativo": r.Ativo, "criadoPor": r.CriadoPor, "criadoEm": comum.ISO(r.CriadoEm), "ativoDesde": comum.ISO(r.AtivoDesde),
			"ultimaGeracaoEm": isoP(r.UltimaGeracao), "ultimaOcorrencia": r.UltimaOcorrencia})
	}
	return out
}

// ----------------------------------------------------------------- Dashboard

func Dashboard(d *dashboard.Dados, s *acesso.Sessao) M {
	labels, rearq, desarq := []string{}, []int{}, []int{}
	for _, c := range d.PorDia {
		labels = append(labels, comum.FmtDia(c.Dia))
		rearq = append(rearq, c.Rearquivo)
		desarq = append(desarq, c.Desarquivo)
	}
	pend := make([]M, 0, len(d.FilaRearquivo))
	for _, r := range d.FilaRearquivo {
		pend = append(pend, ItemFila(r, true))
	}
	pet := make([]M, 0, len(d.FilaDesarquivo))
	for _, r := range d.FilaDesarquivo {
		pet = append(pet, ItemFila(r, true))
	}
	gl, gr, ge, gs := []string{}, []int{}, []int{}, []int{}
	for _, g := range d.GraficoPerdidos {
		gl = append(gl, comum.FmtDia(g.Dia))
		gr = append(gr, g.Registrados)
		ge = append(ge, g.Encontrados)
		gs = append(gs, g.Esgotados)
	}
	return M{
		"totalRearquivados":    d.TotalRearquivados,
		"totalDesarquivados":   d.TotalDesarquivados,
		"totalPendentes":       len(d.FilaRearquivo),
		"podeRearquivarTodos":  s != nil && (s.Admin || s.Peso >= 2),
		"grafico":              M{"labels": labels, "valores": rearq},
		"graficoDesarquivados": M{"labels": labels, "valores": desarq},
		"pendentes":            pend,
		"peticoes":             pet,
		"perdidos":             ResumosPerdidos(d.Perdidos),
		"graficoPerdidos":      M{"labels": gl, "registrados": gr, "encontrados": ge, "esgotados": gs},
		"os":                   ResumoOS(d.OSAbertas, s),
	}
}

func ResumoOS(abertas []ordens.OS, s *acesso.Sessao) M {
	l := ordens.ParaSessao(abertas, s)
	top := l
	if len(top) > 10 {
		top = top[:10]
	}
	return M{"totalAbertas": len(l), "lista": ListaOS(top)}
}

// ----------------------------------------------------------------- Notificações

func Notificacao(n notificacoes.Notificacao) M {
	return M{"id": fmt.Sprintf("NT_%d", n.ID), "tipo": n.Tipo, "titulo": n.Titulo, "corpo": n.Corpo, "autor": n.Autor,
		"criadoEm": comum.ISO(n.CriadoEm), "quando": comum.FmtTs(n.CriadoEm)}
}

func Sincronizacao(pend []notificacoes.Notificacao, abertas []ordens.OS, s *acesso.Sessao, pushAtivo bool) M {
	ps := make([]M, 0, len(pend))
	for _, n := range pend {
		ps = append(ps, Notificacao(n))
	}
	emAt := []M{}
	for _, o := range ordens.ParaSessao(abertas, s) {
		if o.Status == ordens.Andamento {
			emAt = append(emAt, M{"id": idTexto(o.ID), "codigo": o.Codigo, "classeServico": o.Classe, "atendidoPor": o.AtendidoPor, "atendidoEm": isoP(o.AtendidoEm)})
		}
	}
	return M{"pendentes": ps, "emAtendimento": emAt, "push": M{"ativo": pushAtivo}, "agora": comum.ISO(comum.Agora())}
}

func PushInfo(i notificacoes.InfoPush) M {
	return M{"ativo": i.Ativo, "topico": i.Topico, "servidor": i.Servidor}
}

func ComentariosOS(l []ordens.Comentario) []M {
	out := make([]M, 0, len(l))
	for _, c := range l {
		out = append(out, M{"id": c.ID, "usuario": c.Usuario, "texto": c.Texto, "ts": comum.ISO(c.CriadoEm)})
	}
	return out
}

// idTexto: ids de OS e recorrentes vão como texto, igual aos ids do Firestore no sistema antigo. O front
// compara ids com === e repassa-os entre aspas no onclick ('123'); como número, nada abria nem agia.
func idTexto(id int64) string { return strconv.FormatInt(id, 10) }
