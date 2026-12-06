-- +goose Up
-- (instalação do zero: o search_path do banco, fixado na 00002, só vale para sessões novas)
SET LOCAL search_path = scoaci, public;
-- CAIXAS: a tabela passa a ser o cadastro das caixas que existem fisicamente.
-- Faixa: o campo aceita até 6 dígitos; o limite prático é a maior caixa cadastrada (hoje 12600).
ALTER DOMAIN caixa_num DROP CONSTRAINT caixa_num_check;
ALTER DOMAIN caixa_num ADD CONSTRAINT caixa_num_check CHECK (VALUE BETWEEN 0 AND 999999);

INSERT INTO caixas (numero) SELECT g FROM generate_series(12501, 12600) g ON CONFLICT DO NOTHING;

-- Caixa perdida (vermelha na tela) e datas de controle.
ALTER TABLE caixas
  ADD COLUMN perdida       boolean     NOT NULL DEFAULT false,
  ADD COLUMN perdida_em    timestamptz,
  ADD COLUMN perdida_por   text,
  ADD COLUMN criado_em     timestamptz NOT NULL DEFAULT now(),
  ADD COLUMN atualizado_em timestamptz NOT NULL DEFAULT now();

CREATE INDEX caixas_setor_idx ON caixas (setor_id, numero);

-- +goose Down
DROP INDEX caixas_setor_idx;
ALTER TABLE caixas DROP COLUMN perdida, DROP COLUMN perdida_em, DROP COLUMN perdida_por, DROP COLUMN criado_em, DROP COLUMN atualizado_em;
DELETE FROM caixas WHERE numero > 12500;
ALTER DOMAIN caixa_num DROP CONSTRAINT caixa_num_check;
ALTER DOMAIN caixa_num ADD CONSTRAINT caixa_num_check CHECK (VALUE BETWEEN 0 AND 12500);
