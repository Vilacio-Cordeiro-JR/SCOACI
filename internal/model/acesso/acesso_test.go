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
	u, err := acesso.Autenticar(ctx, db, "  administrador ", "1234", "10.0.0.1") // nome sem diferenciar maiúsculas
	if err != nil || u.Cargo != "ADM" || !u.Admin {
		t.Fatalf("login padrão: %+v %v", u, err)
	}
	for i := 0; i < acesso.MaxTentativas; i++ {
		if _, err := acesso.Autenticar(ctx, db, "Administrador", "errada", "10.0.0.1"); erros.Como(err).Codigo != erros.Credenciais {
			t.Fatalf("tentativa %d: %v", i, err)
		}
	}
	if _, err := acesso.Autenticar(ctx, db, "Administrador", "1234", "10.0.0.1"); erros.Como(err).Codigo != erros.Bloqueado {
		t.Fatalf("após 5 erros deve bloquear MESMO com a senha certa: %v", err)
	}
	if _, err := acesso.Autenticar(ctx, db, "Ninguem", "x", "10.0.0.1"); erros.Como(err).Codigo != erros.Credenciais {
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
	if _, err := acesso.Autenticar(ctx, db, "Legado", "minhasenha", "10.0.0.1"); err != nil {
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
	adm := testsupport.CriarUsuario(t, db, "Chefe", "ADM", "Senha-Teste-1")
	u := testsupport.CriarUsuario(t, db, "Ana", "Operador", "Senha-Teste-1")
	token, _, err := acesso.CriarSessao(ctx, db, u, false, false, "10.0.0.1", "teste")
	if err != nil {
		t.Fatal(err)
	}
	if s, _ := acesso.ValidarSessao(ctx, db, token); s == nil || s.Nome != "Ana" || s.Admin {
		t.Fatalf("sessão válida: %+v", s)
	}
	if s, _ := acesso.ValidarSessao(ctx, db, strings.Repeat("0", 64)); s != nil {
		t.Fatal("token falso aceito")
	}
	if _, err := acesso.SalvarUsuario(ctx, db, acesso.DadosUsuario{ID: u.ID, Nome: "Ana", Cargo: "Operador", Senha: "Nova-Senha-123"}); err != nil {
		t.Fatal(err)
	}
	if s, _ := acesso.ValidarSessao(ctx, db, token); s != nil {
		t.Fatal("trocar a senha deve derrubar as sessões abertas")
	}
	t2, _, _ := acesso.CriarSessao(ctx, db, adm, false, false, "", "")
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
	adm := testsupport.CriarUsuario(t, db, "Chefe", "ADM", "Senha-Teste-1")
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
	testsupport.CriarUsuario(t, db, "Dig", "Digitalizador", "Senha-Teste-1")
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

// Auditoria S1: política de senha.
func TestPoliticaDeSenha(t *testing.T) {
	for _, c := range []struct {
		nome, senha string
		ok          bool
	}{
		{"Ana", "1234", false}, {"Ana", "abc1234", false}, {"Ana", "12345678", false}, {"Ana", "Senha123", false},
		{"Ana", "aaaaaaaaaa", false}, {"Ana Paula", "anapaula", false}, {"Ana", "Bertioga", false},
		{"Ana", "café com pão 7", true}, {"Ana", "Arquivo-Corrente-9", true},
	} {
		if err := acesso.ValidarSenhaDe(c.nome, c.senha); (err == nil) != c.ok {
			t.Errorf("%q/%q: ok=%v, erro=%v", c.nome, c.senha, c.ok, err)
		}
	}
	if !acesso.SenhaPrecisaTroca("Ana", "1234") || acesso.SenhaPrecisaTroca("Ana", "Arquivo-Corrente-9") {
		t.Fatal("SenhaPrecisaTroca")
	}
}

// Auditoria S3: o bloqueio é por nome + IP; erros vindos de outro IP não trancam o dono da conta.
func TestBloqueioPorNomeEIP(t *testing.T) {
	db := testsupport.Banco(t)
	testsupport.CriarUsuario(t, db, "Chefe", "ADM", "Senha-Teste-1")
	for i := 0; i < acesso.MaxTentativas; i++ {
		_, _ = acesso.Autenticar(ctx, db, "Chefe", "errada", "203.0.113.9")
	}
	if _, err := acesso.Autenticar(ctx, db, "Chefe", "Senha-Teste-1", "203.0.113.9"); erros.Como(err) == nil || erros.Como(err).Codigo != erros.Bloqueado {
		t.Fatalf("o IP que errou deveria ficar bloqueado: %v", err)
	}
	if _, err := acesso.Autenticar(ctx, db, "Chefe", "Senha-Teste-1", "10.0.0.5"); err != nil {
		t.Fatalf("o dono, em outro IP, não pode ser trancado: %v", err)
	}
}

// Auditoria S2: senha definida pelo ADM obriga a troca; o próprio usuário troca e as outras sessões caem.
func TestTrocaObrigatoriaEPropriaSenha(t *testing.T) {
	db := testsupport.Banco(t)
	adm := testsupport.CriarUsuario(t, db, "Chefe", "ADM", "Senha-Teste-1")
	ana := testsupport.CriarUsuario(t, db, "Ana", "Operador", "Senha-Teste-1")
	if !ana.TrocarSenha {
		t.Fatal("usuário criado pelo ADM deve trocar a senha no primeiro login")
	}
	if _, err := acesso.SalvarUsuario(ctx, db, acesso.DadosUsuario{ID: adm.ID, Nome: "Chefe", Cargo: "ADM", Senha: "Outra-Senha-do-Chefe", PeloProprio: true}); err != nil {
		t.Fatal(err)
	}
	if u, _ := acesso.UsuarioPorID(ctx, db, adm.ID); u.TrocarSenha {
		t.Fatal("o ADM alterando a própria senha não precisa trocá-la de novo")
	}
	atual, _, _ := acesso.CriarSessao(ctx, db, ana, false, true, "", "")
	outra, _, _ := acesso.CriarSessao(ctx, db, ana, false, false, "", "")
	if s, _ := acesso.ValidarSessao(ctx, db, atual); s == nil || !s.TrocaSenha {
		t.Fatal("sessão restrita à troca")
	}
	codigo := func(err error) string {
		if n := erros.Como(err); n != nil {
			return n.Codigo
		}
		return ""
	}
	if c := codigo(acesso.TrocarPropriaSenha(ctx, db, ana.ID, atual, "errada", "Nova-Senha-da-Ana")); c != erros.Credenciais {
		t.Fatalf("senha atual errada: %s", c)
	}
	if c := codigo(acesso.TrocarPropriaSenha(ctx, db, ana.ID, atual, "Senha-Teste-1", "Senha-Teste-1")); c != erros.DadosInvalidos {
		t.Fatalf("nova igual à atual: %s", c)
	}
	if c := codigo(acesso.TrocarPropriaSenha(ctx, db, ana.ID, atual, "Senha-Teste-1", "12345678")); c != erros.DadosInvalidos {
		t.Fatalf("nova fraca: %s", c)
	}
	if err := acesso.TrocarPropriaSenha(ctx, db, ana.ID, atual, "Senha-Teste-1", "Nova-Senha-da-Ana"); err != nil {
		t.Fatal(err)
	}
	if s, _ := acesso.ValidarSessao(ctx, db, atual); s == nil || s.TrocaSenha {
		t.Fatalf("a sessão atual continua e fica liberada: %+v", s)
	}
	if s, _ := acesso.ValidarSessao(ctx, db, outra); s != nil {
		t.Fatal("as outras sessões devem cair")
	}
	if u, _ := acesso.UsuarioPorID(ctx, db, ana.ID); u.TrocarSenha {
		t.Fatal("marca de troca obrigatória deveria sair")
	}
	if _, err := acesso.Autenticar(ctx, db, "Ana", "Nova-Senha-da-Ana", "10.0.0.1"); err != nil {
		t.Fatal(err)
	}
}
