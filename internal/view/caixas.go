package view

import (
	"strings"

	"scoaci/internal/model/caixas"
)

func Setores(l []caixas.Setor) []M {
	out := make([]M, 0, len(l))
	for _, s := range l {
		var pasta any
		if s.PastaID != nil {
			pasta = *s.PastaID
		}
		faixas := make([][2]int, 0, len(s.Faixas))
		faixas = append(faixas, s.Faixas...)
		out = append(out, M{"id": s.ID, "nome": s.Nome, "grupo": s.Grupo, "sigla": s.Sigla, "pastaId": pasta, "pasta": s.Pasta,
			"total": s.Total, "perdidas": s.Perdidas, "faixas": faixas})
	}
	return out
}

func Pastas(l []caixas.Pasta) []M {
	out := make([]M, 0, len(l))
	for _, p := range l {
		out = append(out, M{"id": p.ID, "nome": p.Nome, "setores": p.Setores})
	}
	return out
}

func Caixa(c caixas.Caixa) M {
	var setor any
	if c.SetorID != nil {
		setor = *c.SetorID
	}
	return M{"numero": c.Numero, "setorId": setor, "setor": c.Setor, "assunto": c.Assunto, "localizacao": c.Localizacao,
		"observacao": c.Observacao, "perdida": c.Perdida, "perdidaEm": isoP(c.PerdidaEm), "perdidaPor": c.PerdidaPor,
		"processos": c.Processos}
}

func Caixas(l []caixas.Caixa) []M {
	out := make([]M, 0, len(l))
	for _, c := range l {
		out = append(out, Caixa(c))
	}
	return out
}

func DetalheCaixa(d caixas.Detalhe) M {
	m := Caixa(d.Caixa)
	procs := make([]M, 0, len(d.Lista))
	for _, p := range d.Lista {
		procs = append(procs, M{"id": p.ID, "numeroProcesso": numero(p.Numero), "anoProcesso": p.Ano,
			"pendencias": strings.Join(p.Pendencias, ", ")})
	}
	m["lista"] = procs
	sug := make([]M, 0, len(d.Sugestoes))
	for _, g := range d.Sugestoes {
		cx := make([]M, 0, len(g.Caixas))
		for _, s := range g.Caixas {
			cx = append(cx, M{"caixa": s.Caixa, "motivo": s.Motivo})
		}
		sug = append(sug, M{"pop": g.Pop, "titulo": g.Titulo, "caixas": cx})
	}
	m["sugestoes"] = sug
	return m
}

// Mapa: estantes do andar com os setores de cada uma (sigla, nome, total de caixas e faixas).
func Mapa(andar int, atribuicoes map[string][]int, setores []caixas.Setor) M {
	porID := map[int]M{}
	lista := Setores(setores)
	for _, s := range lista {
		porID[s["id"].(int)] = s
	}
	posicoes := M{}
	for p, ids := range atribuicoes {
		l := make([]M, 0, len(ids))
		for _, id := range ids {
			if s, ok := porID[id]; ok {
				l = append(l, s)
			}
		}
		posicoes[p] = l
	}
	return M{"andar": andar, "posicoes": posicoes, "setores": lista}
}
