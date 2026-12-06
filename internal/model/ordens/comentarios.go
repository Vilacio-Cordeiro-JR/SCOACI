package ordens

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"scoaci/internal/model/acesso"
	"scoaci/internal/model/erros"
	"scoaci/internal/platform/database"
)

const MaxComentario = 1000

type Comentario struct {
	ID       int64
	Usuario  string
	Texto    string
	CriadoEm time.Time
}

// Buscar lê uma OS (para comentar/ler comentários) e confere se a sessão pode vê-la.
func Buscar(ctx context.Context, ex database.Executor, id int64, s *acesso.Sessao) (OS, error) {
	o, err := scanOS(ex.QueryRowContext(ctx, selOS+` WHERE o.id = $1`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return o, erros.Novo(erros.NaoEncontrado, "Ordem de serviço não encontrada. Atualize a lista.")
	}
	if err != nil {
		return o, err
	}
	if !Visivel(o, s) {
		return o, erros.Novo(erros.SemPermissao, "Você não tem acesso a esta ordem de serviço.")
	}
	return o, nil
}

func Comentarios(ctx context.Context, ex database.Executor, osID int64) ([]Comentario, error) {
	rows, err := ex.QueryContext(ctx, `SELECT id, usuario, texto, criado_em FROM os_comentarios WHERE os_id = $1 ORDER BY id`, osID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Comentario{}
	for rows.Next() {
		var c Comentario
		if err := rows.Scan(&c.ID, &c.Usuario, &c.Texto, &c.CriadoEm); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// Comentar grava o comentário (1 a 1000 caracteres).
func Comentar(ctx context.Context, ex database.Executor, osID int64, usuario, texto string) error {
	texto = strings.TrimSpace(texto)
	if texto == "" {
		return erros.Novo(erros.DadosInvalidos, "Escreva o comentário.")
	}
	if len([]rune(texto)) > MaxComentario {
		return erros.Novof(erros.DadosInvalidos, "Comentário muito longo (máximo %d caracteres).", MaxComentario)
	}
	_, err := ex.ExecContext(ctx, `INSERT INTO os_comentarios (os_id, usuario, texto) VALUES ($1, $2, $3)`, osID, usuario, texto)
	return err
}
