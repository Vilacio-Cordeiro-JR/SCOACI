// Package dashboard agrega os indicadores (Dashboard.js do GAS) com consultas indexadas, sem varrer coleções.
// Cache curto em memória (15 s) compartilhado entre usuários: mesmo com muitos usuários, o banco recalcula poucas vezes por minuto.
package dashboard

import (
	"context"
	"sync"
	"time"

	"scoaci/internal/model/ordens"
	"scoaci/internal/model/pendencias"
	"scoaci/internal/model/perdidos"
	"scoaci/internal/platform/database"
)

type Dados struct {
	TotalRearquivados  int
	TotalDesarquivados int
	PorDia             []pendencias.ContagemDia
	FilaRearquivo      []pendencias.Registro
	FilaDesarquivo     []pendencias.Registro
	Perdidos           []perdidos.Busca
	GraficoPerdidos    []perdidos.DiaGrafico
	OSAbertas          []ordens.OS
}

type Cache struct {
	mu    sync.Mutex
	dados *Dados
	em    time.Time
	TTL   time.Duration
}

var Global = &Cache{TTL: 15 * time.Second}

// Invalidar: chamado após qualquer escrita que muda indicadores.
func (c *Cache) Invalidar() {
	c.mu.Lock()
	c.dados = nil
	c.mu.Unlock()
}

func (c *Cache) Obter(ctx context.Context, ex database.Executor) (*Dados, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.dados != nil && time.Since(c.em) < c.TTL {
		return c.dados, nil
	}
	d, err := Calcular(ctx, ex)
	if err != nil {
		return nil, err
	}
	c.dados, c.em = d, time.Now()
	return d, nil
}

func Calcular(ctx context.Context, ex database.Executor) (*Dados, error) {
	var d Dados
	var err error
	if d.TotalRearquivados, d.TotalDesarquivados, err = pendencias.Totais(ctx, ex); err != nil {
		return nil, err
	}
	if d.PorDia, err = pendencias.ConcluidosPorDia(ctx, ex); err != nil {
		return nil, err
	}
	if d.FilaRearquivo, err = pendencias.Fila(ctx, ex, pendencias.Rearquivo); err != nil {
		return nil, err
	}
	if d.FilaDesarquivo, err = pendencias.Fila(ctx, ex, pendencias.Desarquivo); err != nil {
		return nil, err
	}
	if d.Perdidos, err = perdidos.EmPesquisaOrdenados(ctx, ex); err != nil {
		return nil, err
	}
	if d.GraficoPerdidos, err = perdidos.Grafico(ctx, ex); err != nil {
		return nil, err
	}
	if d.OSAbertas, err = ordens.Abertas(ctx, ex); err != nil {
		return nil, err
	}
	return &d, nil
}
