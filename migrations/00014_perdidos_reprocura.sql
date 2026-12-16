-- +goose Up
SET LOCAL search_path = scoaci, public;
-- Reprocurar: uma busca dada como extraviada (status 'esgotado') volta a 'em_pesquisa' mantendo as caixas já
-- verificadas. Guarda quantas vezes foi reprocurada, quando e por quem.
ALTER TABLE perdido_buscas
  ADD COLUMN reprocuras      integer NOT NULL DEFAULT 0 CHECK (reprocuras >= 0),
  ADD COLUMN reprocurado_em  timestamptz,
  ADD COLUMN reprocurado_por text;

-- +goose Down
SET LOCAL search_path = scoaci, public;
ALTER TABLE perdido_buscas DROP COLUMN reprocuras, DROP COLUMN reprocurado_em, DROP COLUMN reprocurado_por;
