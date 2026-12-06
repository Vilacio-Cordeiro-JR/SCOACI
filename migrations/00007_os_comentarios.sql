-- +goose Up
-- (instalação do zero: o search_path do banco, fixado na 00002, só vale para sessões novas)
SET LOCAL search_path = scoaci, public;
-- Comentários nas ordens de serviço (conversa dentro da OS, com aviso para quem abriu a OS).
CREATE TABLE os_comentarios (
  id         bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  os_id      bigint      NOT NULL REFERENCES ordens_servico(id) ON DELETE CASCADE,
  usuario    text        NOT NULL,
  texto      text        NOT NULL CHECK (length(texto) BETWEEN 1 AND 1000),
  criado_em  timestamptz NOT NULL DEFAULT clock_timestamp()
);
CREATE INDEX os_comentarios_os_idx ON os_comentarios (os_id, id);

CREATE TRIGGER espelho_os_coment   AFTER INSERT OR UPDATE OR DELETE ON os_comentarios FOR EACH ROW EXECUTE FUNCTION espelho_registrar('id');
CREATE TRIGGER espelho_t_os_coment AFTER TRUNCATE ON os_comentarios FOR EACH STATEMENT EXECUTE FUNCTION espelho_registrar('');

-- +goose Down
DROP TABLE os_comentarios;
