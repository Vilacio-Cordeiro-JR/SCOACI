-- +goose Up
-- (instalação do zero: o search_path do banco, fixado na 00002, só vale para sessões novas)
SET LOCAL search_path = scoaci, public;
-- ESPELHO NO GOOGLE SHEETS
-- Toda alteração nas tabelas de negócio entra numa fila (mesma transação da alteração: nada se perde).
-- O servidor envia a fila em lotes ao Apps Script da planilha quando o banco já está acordado (depois de
-- uma ação no site, no cron ou a pedido da própria planilha) — o espelho não gera acessos extras ao banco.
-- Colunas sensíveis (senhas, sessões, telefones) nunca entram na fila.

CREATE TABLE espelho_config (
  id     boolean PRIMARY KEY DEFAULT true CHECK (id),
  ativo  boolean NOT NULL DEFAULT false
);
INSERT INTO espelho_config (id, ativo) VALUES (true, false);

CREATE TABLE espelho_fila (
  id         bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  tabela     text        NOT NULL,
  pk         text        NOT NULL DEFAULT '',
  op         char(1)     NOT NULL CHECK (op IN ('I', 'U', 'D', 'T')), -- T = tabela esvaziada (TRUNCATE)
  dados      jsonb,
  criado_em  timestamptz NOT NULL DEFAULT clock_timestamp()
);

-- Gatilho genérico. TG_ARGV[0] = colunas da chave (separadas por vírgula); TG_ARGV[1] = colunas a omitir;
-- TG_ARGV[2] = nome da aba (tabelas particionadas: o gatilho roda na partição, ex. auditoria_padrao).
-- +goose StatementBegin
CREATE FUNCTION espelho_registrar() RETURNS trigger LANGUAGE plpgsql SET search_path = scoaci, public AS $$
DECLARE
  linha  jsonb;
  chave  text;
  omitir text[];
  aba    text := CASE WHEN TG_NARGS > 2 THEN TG_ARGV[2] ELSE TG_TABLE_NAME END;
BEGIN
  IF NOT (SELECT ativo FROM espelho_config) THEN
    RETURN NULL;
  END IF;
  IF TG_OP = 'TRUNCATE' THEN
    INSERT INTO espelho_fila (tabela, op) VALUES (aba, 'T');
    RETURN NULL;
  END IF;
  linha := CASE WHEN TG_OP = 'DELETE' THEN to_jsonb(OLD) ELSE to_jsonb(NEW) END;
  SELECT string_agg(linha ->> btrim(c), '|' ORDER BY o) INTO chave
    FROM unnest(string_to_array(TG_ARGV[0], ',')) WITH ORDINALITY AS t(c, o);
  IF TG_NARGS > 1 AND TG_ARGV[1] <> '' THEN
    omitir := string_to_array(TG_ARGV[1], ',');
    linha := linha - omitir;
  END IF;
  INSERT INTO espelho_fila (tabela, pk, op, dados)
  VALUES (aba, coalesce(chave, ''), left(TG_OP, 1), CASE WHEN TG_OP = 'DELETE' THEN NULL ELSE linha END);
  RETURN NULL;
END $$;
-- +goose StatementEnd

-- Tabelas espelhadas (a lista de colunas exibidas fica em internal/model/espelho).
CREATE TRIGGER espelho_cargos      AFTER INSERT OR UPDATE OR DELETE ON cargos      FOR EACH ROW EXECUTE FUNCTION espelho_registrar('id');
-- Usuários: presença/leituras mudam a toda hora e não interessam à planilha (só nome, cargo e ativo).
CREATE TRIGGER espelho_usuarios    AFTER INSERT OR DELETE ON usuarios FOR EACH ROW
  EXECUTE FUNCTION espelho_registrar('id', 'senha_hash,senha_algoritmo,senha_salt_legado,sessao_versao,notif_lido_ate,presenca_status,ultimo_ativo_em');
CREATE TRIGGER espelho_usuarios_up AFTER UPDATE ON usuarios FOR EACH ROW
  WHEN (OLD.nome IS DISTINCT FROM NEW.nome OR OLD.cargo_id IS DISTINCT FROM NEW.cargo_id OR OLD.ativo IS DISTINCT FROM NEW.ativo)
  EXECUTE FUNCTION espelho_registrar('id', 'senha_hash,senha_algoritmo,senha_salt_legado,sessao_versao,notif_lido_ate,presenca_status,ultimo_ativo_em');
