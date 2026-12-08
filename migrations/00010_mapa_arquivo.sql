-- +goose Up
-- (instalação do zero: o search_path do banco, fixado na 00002, só vale para sessões novas)
SET LOCAL search_path = scoaci, public;
-- Mapa do arquivo: cada estante desenhada na planta (posição fixa, definida no front e validada no servidor)
-- recebe 1 ou 2 setores. A sigla do setor é o que aparece escrito na estante.
ALTER TABLE setores ADD COLUMN sigla text CHECK (sigla IS NULL OR length(btrim(sigla)) BETWEEN 1 AND 10);

CREATE TABLE mapa_posicoes (
  andar      smallint    NOT NULL CHECK (andar BETWEEN 1 AND 2),
  posicao    text        NOT NULL CHECK (posicao ~ '^[a-z][0-9]{2}$'),
  ordem      smallint    NOT NULL CHECK (ordem BETWEEN 1 AND 2),
  setor_id   smallint    NOT NULL REFERENCES setores(id) ON DELETE CASCADE,
  atualizado_em timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (andar, posicao, ordem),
  UNIQUE (andar, posicao, setor_id)
);
CREATE INDEX mapa_posicoes_setor_idx ON mapa_posicoes (setor_id);

-- +goose Down
DROP TABLE mapa_posicoes;
ALTER TABLE setores DROP COLUMN sigla;
