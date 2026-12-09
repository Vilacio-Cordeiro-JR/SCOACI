// Package mapa guarda quais setores ficam em cada estante da planta do arquivo.
// O desenho (posição e tamanho das estantes) é fixo e fica no front; aqui só as atribuições.
package mapa

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"unicode"

	"scoaci/internal/model/erros"
	"scoaci/internal/platform/database"
)

// MaxSetoresPorEstante: cada estante da planta comporta 1 ou 2 setores.
const MaxSetoresPorEstante = 2

// Posicoes válidas por andar: precisam bater com o desenho do front (ScriptMapa, MAPA_ANDARES).
var Posicoes = map[int][]string{
	1: {
		"a01", "a02", // ao lado da salinha do arquivo
		"m01", "m02", "m03", "m04", "m05", "m06", // bloco do meio (2 verticais + 4 horizontais)
		"c01",                                                                              // estante central comprida
		"r01",                                                                              // ao lado do RH
		"d01", "d02", "d03", "d04", "d05", "d06", "d07", "d08", "d09", "d10", "d11", "d12", // bloco dos corredores
	},
	2: {
		"p01", "p02", "p03", // estantes de parede (esquerda, fundo, direita)
		"u01", "u02", "u03", // estantes em U
		"v01", "v02", // estantes avulsas ao lado dos U
		"e01", "e02", "e03", "e04", "e05", "e06", // coluna da esquerda
		"f01", "f02", "f03", "f04", "f05", "f06", "f07", "f08", "f09", "f10", // coluna da direita
	},
}

func valida(andar int, posicao string) bool {
	for _, p := range Posicoes[andar] {
		if p == posicao {
			return true
		}
	}
	return false
}

// Item: setor colocado numa estante, com a sigla que aparece no mapa.
type Item struct {
	SetorID int
	Sigla   string
}

// Atribuicoes devolve, para cada estante do andar, os ids dos setores na ordem (1º, 2º).
func Atribuicoes(ctx context.Context, ex database.Executor, andar int) (map[string][]int, error) {
	rows, err := ex.QueryContext(ctx, `SELECT posicao, setor_id FROM mapa_posicoes WHERE andar = $1 ORDER BY posicao, ordem`, andar)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string][]int{}
	for rows.Next() {
		var p string
		var id int
		if err := rows.Scan(&p, &id); err != nil {
			return nil, err
		}
		out[p] = append(out[p], id)
	}
	return out, rows.Err()
}

// SiglaPadrao sugere a sigla a partir do nome: iniciais das palavras + números (ex.: "Prateleira 07" → "P07").
func SiglaPadrao(nome string) string {
	var b strings.Builder
	for _, palavra := range strings.Fields(nome) {
		r := []rune(palavra)
		if unicode.IsDigit(r[0]) {
			b.WriteString(palavra)
		} else if unicode.IsLetter(r[0]) {
			b.WriteRune(unicode.ToUpper(r[0]))
		}
	}
	s := []rune(b.String())
	if len(s) > 10 {
		s = s[:10]
	}
	return string(s)
}

// NormalizarSigla: sem espaços nas pontas, maiúsculas, até 10 caracteres.
func NormalizarSigla(s string) (string, error) {
	s = strings.ToUpper(strings.TrimSpace(s))
	if len([]rune(s)) > 10 {
		return "", erros.Novo(erros.DadosInvalidos, "A sigla do setor tem no máximo 10 caracteres.")
	}
	return s, nil
}

// Salvar troca os setores de uma estante (lista vazia = estante sem setor) e grava as siglas nos setores.
func Salvar(ctx context.Context, db *sql.DB, andar int, posicao string, itens []Item) error {
	if !valida(andar, posicao) {
		return erros.Novo(erros.DadosInvalidos, "Estante inválida para este andar.")
	}
	if len(itens) > MaxSetoresPorEstante {
		return erros.Novof(erros.DadosInvalidos, "Cada estante comporta no máximo %d setores.", MaxSetoresPorEstante)
	}
	vistos := map[int]bool{}
	for i := range itens {
		if itens[i].SetorID <= 0 {
			return erros.Novo(erros.DadosInvalidos, "Escolha o setor.")
		}
		if vistos[itens[i].SetorID] {
			return erros.Novo(erros.DadosInvalidos, "O mesmo setor foi escolhido duas vezes.")
		}
		vistos[itens[i].SetorID] = true
		s, err := NormalizarSigla(itens[i].Sigla)
		if err != nil {
			return err
		}
		itens[i].Sigla = s
	}
	return database.Transacao(ctx, db, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `DELETE FROM mapa_posicoes WHERE andar = $1 AND posicao = $2`, andar, posicao); err != nil {
			return err
		}
		for i, it := range itens {
			var nome string
			err := tx.QueryRowContext(ctx, `SELECT nome::text FROM setores WHERE id = $1 FOR UPDATE`, it.SetorID).Scan(&nome)
			if err == sql.ErrNoRows {
				return erros.Novo(erros.NaoEncontrado, "Setor não encontrado. Recarregue a página.")
			}
			if err != nil {
				return err
			}
			sigla := it.Sigla
			if sigla == "" {
				sigla = SiglaPadrao(nome)
			}
			if _, err := tx.ExecContext(ctx, `UPDATE setores SET sigla = nullif($2, '') WHERE id = $1`, it.SetorID, sigla); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO mapa_posicoes (andar, posicao, ordem, setor_id) VALUES ($1, $2, $3, $4)`,
				andar, posicao, i+1, it.SetorID); err != nil {
				return fmt.Errorf("gravar estante: %w", err)
			}
		}
		return nil
	})
}
