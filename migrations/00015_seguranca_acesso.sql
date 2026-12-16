-- +goose Up
SET LOCAL search_path = scoaci, public;
-- Auditoria S2: troca de senha obrigatória.
--   usuarios.trocar_senha: a senha foi definida por outra pessoa (ADM) ou é a senha inicial; no próximo login
--   o usuário só consegue trocar a senha.
--   sessoes.troca_senha: a sessão nasceu nessa condição (ou com uma senha fora da política atual) e só
--   libera a rota de troca de senha até a troca acontecer.
ALTER TABLE usuarios ADD COLUMN trocar_senha boolean NOT NULL DEFAULT false;
ALTER TABLE sessoes  ADD COLUMN troca_senha  boolean NOT NULL DEFAULT false;
-- Bancos já em uso: quem ainda entra com a senha padrão ou com senha fora da política é pego no login
-- (a senha só existe em texto no momento do login; o banco guarda apenas o hash).

-- Auditoria S5: desafios de captcha já usados, compartilhados entre as instâncias (antes: memória de cada uma).
CREATE TABLE captcha_usados (
  id        text PRIMARY KEY CHECK (length(id) <= 64),
  expira_em timestamptz NOT NULL
);
CREATE INDEX captcha_usados_expira ON captcha_usados (expira_em);

-- +goose Down
SET LOCAL search_path = scoaci, public;
DROP TABLE captcha_usados;
ALTER TABLE sessoes  DROP COLUMN troca_senha;
ALTER TABLE usuarios DROP COLUMN trocar_senha;
