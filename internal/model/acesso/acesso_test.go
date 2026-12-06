package acesso_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"testing"

	"scoaci/internal/model/acesso"
	"scoaci/internal/model/erros"
	"scoaci/internal/testsupport"
)

var ctx = context.Background()

func TestSenhaPBKDF2ELegados(t *testing.T) {
	h, err := acesso.HashSenha("segredo")
	if err != nil || !strings.HasPrefix(h, "pbkdf2_sha256$600000$") {
		t.Fatalf("hash: %s %v", h, err)
	}
	if !acesso.ConferirSenha("segredo", h, "pbkdf2_sha256", "") || acesso.ConferirSenha("errada", h, "pbkdf2_sha256", "") {
		t.Fatal("conferência PBKDF2")
	}
	s := sha256.Sum256([]byte("sal:1234"))
	if !acesso.ConferirSenha("1234", hex.EncodeToString(s[:]), "legado_sha256_salt", "sal") {
		t.Fatal("legado do GAS com salt")
	}
	s2 := sha256.Sum256([]byte("1234"))
	if !acesso.ConferirSenha("1234", strings.ToUpper(hex.EncodeToString(s2[:])), "legado_sha256", "") {
		t.Fatal("legado sem salt")
	}
	if acesso.ConferirSenha("x", "lixo", "pbkdf2_sha256", "") || acesso.ConferirSenha("x", h, "md5", "") {
		t.Fatal("formatos inválidos devem falhar")
	}
}

func TestAdminPadraoLoginEBloqueio(t *testing.T) {
	db := testsupport.Banco(t)
	if err := acesso.GarantirAdminPadrao(ctx, db); err != nil {
		t.Fatal(err)
	}
	if err := acesso.GarantirAdminPadrao(ctx, db); err != nil { // idempotente
		t.Fatal(err)
	}
	u, err := acesso.Autenticar(ctx, db, "  administrador ", "1234") // nome sem diferenciar maiúsculas
	if err != nil || u.Cargo != "ADM" || !u.Admin {
		t.Fatalf("login padrão: %+v %v", u, err)
	}
	for i := 0; i < acesso.MaxTentativas; i++ {
		if _, err := acesso.Autenticar(ctx, db, "Administrador", "errada"); erros.Como(err).Codigo != erros.Credenciais {
			t.Fatalf("tentativa %d: %v", i, err)
		}
	}
	if _, err := acesso.Autenticar(ctx, db, "Administrador", "1234"); erros.Como(err).Codigo != erros.Bloqueado {
		t.Fatalf("após 5 erros deve bloquear MESMO com a senha certa: %v", err)
	}
	if _, err := acesso.Autenticar(ctx, db, "Ninguem", "x"); erros.Como(err).Codigo != erros.Credenciais {
		t.Fatal("usuário inexistente = mesma mensagem (não revela quem existe)")
	}
}

func TestHashLegadoConvertidoNoLogin(t *testing.T) {
	db := testsupport.Banco(t)
	s := sha256.Sum256([]byte("abc:minhasenha"))
	if _, err := db.Exec(`INSERT INTO usuarios (nome, cargo_id, senha_hash, senha_algoritmo, senha_salt_legado)
		SELECT 'Legado', id, $1, 'legado_sha256_salt', 'abc' FROM cargos WHERE nome='ADM'`, hex.EncodeToString(s[:])); err != nil {
		t.Fatal(err)
	}
	if _, err := acesso.Autenticar(ctx, db, "Legado", "minhasenha"); err != nil {
		t.Fatal(err)
	}
	var alg string
	_ = db.QueryRow(`SELECT senha_algoritmo FROM usuarios WHERE nome='Legado'`).Scan(&alg)
	if alg != "pbkdf2_sha256" {
		t.Fatalf("hash legado deveria virar PBKDF2: %s", alg)
	}
}

