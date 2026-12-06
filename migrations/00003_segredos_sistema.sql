-- +goose Up
-- (instalação do zero: o search_path do banco, fixado na 00002, só vale para sessões novas)
SET LOCAL search_path = scoaci, public;
-- Segredos internos gerados pelo próprio sistema (ex.: chave HMAC do captcha/portão), para não depender
-- de cadastro manual no painel da hospedagem. Só o servidor lê; nunca vai para o front nem para logs.
CREATE TABLE scoaci.segredos_sistema (
  nome      text PRIMARY KEY,
  valor     bytea NOT NULL CHECK (octet_length(valor) >= 32),
  criado_em timestamptz NOT NULL DEFAULT now()
);

-- +goose Down
DROP TABLE scoaci.segredos_sistema;
