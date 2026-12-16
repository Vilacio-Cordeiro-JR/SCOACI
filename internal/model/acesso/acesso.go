// Package acesso é o Model de autenticação e RBAC: cargos, usuários, senhas, sessões e bloqueio por tentativas.
// Regras portadas de Auth.js, Usuarios.js e Cargos.js do Apps Script.
package acesso

import (
	"context"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"scoaci/internal/model/comum"
	"scoaci/internal/model/erros"
	"scoaci/internal/platform/database"
)

const (
	CargoADM        = "ADM"
	SenhaMin        = 8 // auditoria S1 (era 4). Senhas antigas mais curtas forçam a troca no próximo login.
	SenhaPadrao     = "1234"
	MaxTentativas   = 5
	BloqueioDuracao = 15 * time.Minute
	SessaoDuracao   = 6 * time.Hour
	LembrarDias     = 30
	CargoNomeMax    = 30
	UsuarioNomeMax  = 60
	iteracoesPBKDF2 = 600_000
	algoritmoAtual  = "pbkdf2_sha256"
)

// ----------------------------------------------------------------- Senhas

// HashSenha gera "pbkdf2_sha256$iter$salt$hash" (PBKDF2-HMAC-SHA256, recomendação OWASP).
func HashSenha(senha string) (string, error) {
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	h, err := pbkdf2.Key(sha256.New, senha, salt, iteracoesPBKDF2, 32)
	if err != nil {
		return "", err
	}
	b := base64.RawStdEncoding
	return fmt.Sprintf("%s$%d$%s$%s", algoritmoAtual, iteracoesPBKDF2, b.EncodeToString(salt), b.EncodeToString(h)), nil
}

// ConferirSenha valida contra o formato atual ou os legados do GAS (sha256(salt:senha) / sha256(senha)).
func ConferirSenha(senha, hashGravado, algoritmo, saltLegado string) bool {
	switch algoritmo {
	case algoritmoAtual:
		p := strings.Split(hashGravado, "$")
		if len(p) != 4 {
			return false
		}
		iter, err := strconv.Atoi(p[1])
		if err != nil || iter < 1 {
			return false
		}
		salt, err1 := base64.RawStdEncoding.DecodeString(p[2])
		esperado, err2 := base64.RawStdEncoding.DecodeString(p[3])
		if err1 != nil || err2 != nil {
			return false
		}
		h, err := pbkdf2.Key(sha256.New, senha, salt, iter, len(esperado))
		return err == nil && subtle.ConstantTimeCompare(h, esperado) == 1
	case "legado_sha256_salt":
		s := sha256.Sum256([]byte(saltLegado + ":" + senha))
		return subtle.ConstantTimeCompare([]byte(hex.EncodeToString(s[:])), []byte(strings.ToLower(hashGravado))) == 1
	case "legado_sha256":
		s := sha256.Sum256([]byte(senha))
		return subtle.ConstantTimeCompare([]byte(hex.EncodeToString(s[:])), []byte(strings.ToLower(hashGravado))) == 1
	}
	return false
}

// senhasComuns: as mais usadas em vazamentos públicos (e variações locais). Recusadas mesmo com 8+ caracteres.
var senhasComuns = map[string]bool{
	"12345678": true, "123456789": true, "1234567890": true, "87654321": true, "11111111": true, "00000000": true,
	"12341234": true, "12121212": true, "11223344": true, "123123123": true, "password": true, "password1": true,
	"senha123": true, "senha1234": true, "senha12345": true, "mudar123": true, "mudar1234": true, "trocar123": true,
	"qwerty123": true, "qwertyui": true, "abc12345": true, "abcd1234": true, "a1b2c3d4": true, "iloveyou": true,
	"admin123": true, "admin1234": true, "administrador": true, "bertioga": true, "bertioga123": true,
	"prefeitura": true, "prefeitura123": true, "scoaci123": true, "arquivo123": true,
}

// ValidarSenha aplica a política de senha (auditoria S1): 8+ caracteres, fora da lista de senhas comuns,
// sem repetir um único caractere e diferente do nome do usuário.
func ValidarSenha(senha string) error { return ValidarSenhaDe("", senha) }