func TestSessaoDerrubadaAoTrocarSenhaEExpiracao(t *testing.T) {
	db := testsupport.Banco(t)
	adm := testsupport.CriarUsuario(t, db, "Chefe", "ADM", "senha1")
	u := testsupport.CriarUsuario(t, db, "Ana", "Operador", "senha1")
	token, _, err := acesso.CriarSessao(ctx, db, u, false, "10.0.0.1", "teste")
	if err != nil {
		t.Fatal(err)
	}
	if s, _ := acesso.ValidarSessao(ctx, db, token); s == nil || s.Nome != "Ana" || s.Admin {
		t.Fatalf("sessão válida: %+v", s)
	}
	if s, _ := acesso.ValidarSessao(ctx, db, strings.Repeat("0", 64)); s != nil {
		t.Fatal("token falso aceito")
	}
	if _, err := acesso.SalvarUsuario(ctx, db, acesso.DadosUsuario{ID: u.ID, Nome: "Ana", Cargo: "Operador", Senha: "nova123"}); err != nil {
		t.Fatal(err)
	}
	if s, _ := acesso.ValidarSessao(ctx, db, token); s != nil {
		t.Fatal("trocar a senha deve derrubar as sessões abertas")
	}
	t2, _, _ := acesso.CriarSessao(ctx, db, adm, false, "", "")
	_, _ = db.Exec(`UPDATE sessoes SET expira_em = now() - interval '1 minute'`)
	if s, _ := acesso.ValidarSessao(ctx, db, t2); s != nil {
		t.Fatal("sessão expirada aceita")
	}
	if n, _ := acesso.LimparSessoesExpiradas(ctx, db); n < 1 {
		t.Fatal("limpeza de sessões")
	}
}

func TestRegrasDeUsuariosECargos(t *testing.T) {
	db := testsupport.Banco(t)
	adm := testsupport.CriarUsuario(t, db, "Chefe", "ADM", "senha1")
	if _, err := acesso.SalvarUsuario(ctx, db, acesso.DadosUsuario{Nome: "chefe", Cargo: "Operador", Senha: "abcd"}); erros.Como(err).Codigo != erros.Duplicado {
		t.Fatal("nome duplicado (sem diferenciar maiúsculas)")
	}
	if _, err := acesso.SalvarUsuario(ctx, db, acesso.DadosUsuario{Nome: "=CMD()", Cargo: "Operador", Senha: "abcd"}); erros.Como(err).Codigo != erros.DadosInvalidos {
		t.Fatal("injeção de fórmula no nome")
	}
	if _, err := acesso.SalvarUsuario(ctx, db, acesso.DadosUsuario{Nome: "X", Cargo: "Operador", Senha: "12"}); erros.Como(err).Codigo != erros.DadosInvalidos {
		t.Fatal("senha curta")
	}
	if _, err := acesso.SalvarUsuario(ctx, db, acesso.DadosUsuario{ID: adm.ID, Nome: "Chefe", Cargo: "Operador"}); erros.Como(err).Codigo != erros.RegraNegocio {
		t.Fatal("rebaixar o último ADM")
	}
	if err := acesso.ExcluirUsuario(ctx, db, adm.ID, "Chefe", "Outro"); erros.Como(err).Codigo != erros.RegraNegocio {
		t.Fatal("excluir o último ADM")
	}
	if err := acesso.ExcluirUsuario(ctx, db, adm.ID, "Chefe", "Chefe"); erros.Como(err).Codigo != erros.RegraNegocio {
		t.Fatal("excluir a si mesmo")
	}
	if err := acesso.ExcluirUsuario(ctx, db, adm.ID, "Outro nome", "Fulano"); erros.Como(err).Codigo != erros.Desatualizado {
		t.Fatal("lista desatualizada")
	}
	// cargos
	if criado, err := acesso.SalvarCargo(ctx, db, "  Digitalizador  ", 2, "Chefe"); err != nil || !criado {
		t.Fatal(err)
	}
	if _, err := acesso.SalvarCargo(ctx, db, "ADM", 1, "Chefe"); erros.Como(err).Codigo != erros.Duplicado {
		t.Fatal("cargo do sistema não pode ser alterado")
	}
	testsupport.CriarUsuario(t, db, "Dig", "Digitalizador", "abcd")
	if err := acesso.ExcluirCargo(ctx, db, "Digitalizador"); erros.Como(err).Codigo != erros.RegraNegocio {
		t.Fatal("cargo em uso")
	}
	if err := acesso.ExcluirCargo(ctx, db, "Operador"); erros.Como(err).Codigo != erros.RegraNegocio {
		t.Fatal("cargo do sistema não pode ser excluído")
	}
	cs, _ := acesso.ListarCargos(ctx, db)
	if len(cs) != 4 || cs[0].Nome != "Operador" || cs[2].Nome != "ADM" || cs[3].Nome != "Digitalizador" || cs[3].Admin {
		t.Fatalf("ordem/poder dos cargos: %+v", cs)
	}
	// poder administrativo é exclusivo do ADM de sistema (o banco também impede)
	if _, err := db.Exec(`UPDATE cargos SET administrativo = true WHERE nome = 'Digitalizador'`); err == nil {
		t.Fatal("o banco deveria recusar cargo criado com poder de ADM")
	}
	if _, err := acesso.ValidarDestinos(ctx, db, []string{"Inexistente"}); err == nil {
		t.Fatal("destino inexistente")
	}
}
