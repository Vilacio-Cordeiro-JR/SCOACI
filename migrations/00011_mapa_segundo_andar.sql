-- +goose Up
-- (instalação do zero: o search_path do banco, fixado na 00002, só vale para sessões novas)
SET LOCAL search_path = scoaci, public;
-- O 2º andar deixou de ser cópia do 1º: chegou a planta real, com outras estantes.
-- Atribuições feitas na planta provisória (ids do 1º andar) não apontam para nada e são removidas.
DELETE FROM mapa_posicoes
WHERE andar = 2 AND posicao NOT IN ('p01','p02','p03','u01','u02','u03','v01','v02',
  'e01','e02','e03','e04','e05','e06','f01','f02','f03','f04','f05','f06','f07','f08','f09','f10');

-- +goose Down
SELECT 1;
