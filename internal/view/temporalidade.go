package view

import (
	"scoaci/internal/model/comum"
	"scoaci/internal/model/temporalidade"
)

// TTCaso: caso da memória do assistente, como a tela do arquivista mostra.
func TTCaso(c temporalidade.Caso) M {
	return M{
		"id": c.ID, "descricao": c.Descricao,
		"codSugerido": c.CodSugerido, "tipologiaSugerida": c.TipologiaSugerida,
		"codCorreto": c.CodCorreto, "tipologiaCorreta": c.TipologiaCorreta,
		"codFinal": c.CodFinal(), "tipologiaFinal": c.TipologiaFinal(),
		"resultado": c.Resultado, "motivo": c.Motivo, "status": c.Status,
		"revisar": c.Revisar, "revisarMotivo": c.RevisarMotivo,
		"origemId": c.OrigemID, "confirmacoes": c.Confirmacoes,
		"marcadoPor": c.MarcadoPor, "marcadoEm": comum.FmtTs(c.MarcadoEm),
		"revisadoPor": c.RevisadoPor, "revisadoEm": fmtTsP(c),
	}
}

func fmtTsP(c temporalidade.Caso) string {
	if c.RevisadoEm == nil {
		return ""
	}
	return comum.FmtTs(*c.RevisadoEm)
}

func TTCasos(casos []temporalidade.Caso, contagens map[string]int) M {
	lista := make([]M, 0, len(casos))
	for _, c := range casos {
		lista = append(lista, TTCaso(c))
	}
	return M{"casos": lista, "contagens": contagens}
}
