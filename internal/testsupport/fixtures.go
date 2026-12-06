package testsupport

import (
	"context"
	"database/sql"
	"testing"

	"scoaci/internal/model/acesso"
)

// CriarUsuario cria um usuário com o cargo indicado e devolve o registro.
func CriarUsuario(t testing.TB, db *sql.DB, nome, cargo, senha string) *acesso.Usuario {
	t.Helper()
	ctx := context.Background()
	if _, err := acesso.SalvarUsuario(ctx, db, acesso.DadosUsuario{Nome: nome, Cargo: cargo, Senha: senha}); err != nil {
		t.Fatalf("criar usuário %s: %v", nome, err)
	}
	u, err := acesso.UsuarioPorNome(ctx, db, nome)
	if err != nil || u == nil {
		t.Fatalf("ler usuário %s: %v", nome, err)
	}
	return u
}

// Sessao devolve a sessão de modelo de um usuário.
func Sessao(u *acesso.Usuario) *acesso.Sessao {
	return &acesso.Sessao{UsuarioID: u.ID, Nome: u.Nome, Cargo: u.Cargo, Admin: u.Admin, Peso: u.Peso}
}
