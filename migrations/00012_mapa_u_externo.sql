-- +goose Up
-- (instalação do zero: o search_path do banco, fixado na 00002, só vale para sessões novas)
SET LOCAL search_path = scoaci, public;
-- 2º andar: as três estantes de parede viraram uma só (P01, em U em volta de tudo). P02 e P03 deixam de existir.
DELETE FROM mapa_posicoes WHERE andar = 2 AND posicao IN ('p02', 'p03');

-- +goose Down
SELECT 1;