CREATE TRIGGER espelho_setores     AFTER INSERT OR UPDATE OR DELETE ON setores     FOR EACH ROW EXECUTE FUNCTION espelho_registrar('id');
CREATE TRIGGER espelho_caixas      AFTER INSERT OR UPDATE OR DELETE ON caixas      FOR EACH ROW EXECUTE FUNCTION espelho_registrar('numero');
CREATE TRIGGER espelho_processos   AFTER INSERT OR UPDATE OR DELETE ON processos   FOR EACH ROW EXECUTE FUNCTION espelho_registrar('id');
CREATE TRIGGER espelho_pendencias  AFTER INSERT OR UPDATE OR DELETE ON pendencias  FOR EACH ROW EXECUTE FUNCTION espelho_registrar('id');
CREATE TRIGGER espelho_pend_pedidos AFTER INSERT OR UPDATE OR DELETE ON pendencia_pedidos FOR EACH ROW EXECUTE FUNCTION espelho_registrar('id');
CREATE TRIGGER espelho_buscas      AFTER INSERT OR UPDATE OR DELETE ON perdido_buscas FOR EACH ROW EXECUTE FUNCTION espelho_registrar('id');
CREATE TRIGGER espelho_plano_cx    AFTER INSERT OR UPDATE OR DELETE ON perdido_plano_caixas FOR EACH ROW EXECUTE FUNCTION espelho_registrar('busca_id,caixa');
CREATE TRIGGER espelho_plano_it    AFTER INSERT OR UPDATE OR DELETE ON perdido_plano_itens  FOR EACH ROW EXECUTE FUNCTION espelho_registrar('busca_id,pop,caixa');
CREATE TRIGGER espelho_verif       AFTER INSERT OR UPDATE OR DELETE ON perdido_verificacoes FOR EACH ROW EXECUTE FUNCTION espelho_registrar('busca_id,caixa');
CREATE TRIGGER espelho_os_rec      AFTER INSERT OR UPDATE OR DELETE ON os_recorrentes FOR EACH ROW EXECUTE FUNCTION espelho_registrar('id');
CREATE TRIGGER espelho_os          AFTER INSERT OR UPDATE OR DELETE ON ordens_servico FOR EACH ROW EXECUTE FUNCTION espelho_registrar('id');
CREATE TRIGGER espelho_os_ev       AFTER INSERT OR UPDATE OR DELETE ON os_eventos     FOR EACH ROW EXECUTE FUNCTION espelho_registrar('id');
CREATE TRIGGER espelho_notif       AFTER INSERT OR UPDATE OR DELETE ON notificacoes   FOR EACH ROW EXECUTE FUNCTION espelho_registrar('id');
CREATE TRIGGER espelho_auditoria   AFTER INSERT ON auditoria FOR EACH ROW EXECUTE FUNCTION espelho_registrar('id', '', 'auditoria');

-- TRUNCATE (ex.: recarga do ETL) esvazia a aba correspondente.
CREATE TRIGGER espelho_t_cargos     AFTER TRUNCATE ON cargos     FOR EACH STATEMENT EXECUTE FUNCTION espelho_registrar('');
CREATE TRIGGER espelho_t_usuarios   AFTER TRUNCATE ON usuarios   FOR EACH STATEMENT EXECUTE FUNCTION espelho_registrar('');
CREATE TRIGGER espelho_t_setores    AFTER TRUNCATE ON setores    FOR EACH STATEMENT EXECUTE FUNCTION espelho_registrar('');
CREATE TRIGGER espelho_t_caixas     AFTER TRUNCATE ON caixas     FOR EACH STATEMENT EXECUTE FUNCTION espelho_registrar('');
CREATE TRIGGER espelho_t_processos  AFTER TRUNCATE ON processos  FOR EACH STATEMENT EXECUTE FUNCTION espelho_registrar('');
CREATE TRIGGER espelho_t_pendencias AFTER TRUNCATE ON pendencias FOR EACH STATEMENT EXECUTE FUNCTION espelho_registrar('');
CREATE TRIGGER espelho_t_pedidos    AFTER TRUNCATE ON pendencia_pedidos FOR EACH STATEMENT EXECUTE FUNCTION espelho_registrar('');
CREATE TRIGGER espelho_t_buscas     AFTER TRUNCATE ON perdido_buscas FOR EACH STATEMENT EXECUTE FUNCTION espelho_registrar('');
CREATE TRIGGER espelho_t_plano_cx   AFTER TRUNCATE ON perdido_plano_caixas FOR EACH STATEMENT EXECUTE FUNCTION espelho_registrar('');
CREATE TRIGGER espelho_t_plano_it   AFTER TRUNCATE ON perdido_plano_itens  FOR EACH STATEMENT EXECUTE FUNCTION espelho_registrar('');
CREATE TRIGGER espelho_t_verif      AFTER TRUNCATE ON perdido_verificacoes FOR EACH STATEMENT EXECUTE FUNCTION espelho_registrar('');
CREATE TRIGGER espelho_t_os_rec     AFTER TRUNCATE ON os_recorrentes FOR EACH STATEMENT EXECUTE FUNCTION espelho_registrar('');
CREATE TRIGGER espelho_t_os         AFTER TRUNCATE ON ordens_servico FOR EACH STATEMENT EXECUTE FUNCTION espelho_registrar('');
CREATE TRIGGER espelho_t_os_ev      AFTER TRUNCATE ON os_eventos     FOR EACH STATEMENT EXECUTE FUNCTION espelho_registrar('');
CREATE TRIGGER espelho_t_notif      AFTER TRUNCATE ON notificacoes   FOR EACH STATEMENT EXECUTE FUNCTION espelho_registrar('');

-- AUDIT: além do resumo ("cadastrou N processos"), a lista de QUAIS processos a ação envolveu.
ALTER TABLE auditoria ADD COLUMN processos text[] NOT NULL DEFAULT '{}';

-- Pedidos de rearquivo/desarquivo também podem chegar pela aba "Entrada" da planilha.
ALTER TABLE pendencia_pedidos DROP CONSTRAINT pendencia_pedidos_origem_check;
ALTER TABLE pendencia_pedidos ADD CONSTRAINT pendencia_pedidos_origem_check
  CHECK (origem IN ('manual', 'lote', 'txt', 'whatsapp', 'planilha'));

-- +goose Down
ALTER TABLE auditoria DROP COLUMN processos;
ALTER TABLE pendencia_pedidos DROP CONSTRAINT pendencia_pedidos_origem_check;
ALTER TABLE pendencia_pedidos ADD CONSTRAINT pendencia_pedidos_origem_check
  CHECK (origem IN ('manual', 'lote', 'txt', 'whatsapp'));
DROP FUNCTION espelho_registrar() CASCADE;
DROP TABLE espelho_fila;
DROP TABLE espelho_config;