func ValidarSenhaDe(nome, senha string) error {
	if len([]rune(senha)) < SenhaMin {
		return erros.Novof(erros.DadosInvalidos, "A senha deve ter ao menos %d caracteres.", SenhaMin)
	}
	baixa := strings.ToLower(senha)
	if senhasComuns[baixa] || strings.Count(baixa, baixa[:1]) == len(baixa) {
		return erros.Novo(erros.DadosInvalidos, "Essa senha é muito comum. Escolha outra, de preferência uma frase curta.")
	}
	if n := strings.ToLower(strings.TrimSpace(nome)); n != "" && (baixa == n || strings.ReplaceAll(baixa, " ", "") == strings.ReplaceAll(n, " ", "")) {
		return erros.Novo(erros.DadosInvalidos, "A senha não pode ser igual ao nome do usuário.")
	}
	return nil
}

// SenhaPrecisaTroca: senha aceita no login, mas fora da política atual (padrão, curta ou comum).
func SenhaPrecisaTroca(nome, senha string) bool {
	return senha == SenhaPadrao || ValidarSenhaDe(nome, senha) != nil
}

// ----------------------------------------------------------------- Cargos

type Cargo struct {
	Nome    string
	Peso    int
	Sistema bool
	Admin   bool
}

func ListarCargos(ctx context.Context, ex database.Executor) ([]Cargo, error) {
	rows, err := ex.QueryContext(ctx, `SELECT nome::text, peso, sistema, administrativo FROM cargos
		ORDER BY sistema DESC, CASE nome WHEN 'Operador' THEN 1 WHEN 'Supervisor' THEN 2 WHEN 'ADM' THEN 3 ELSE 4 END, nome`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Cargo
	for rows.Next() {
		var c Cargo
		if err := rows.Scan(&c.Nome, &c.Peso, &c.Sistema, &c.Admin); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// PesosCargos: nome -> peso (inclui cargos criados pelo ADM).
func PesosCargos(ctx context.Context, ex database.Executor) (map[string]int, error) {
	cs, err := ListarCargos(ctx, ex)
	if err != nil {
		return nil, err
	}
	m := map[string]int{"Administrador": 3}
	for _, c := range cs {
		m[c.Nome] = c.Peso
	}
	return m, nil
}

// ValidarDestinos: nomes de cargo únicos e existentes (vazio = todos).
func ValidarDestinos(ctx context.Context, ex database.Executor, nomes []string) ([]string, error) {
	cs, err := ListarCargos(ctx, ex)
	if err != nil {
		return nil, err
	}
	existe := map[string]bool{}
	for _, c := range cs {
		existe[c.Nome] = true
	}
	out := []string{}
	visto := map[string]bool{}
	for _, n := range nomes {
		n = strings.TrimSpace(n)
		if n == "" || visto[n] {
			continue
		}
		if !existe[n] {
			return nil, erros.Novof(erros.DadosInvalidos, "Cargo de destino inexistente: \"%s\".", n)
		}
		visto[n] = true
		out = append(out, n)
	}
	return out, nil
}

func SalvarCargo(ctx context.Context, ex database.Executor, nome string, peso int, por string) (criado bool, err error) {
	nome = strings.Join(strings.Fields(nome), " ")
	if nome == "" || len([]rune(nome)) > CargoNomeMax || !comum.NomeSeguro(nome) {
		return false, erros.Novof(erros.DadosInvalidos, "Nome do cargo inválido. Use até %d caracteres e não comece com = + - @.", CargoNomeMax)
	}
	if peso < 1 || peso > 3 {
		return false, erros.Novo(erros.DadosInvalidos, "O nível do cargo deve ser 1, 2 ou 3.")
	}
	var sistema bool
	var existente string
	err = ex.QueryRowContext(ctx, `SELECT nome::text, sistema FROM cargos WHERE nome = $1::citext`, nome).Scan(&existente, &sistema)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		_, err = ex.ExecContext(ctx, `INSERT INTO cargos (nome, peso, criado_por) VALUES ($1, $2, $3)`, nome, peso, por)
		return true, err
	case err != nil:
		return false, err
	case sistema:
		return false, erros.Novof(erros.Duplicado, "\"%s\" é um cargo do sistema e não pode ser alterado.", existente)
	}
	_, err = ex.ExecContext(ctx, `UPDATE cargos SET peso = $2 WHERE nome = $1::citext`, nome, peso)
	return false, err
}

func ExcluirCargo(ctx context.Context, ex database.Executor, nome string) error {
	var id int
	var sistema bool
	err := ex.QueryRowContext(ctx, `SELECT id, sistema FROM cargos WHERE nome = $1`, strings.TrimSpace(nome)).Scan(&id, &sistema)
	if errors.Is(err, sql.ErrNoRows) {
		return erros.Novo(erros.NaoEncontrado, "Cargo não encontrado. Atualize a lista.")
	}
	if err != nil {
		return err
	}
	if sistema {
		return erros.Novo(erros.RegraNegocio, "Cargos do sistema não podem ser excluídos.")
	}
	var emUso int
	if err := ex.QueryRowContext(ctx, `SELECT count(*) FROM usuarios WHERE cargo_id = $1`, id).Scan(&emUso); err != nil {
		return err
	}
	if emUso > 0 {
		return erros.Novof(erros.RegraNegocio, "O cargo \"%s\" está atribuído a %d usuário(s). Mude o cargo deles antes de excluir.", nome, emUso)
	}
	_, err = ex.ExecContext(ctx, `DELETE FROM cargos WHERE id = $1`, id)
	return err
}

// ----------------------------------------------------------------- Usuários

type Usuario struct {
	ID           int64
	Nome         string
	Cargo        string
	Admin        bool
	Peso         int
	Hash         string
	Algoritmo    string
	SaltLegado   string
	SessaoVersao int
	TrocarSenha  bool // senha definida por outra pessoa ou inicial: troca obrigatória no login
}

const selUsuario = `SELECT u.id, u.nome::text, c.nome::text, c.administrativo, c.peso, u.senha_hash, u.senha_algoritmo,
	COALESCE(u.senha_salt_legado, ''), u.sessao_versao, u.trocar_senha FROM usuarios u JOIN cargos c ON c.id = u.cargo_id`

func scanUsuario(s interface{ Scan(...any) error }) (Usuario, error) {
	var u Usuario
	err := s.Scan(&u.ID, &u.Nome, &u.Cargo, &u.Admin, &u.Peso, &u.Hash, &u.Algoritmo, &u.SaltLegado, &u.SessaoVersao, &u.TrocarSenha)
	return u, err
}

func ListarUsuarios(ctx context.Context, ex database.Executor) ([]Usuario, error) {
	rows, err := ex.QueryContext(ctx, selUsuario+` WHERE u.ativo ORDER BY u.nome`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Usuario
	for rows.Next() {
		u, err := scanUsuario(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

// NomesLogin: lista ordenada para o seletor da tela de login.
func NomesLogin(ctx context.Context, ex database.Executor) ([]string, error) {
	rows, err := ex.QueryContext(ctx, `SELECT nome::text FROM usuarios WHERE ativo ORDER BY nome COLLATE "C"`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

func UsuarioPorNome(ctx context.Context, ex database.Executor, nome string) (*Usuario, error) {
	u, err := scanUsuario(ex.QueryRowContext(ctx, selUsuario+` WHERE u.nome = $1::citext AND u.ativo`, strings.TrimSpace(nome)))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return &u, err
}

func UsuarioPorID(ctx context.Context, ex database.Executor, id int64) (*Usuario, error) {
	u, err := scanUsuario(ex.QueryRowContext(ctx, selUsuario+` WHERE u.id = $1 AND u.ativo`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return &u, err
}

// GarantirAdminPadrao: sem nenhum usuário, cria Administrador/1234 (comportamento do GAS na 1ª execução),
// marcado para trocar a senha no primeiro login (auditoria S2).
func GarantirAdminPadrao(ctx context.Context, ex database.Executor) error {
	var n int
	if err := ex.QueryRowContext(ctx, `SELECT count(*) FROM usuarios`).Scan(&n); err != nil || n > 0 {
		return err
	}
	h, err := HashSenha(SenhaPadrao)
	if err != nil {
		return err
	}
	_, err = ex.ExecContext(ctx, `INSERT INTO usuarios (nome, cargo_id, senha_hash, trocar_senha) SELECT 'Administrador', id, $1, true FROM cargos WHERE nome = 'ADM'
		ON CONFLICT DO NOTHING`, h)
	return err
}

type DadosUsuario struct {
	ID    int64 // 0 = novo
	Nome  string
	Cargo string
	Senha string
	// PeloProprio: o ADM está alterando o próprio cadastro. Senha definida por OUTRA pessoa obriga o dono da
	// conta a trocá-la no próximo login (auditoria S2).
	PeloProprio bool
}

// SalvarUsuario cria ou altera (regras do salvarUsuario_ do GAS). Trocar senha ou cargo derruba as sessões.
func SalvarUsuario(ctx context.Context, db *sql.DB, d DadosUsuario) (string, error) {
	nome := strings.TrimSpace(d.Nome)
	if nome == "" || len([]rune(nome)) > UsuarioNomeMax || !comum.NomeSeguro(nome) {
		return "", erros.Novo(erros.DadosInvalidos, "Nome inválido. Use até 60 caracteres e não comece com = + - @.")
	}
	if d.Cargo == "" {
		d.Cargo = "Operador"
	}
	var msg string
	err := database.Transacao(ctx, db, func(tx *sql.Tx) error {
		var cargoID int
		var cargoAdmin bool
		err := tx.QueryRowContext(ctx, `SELECT id, administrativo FROM cargos WHERE nome = $1`, d.Cargo).Scan(&cargoID, &cargoAdmin)
		if errors.Is(err, sql.ErrNoRows) {
			return erros.Novo(erros.DadosInvalidos, "Cargo inválido. Crie o cargo em Gestão de Usuários antes de atribuí-lo.")
		} else if err != nil {
			return err
		}
		var dup bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM usuarios WHERE nome = $1::citext AND id <> $2)`, nome, d.ID).Scan(&dup); err != nil {
			return err
		}
		if dup {
			return erros.Novo(erros.Duplicado, "Já existe um usuário com este nome.")
		}
		if d.ID == 0 {
			if d.Senha == "" {
				return erros.Novo(erros.DadosInvalidos, "Senha obrigatória para novo usuário.")
			}
			if err := ValidarSenhaDe(nome, d.Senha); err != nil {
				return err
			}
			h, err := HashSenha(d.Senha)
			if err != nil {
				return err
			}
			_, err = tx.ExecContext(ctx, `INSERT INTO usuarios (nome, cargo_id, senha_hash, trocar_senha) VALUES ($1, $2, $3, true)`, nome, cargoID, h)
			msg = "Usuário cadastrado com sucesso!"
			return err
		}
		alvo, err := UsuarioPorID(ctx, tx, d.ID)
		if err != nil {
			return err
		}
		if alvo == nil {
			return erros.Novo(erros.NaoEncontrado, "Usuário não encontrado. Atualize a lista.")
		}
		if alvo.Admin && !cargoAdmin {
			if n, err := contarAdm(ctx, tx); err != nil {
				return err
			} else if n <= 1 {
				return erros.Novo(erros.RegraNegocio, "Deve existir ao menos um administrador.")
			}
		}
		derrubar := alvo.Cargo != d.Cargo
		if d.Senha != "" {
			if err := ValidarSenhaDe(nome, d.Senha); err != nil {
				return err
			}
			h, err := HashSenha(d.Senha)
			if err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `UPDATE usuarios SET senha_hash=$2, senha_algoritmo='pbkdf2_sha256', senha_salt_legado=NULL,
				trocar_senha=$3 WHERE id=$1`, d.ID, h, !d.PeloProprio); err != nil {
				return err
			}
			derrubar = true
		}
		q := `UPDATE usuarios SET nome=$2, cargo_id=$3 WHERE id=$1`
		if derrubar {
			q = `UPDATE usuarios SET nome=$2, cargo_id=$3, sessao_versao = sessao_versao + 1 WHERE id=$1`
		}
		_, err = tx.ExecContext(ctx, q, d.ID, nome, cargoID)
		msg = "Usuário atualizado com sucesso!"
		return err
	})
	return msg, err
}

func contarAdm(ctx context.Context, ex database.Executor) (int, error) {
	var n int
	err := ex.QueryRowContext(ctx, `SELECT count(*) FROM usuarios u JOIN cargos c ON c.id=u.cargo_id WHERE c.administrativo AND u.ativo`).Scan(&n)
	return n, err
}

// ExcluirUsuario: confere id+nome (lista desatualizada), impede auto-exclusão e excluir o último ADM.
func ExcluirUsuario(ctx context.Context, db *sql.DB, id int64, nome, solicitante string) error {
	return database.Transacao(ctx, db, func(tx *sql.Tx) error {
		alvo, err := UsuarioPorID(ctx, tx, id)
		if err != nil {
			return err
		}
		if alvo == nil || alvo.Nome != nome {
			return erros.Novo(erros.Desatualizado, "A lista mudou. Atualize e tente novamente.")
		}
		if strings.EqualFold(alvo.Nome, solicitante) {
			return erros.Novo(erros.RegraNegocio, "Você não pode excluir o próprio usuário.")
		}
		if alvo.Admin {
			if n, err := contarAdm(ctx, tx); err != nil {
				return err
			} else if n <= 1 {
				return erros.Novo(erros.RegraNegocio, "Não é possível excluir o último administrador.")
			}
		}
		_, err = tx.ExecContext(ctx, `DELETE FROM usuarios WHERE id = $1`, id)
		return err
	})
}

func AtualizarPresenca(ctx context.Context, ex database.Executor, usuarioID int64, online bool) (string, error) {
	st := "offline"
	if online {
		st = "online"
	}
	_, err := ex.ExecContext(ctx, `UPDATE usuarios SET presenca_status=$2, ultimo_ativo_em=now() WHERE id=$1`, usuarioID, st)
	return st, err
}

// ----------------------------------------------------------------- Login e bloqueio

// Autenticar aplica o bloqueio (5 erros => 15 min) e converte hashes legados para PBKDF2 no sucesso.
// O bloqueio é por NOME + IP (auditoria S3): erros vindos de outro aparelho não trancam a conta de quem está
// no próprio computador. Contra tentativas espalhadas por muitos IPs valem o captcha, o limite por IP e o
// custo do PBKDF2.
func Autenticar(ctx context.Context, db *sql.DB, nome, senha, ip string) (*Usuario, error) {
	nome = strings.TrimSpace(nome)
	chave := strings.ToLower(nome) + "|" + ip
	if nome == "" || senha == "" {
		return nil, erros.Novo(erros.DadosInvalidos, "Informe usuário e senha.")
	}
	var bloqueadoAte sql.NullTime
	err := db.QueryRowContext(ctx, `SELECT bloqueado_ate FROM login_bloqueios WHERE chave = $1`, chave).Scan(&bloqueadoAte)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	if bloqueadoAte.Valid && bloqueadoAte.Time.After(comum.Agora()) {
		return nil, erros.Novo(erros.Bloqueado, "Muitas tentativas incorretas. Aguarde 15 minutos e tente novamente.")
	}
	u, err := UsuarioPorNome(ctx, db, nome)
	if err != nil {
		return nil, err
	}
	if u == nil || !ConferirSenha(senha, u.Hash, u.Algoritmo, u.SaltLegado) {
		_, err := db.ExecContext(ctx, `INSERT INTO login_bloqueios (chave, tentativas) VALUES ($1, 1)
			ON CONFLICT (chave) DO UPDATE SET
			  tentativas = CASE WHEN login_bloqueios.bloqueado_ate IS NOT NULL AND login_bloqueios.bloqueado_ate <= now() THEN 1 ELSE login_bloqueios.tentativas + 1 END,
			  bloqueado_ate = CASE WHEN (CASE WHEN login_bloqueios.bloqueado_ate IS NOT NULL AND login_bloqueios.bloqueado_ate <= now() THEN 1 ELSE login_bloqueios.tentativas + 1 END) >= $2
			                       THEN now() + make_interval(mins => $3) ELSE NULL END,
			  atualizado_em = now()`, chave, MaxTentativas, int(BloqueioDuracao.Minutes()))
		if err != nil {
			return nil, err
		}
		return nil, erros.Novo(erros.Credenciais, "Usuário ou senha incorretos.")
	}
	if _, err := db.ExecContext(ctx, `DELETE FROM login_bloqueios WHERE chave = $1`, chave); err != nil {
		return nil, err
	}
	if u.Algoritmo != algoritmoAtual {
		h, err := HashSenha(senha)
		if err != nil {
			return nil, err
		}
		if _, err := db.ExecContext(ctx, `UPDATE usuarios SET senha_hash=$2, senha_algoritmo='pbkdf2_sha256', senha_salt_legado=NULL WHERE id=$1`, u.ID, h); err != nil {
			return nil, err
		}
	}
	return u, nil
}

// ----------------------------------------------------------------- Sessões

type Sessao struct {
	UsuarioID  int64
	Nome       string
	Cargo      string
	Admin      bool
	Peso       int
	TrocaSenha bool // só libera a troca de senha (auditoria S2)
}

func idToken(token string) []byte { s := sha256.Sum256([]byte(token)); return s[:] }

// NovoToken: 256 bits aleatórios (hex). Só o sha256 vai para o banco.
func NovoToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// CriarSessao abre a sessão. trocaSenha = a sessão só libera a troca de senha até ela acontecer.
func CriarSessao(ctx context.Context, ex database.Executor, u *Usuario, persistente, trocaSenha bool, ip, ua string) (string, time.Time, error) {
	token, err := NovoToken()
	if err != nil {
		return "", time.Time{}, err
	}
	dur := SessaoDuracao
	if persistente {
		dur = LembrarDias * 24 * time.Hour
	}
	expira := comum.Agora().Add(dur)
	if len(ua) > 300 {
		ua = ua[:300]
	}
	var ipArg any
	if ip != "" {
		ipArg = ip
	}
	_, err = ex.ExecContext(ctx, `INSERT INTO sessoes (id, usuario_id, versao, persistente, expira_em, ip, user_agent, troca_senha)
		VALUES (decode($1,'hex'), $2, $3, $4, $5, $6::inet, $7, $8)`, hex.EncodeToString(idToken(token)), u.ID, u.SessaoVersao, persistente, expira, ipArg, ua, trocaSenha)
	return token, expira, err
}

// ValidarSessao: token -> sessão (nil se inválido, expirado ou com versão antiga).
func ValidarSessao(ctx context.Context, ex database.Executor, token string) (*Sessao, error) {
	if len(token) < 32 || len(token) > 128 {
		return nil, nil
	}
	var s Sessao
	var ultimoUso time.Time
	err := ex.QueryRowContext(ctx, `SELECT u.id, u.nome::text, c.nome::text, c.administrativo, c.peso, s.troca_senha, s.ultimo_uso_em
		FROM sessoes s JOIN usuarios u ON u.id = s.usuario_id JOIN cargos c ON c.id = u.cargo_id
		WHERE s.id = decode($1,'hex') AND s.expira_em > now() AND s.versao = u.sessao_versao AND u.ativo`,
		hex.EncodeToString(idToken(token))).Scan(&s.UsuarioID, &s.Nome, &s.Cargo, &s.Admin, &s.Peso, &s.TrocaSenha, &ultimoUso)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if comum.Agora().Sub(ultimoUso) > 5*time.Minute { // grava uso no máximo a cada 5 min (evita escrita a cada polling)
		_, _ = ex.ExecContext(ctx, `UPDATE sessoes SET ultimo_uso_em = now() WHERE id = decode($1,'hex')`, hex.EncodeToString(idToken(token)))
	}
	return &s, nil
}

// TrocarPropriaSenha: o próprio usuário troca a senha (confere a atual). Encerra as OUTRAS sessões dele
// (sessao_versao + 1) e mantém a atual, já liberada.
func TrocarPropriaSenha(ctx context.Context, db *sql.DB, usuarioID int64, token, atual, nova string) error {
	return database.Transacao(ctx, db, func(tx *sql.Tx) error {
		u, err := UsuarioPorID(ctx, tx, usuarioID)
		if err != nil {
			return err
		}
		if u == nil {
			return erros.Novo(erros.SessaoExpirada, "Sua sessão expirou. Faça login novamente.")
		}
		if !ConferirSenha(atual, u.Hash, u.Algoritmo, u.SaltLegado) {
			return erros.Novo(erros.Credenciais, "A senha atual não confere.")
		}
		if nova == atual {
			return erros.Novo(erros.DadosInvalidos, "A nova senha precisa ser diferente da atual.")
		}
		if err := ValidarSenhaDe(u.Nome, nova); err != nil {
			return err
		}
		h, err := HashSenha(nova)
		if err != nil {
			return err
		}
		var versao int
		if err := tx.QueryRowContext(ctx, `UPDATE usuarios SET senha_hash=$2, senha_algoritmo='pbkdf2_sha256', senha_salt_legado=NULL,
			trocar_senha=false, sessao_versao = sessao_versao + 1 WHERE id=$1 RETURNING sessao_versao`, usuarioID, h).Scan(&versao); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `UPDATE sessoes SET versao=$2, troca_senha=false WHERE id = decode($1,'hex')`,
			hex.EncodeToString(idToken(token)), versao)
		return err
	})
}

func RemoverSessao(ctx context.Context, ex database.Executor, token string) error {
	_, err := ex.ExecContext(ctx, `DELETE FROM sessoes WHERE id = decode($1,'hex')`, hex.EncodeToString(idToken(token)))
	return err
}

func LimparSessoesExpiradas(ctx context.Context, ex database.Executor) (int64, error) {
	r, err := ex.ExecContext(ctx, `DELETE FROM sessoes WHERE expira_em <= now()`)
	if err != nil {
		return 0, err
	}
	return r.RowsAffected()
}
