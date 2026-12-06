-- +goose Up
-- O app consulta as tabelas sem prefixo de schema. Em vez de depender do parâmetro search_path na URL
-- (proxies como o do Neon podem não repassá-lo), fixamos o padrão no próprio banco: vale para toda
-- conexão nova, de qualquer cliente (app, ETL, console do Neon).
-- +goose StatementBegin
DO $$
BEGIN
  EXECUTE format('ALTER DATABASE %I SET search_path = scoaci, public', current_database());
END $$;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
  EXECUTE format('ALTER DATABASE %I RESET search_path', current_database());
END $$;
-- +goose StatementEnd
