package controller

import (
	"fmt"
	"strings"

	"scoaci/internal/model/caixas"
	"scoaci/internal/model/erros"
	"scoaci/internal/model/mapa"
	"scoaci/internal/rpc"
	"scoaci/internal/view"
)

// Mapa do arquivo: todos veem a planta e as caixas de cada estante; só ADM define os setores de cada estante.
func (a *App) registrarMapa(api *rpc.Servidor) {
	api.RegistrarRota("mapa.carregar", rpc.Rota{Fn: a.mapaCarregar})
	api.RegistrarRota("mapa.salvar", rpc.Rota{Fn: a.mapaSalvar, SoAdmin: true})
}

type dadosMapa struct {
	Andar   int    `json:"andar"`
	Posicao string `json:"posicao"`
	Setores []struct {
		ID    any    `json:"id"`
		Sigla string `json:"sigla"`
	} `json:"setores"`
}

func andarValido(n int) (int, error) {
	if n == 0 {
		n = 1
	}
	if _, ok := mapa.Posicoes[n]; !ok {
		return 0, erros.Novo(erros.DadosInvalidos, "Andar inválido.")
	}
	return n, nil
}

func (a *App) mapaCarregar(c *rpc.Chamada) (rpc.Resultado, error) {
	var d dadosMapa
	if err := c.Decodificar(&d); err != nil {
		return rpc.Resultado{}, err
	}
	andar, err := andarValido(d.Andar)
	if err != nil {
		return rpc.Resultado{}, err
	}
	at, err := mapa.Atribuicoes(c.Ctx(), a.DB, andar)
	if err != nil {
		return rpc.Resultado{}, err
	}
	setores, err := caixas.Setores(c.Ctx(), a.DB)
	if err != nil {
		return rpc.Resultado{}, err
	}
	return rpc.Resultado{Dados: view.Mapa(andar, at, setores)}, nil
}

func (a *App) mapaSalvar(c *rpc.Chamada) (rpc.Resultado, error) {
	var d dadosMapa
	if err := c.Decodificar(&d); err != nil {
		return rpc.Resultado{}, err
	}
	andar, err := andarValido(d.Andar)
	if err != nil {
		return rpc.Resultado{}, err
	}
	itens := make([]mapa.Item, 0, len(d.Setores))
	siglas := make([]string, 0, len(d.Setores))
	for _, s := range d.Setores {
		itens = append(itens, mapa.Item{SetorID: int(idDe(s.ID)), Sigla: s.Sigla})
		siglas = append(siglas, strings.ToUpper(strings.TrimSpace(s.Sigla)))
	}
	if err := mapa.Salvar(c.Ctx(), a.DB, andar, d.Posicao, itens); err != nil {
		return rpc.Resultado{}, err
	}
	a.mudou()
	desc := "sem setor"
	if len(siglas) > 0 {
		desc = strings.Join(siglas, " / ")
	}
	a.auditar(c.Ctx(), c.Sessao.Nome, "MAPA_EDICAO", fmt.Sprintf("Estante %s do %dº andar: %s.", strings.ToUpper(d.Posicao), andar, desc))
	return rpc.Resultado{Mensagem: "Estante atualizada."}, nil
}
