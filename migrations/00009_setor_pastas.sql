-- +goose Up
-- (instalação do zero: o search_path do banco, fixado na 00002, só vale para sessões novas)
SET LOCAL search_path = scoaci, public;
-- Pastas de setores: só organizam a visão "Por setor" da tela Caixas (não vão para a planilha espelho).
CREATE TABLE setor_pastas (
  id         smallint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  nome       citext      NOT NULL UNIQUE CHECK (length(btrim(nome::text)) BETWEEN 1 AND 60),
  criado_em  timestamptz NOT NULL DEFAULT now()
);
ALTER TABLE setores ADD COLUMN pasta_id smallint REFERENCES setor_pastas(id) ON DELETE SET NULL;
CREATE INDEX setores_pasta_idx ON setores (pasta_id);

-- +goose Down
ALTER TABLE setores DROP COLUMN pasta_id;
DROP TABLE setor_pastas;
