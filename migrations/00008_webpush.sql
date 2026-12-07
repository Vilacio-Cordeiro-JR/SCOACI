-- +goose Up
-- (instalação do zero: o search_path do banco, fixado na 00002, só vale para sessões novas)
SET LOCAL search_path = scoaci, public;
-- Avisos no aparelho (Web Push): uma inscrição por navegador/aparelho; um usuário pode ter vários.
-- O endpoint é único: se outra pessoa entrar no mesmo navegador, a inscrição passa para ela.
-- Não vai para o espelho da planilha (são credenciais de entrega).
CREATE TABLE usuario_webpush (
  id         bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  usuario_id bigint      NOT NULL REFERENCES usuarios(id) ON DELETE CASCADE,
  endpoint   text        NOT NULL UNIQUE CHECK (endpoint LIKE 'https://%' AND length(endpoint) <= 1000),
  p256dh     text        NOT NULL CHECK (length(p256dh) BETWEEN 80 AND 100),
  auth       text        NOT NULL CHECK (length(auth) BETWEEN 20 AND 30),
  aparelho   text        NOT NULL DEFAULT '' CHECK (length(aparelho) <= 120),
  criado_em  timestamptz NOT NULL DEFAULT now(),
  usado_em   timestamptz
);
CREATE INDEX usuario_webpush_usuario_idx ON usuario_webpush (usuario_id);

-- +goose Down
DROP TABLE usuario_webpush;
