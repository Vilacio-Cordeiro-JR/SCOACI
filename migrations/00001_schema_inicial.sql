-- SCOACI — migração 00001: schema inicial (v0.2 — paridade com o Apps Script).
-- Goose roda esta migração dentro de UMA transação: se algo falhar, nada fica pela metade.
-- Convenções: timestamptz (UTC), estados TEXT + CHECK, nomes de pessoas guardados como TEXTO
-- (instantâneo, como no GAS: excluir um usuário não apaga nem quebra o histórico).

-- +goose Up
CREATE SCHEMA IF NOT EXISTS scoaci;
SET LOCAL search_path = scoaci, public;

CREATE EXTENSION IF NOT EXISTS citext WITH SCHEMA public;
CREATE EXTENSION IF NOT EXISTS pg_trgm WITH SCHEMA public;

CREATE DOMAIN caixa_num AS integer CHECK (VALUE BETWEEN 0 AND 12500);

-- 1. RBAC ---------------------------------------------------------------------
CREATE TABLE cargos (
  id              smallint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  nome            citext      NOT NULL UNIQUE CHECK (length(nome) BETWEEN 1 AND 30 AND nome !~ '^[=+@-]'),
  peso            smallint    NOT NULL CHECK (peso BETWEEN 1 AND 3),
  sistema         boolean     NOT NULL DEFAULT false,
  administrativo  boolean     NOT NULL DEFAULT false,
  codigo_os       char(2),
  criado_por      text,
  criado_em       timestamptz NOT NULL DEFAULT now(),
  atualizado_em   timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT adm_so_sistema CHECK (NOT administrativo OR sistema)
);

CREATE TABLE usuarios (
  id                bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  nome              citext      NOT NULL UNIQUE CHECK (length(btrim(nome)) BETWEEN 1 AND 60),
  cargo_id          smallint    NOT NULL REFERENCES cargos(id) ON DELETE RESTRICT,
  senha_hash        text        NOT NULL,
  senha_algoritmo   text        NOT NULL DEFAULT 'pbkdf2_sha256'
                    CHECK (senha_algoritmo IN ('pbkdf2_sha256', 'legado_sha256_salt', 'legado_sha256')),
  senha_salt_legado text,
  sessao_versao     integer     NOT NULL DEFAULT 1,
  ativo             boolean     NOT NULL DEFAULT true,
  presenca_status   text        NOT NULL DEFAULT 'offline' CHECK (presenca_status IN ('online', 'offline')),
  ultimo_ativo_em   timestamptz,
  notif_lido_ate    timestamptz NOT NULL DEFAULT now(),
  criado_em         timestamptz NOT NULL DEFAULT now(),
  atualizado_em     timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX usuarios_cargo_idx ON usuarios (cargo_id);

CREATE TABLE sessoes (
  id              bytea       PRIMARY KEY,
  usuario_id      bigint      NOT NULL REFERENCES usuarios(id) ON DELETE CASCADE,
  versao          integer     NOT NULL,
  persistente     boolean     NOT NULL DEFAULT false,
  expira_em       timestamptz NOT NULL,
  criado_em       timestamptz NOT NULL DEFAULT now(),
  ultimo_uso_em   timestamptz NOT NULL DEFAULT now(),
  ip              inet,
  user_agent      text
);
CREATE INDEX sessoes_usuario_idx ON sessoes (usuario_id);
CREATE INDEX sessoes_expira_idx  ON sessoes (expira_em);

CREATE TABLE login_bloqueios (
  chave           citext      PRIMARY KEY,
  tentativas      smallint    NOT NULL DEFAULT 0,
  bloqueado_ate   timestamptz,
  atualizado_em   timestamptz NOT NULL DEFAULT now()
);

-- 2. ACERVO -------------------------------------------------------------------
CREATE TABLE setores (
  id              smallint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  nome            citext      NOT NULL UNIQUE,
  grupo           text
);

CREATE TABLE caixas (
  numero          caixa_num   PRIMARY KEY,
  setor_id        smallint    REFERENCES setores(id) ON DELETE SET NULL,
  assunto         text,
  localizacao     text,
  observacao      text
);

CREATE TABLE processos (
  id              bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  numero          bigint      NOT NULL CHECK (numero > 0),
  ano             smallint    NOT NULL CHECK (ano BETWEEN 1900 AND 2100),
  caixa           caixa_num   REFERENCES caixas(numero),
  atualizado_em   timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT processos_numero_ano_uq UNIQUE (numero, ano)
);
CREATE INDEX processos_caixa_idx ON processos (caixa);

-- 3. PENDÊNCIAS (rearquivo / desarquivo) --------------------------------------
CREATE TABLE pendencias (
  id                bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  tipo              text        NOT NULL CHECK (tipo IN ('rearquivo', 'desarquivo')),
  processo_id       bigint      NOT NULL REFERENCES processos(id) ON DELETE RESTRICT,
  caixa             caixa_num   REFERENCES caixas(numero),
  status            text        NOT NULL DEFAULT 'pendente' CHECK (status IN ('pendente', 'concluido', 'perdido')),
  pedido_vezes      integer     NOT NULL DEFAULT 1 CHECK (pedido_vezes >= 1),
  registrado_por    text        NOT NULL,
  criado_em         timestamptz NOT NULL DEFAULT clock_timestamp(),
  ultimo_pedido_por text,
  ultimo_pedido_em  timestamptz,
  atendido_por      text,
  atendido_em       timestamptz,
  perdido_busca_id  bigint,
  CONSTRAINT pend_conclusao_ck CHECK (status <> 'concluido' OR atendido_em IS NOT NULL)
);
CREATE UNIQUE INDEX pend_aberta_uq   ON pendencias (processo_id, tipo) WHERE status = 'pendente';
CREATE INDEX pend_fila_idx           ON pendencias (tipo, criado_em)     WHERE status = 'pendente';
CREATE INDEX pend_concluidas_idx     ON pendencias (tipo, atendido_em DESC) WHERE status = 'concluido';
CREATE INDEX pend_perdido_idx        ON pendencias (perdido_busca_id) WHERE perdido_busca_id IS NOT NULL;

CREATE TABLE pendencia_pedidos (
  id              bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  pendencia_id    bigint      NOT NULL REFERENCES pendencias(id) ON DELETE CASCADE,
  usuario         text        NOT NULL,
  caixa_informada caixa_num,
  origem          text        NOT NULL DEFAULT 'manual' CHECK (origem IN ('manual', 'lote', 'txt', 'whatsapp')),
  criado_em       timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX pend_pedidos_pend_idx ON pendencia_pedidos (pendencia_id);

-- 4. PROCESSOS PERDIDOS -------------------------------------------------------
CREATE TABLE perdido_buscas (
  id                bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  codigo            text        NOT NULL UNIQUE,
  processo_id       bigint      NOT NULL REFERENCES processos(id) ON DELETE RESTRICT,
  caixa_origem      caixa_num   NOT NULL REFERENCES caixas(numero),
  raio              smallint    NOT NULL DEFAULT 5 CHECK (raio BETWEEN 1 AND 50),
  status            text        NOT NULL DEFAULT 'em_pesquisa' CHECK (status IN ('em_pesquisa', 'encontrado', 'esgotado')),
  plano_versao      smallint    NOT NULL DEFAULT 2,
  requisitado_vezes integer     NOT NULL DEFAULT 1 CHECK (requisitado_vezes >= 1),
  busca_anterior_id bigint      REFERENCES perdido_buscas(id) ON DELETE SET NULL,
  pendencia_id      bigint      REFERENCES pendencias(id) ON DELETE SET NULL,
  registrado_por    text        NOT NULL,
  ultima_requisicao_por text,
  ultima_requisicao_em  timestamptz,
  editado_por       text,
  caixa_encontrada  caixa_num   REFERENCES caixas(numero),
  criado_em         timestamptz NOT NULL DEFAULT now(),
  atualizado_em     timestamptz NOT NULL DEFAULT now(),
  encerrado_em      timestamptz,
  CONSTRAINT busca_encerramento_ck CHECK ((status = 'em_pesquisa') = (encerrado_em IS NULL)),
  CONSTRAINT busca_achado_ck       CHECK ((status = 'encontrado') = (caixa_encontrada IS NOT NULL))
);
CREATE UNIQUE INDEX busca_ativa_uq ON perdido_buscas (processo_id) WHERE status = 'em_pesquisa';
CREATE INDEX busca_processo_hist_idx ON perdido_buscas (processo_id, encerrado_em DESC);

ALTER TABLE pendencias ADD CONSTRAINT pend_perdido_fk FOREIGN KEY (perdido_busca_id) REFERENCES perdido_buscas(id) ON DELETE SET NULL;

CREATE TABLE perdido_plano_caixas (
  busca_id        bigint      NOT NULL REFERENCES perdido_buscas(id) ON DELETE CASCADE,
  caixa           caixa_num   NOT NULL REFERENCES caixas(numero),
  PRIMARY KEY (busca_id, caixa)
);

CREATE TABLE perdido_plano_itens (
  busca_id        bigint      NOT NULL,
  caixa           caixa_num   NOT NULL,
  pop             smallint    NOT NULL CHECK (pop BETWEEN 1 AND 4),
  ordem           smallint    NOT NULL,
  motivo          text        NOT NULL,
  manual          boolean     NOT NULL DEFAULT false,
  PRIMARY KEY (busca_id, pop, caixa),
  FOREIGN KEY (busca_id, caixa) REFERENCES perdido_plano_caixas(busca_id, caixa) ON DELETE CASCADE,
  CONSTRAINT manual_so_pop4 CHECK (NOT manual OR pop = 4)
);

CREATE TABLE perdido_verificacoes (
  busca_id        bigint      NOT NULL,
  caixa           caixa_num   NOT NULL,
  encontrado      boolean     NOT NULL,
  etapa           smallint    NOT NULL CHECK (etapa BETWEEN 1 AND 4),
  operador        text        NOT NULL,
  verificado_em   timestamptz NOT NULL DEFAULT clock_timestamp(),
  PRIMARY KEY (busca_id, caixa),
  FOREIGN KEY (busca_id) REFERENCES perdido_buscas(id) ON DELETE CASCADE  -- histórico sobrevive à edição do plano
);
CREATE INDEX verif_caixa_idx ON perdido_verificacoes (caixa, verificado_em DESC);

-- 5. ORDENS DE SERVIÇO --------------------------------------------------------
CREATE TABLE os_sequencias (
  chave           smallint    PRIMARY KEY,
  ultimo          integer     NOT NULL DEFAULT 0
);
INSERT INTO os_sequencias (chave, ultimo) VALUES (0, 0);

CREATE TABLE os_recorrentes (
  id                bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  nome              text        NOT NULL CHECK (length(nome) BETWEEN 1 AND 60),
  classe_servico    text        NOT NULL CHECK (length(classe_servico) <= 80),
  descricao         text        NOT NULL CHECK (length(descricao) <= 1500),
  prioridade        smallint    NOT NULL DEFAULT 2 CHECK (prioridade BETWEEN 1 AND 5),
  dias_semana       smallint[]  NOT NULL CHECK (dias_semana <@ ARRAY[0,1,2,3,4,5,6]::smallint[] AND cardinality(dias_semana) > 0),
  horarios          text[]      NOT NULL CHECK (cardinality(horarios) BETWEEN 1 AND 24),
  destinos          text[]      NOT NULL DEFAULT '{}',
  ativo             boolean     NOT NULL DEFAULT true,
  ativo_desde       timestamptz NOT NULL DEFAULT now(),
  criado_por        text        NOT NULL,
  criado_cargo      text        NOT NULL DEFAULT 'ADM',
  ultima_ocorrencia text,
  ultima_geracao_em timestamptz,
  criado_em         timestamptz NOT NULL DEFAULT now(),
  atualizado_em     timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE ordens_servico (
  id                   bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  codigo               text        NOT NULL UNIQUE,
  sequencial           integer     NOT NULL UNIQUE,
  classe_servico       text        NOT NULL CHECK (length(classe_servico) <= 80),
  descricao            text        NOT NULL CHECK (length(descricao) <= 1500),
  prioridade           smallint    NOT NULL CHECK (prioridade BETWEEN 1 AND 5),
  status               text        NOT NULL DEFAULT 'pendente'
                       CHECK (status IN ('pendente', 'agendada', 'em_andamento', 'concluida', 'recusada')),
  solicitante_nome     text        NOT NULL,
  solicitante_cargo    text        NOT NULL,
  destinos             text[]      NOT NULL DEFAULT '{}',
  atendido_por         text,
  atendido_em          timestamptz,
  agendado_para        timestamptz,
  agendado_por         text,
  agendado_obs         text        CHECK (agendado_obs IS NULL OR length(agendado_obs) <= 300),
  recusado_por         text,
  recusado_em          timestamptz,
  justificativa_recusa text        CHECK (justificativa_recusa IS NULL OR length(justificativa_recusa) BETWEEN 5 AND 500),
  concluido_por        text,
  concluido_em         timestamptz,
  recorrente_id        bigint      REFERENCES os_recorrentes(id) ON DELETE SET NULL,
  recorrente_nome      text,
  ocorrencia           text,
  ocorrencia_chave     text        UNIQUE,
  versao               integer     NOT NULL DEFAULT 1,
  criado_em            timestamptz NOT NULL DEFAULT clock_timestamp(),
  atualizado_em        timestamptz NOT NULL DEFAULT clock_timestamp(),
  aberta               boolean     GENERATED ALWAYS AS (status IN ('pendente', 'agendada', 'em_andamento')) STORED,
  CONSTRAINT os_recusa_ck    CHECK (status <> 'recusada' OR justificativa_recusa IS NOT NULL),
  CONSTRAINT os_agenda_ck    CHECK (status <> 'agendada' OR agendado_para IS NOT NULL),
  CONSTRAINT os_conclusao_ck CHECK (status <> 'concluida' OR concluido_em IS NOT NULL)
);
CREATE INDEX os_abertas_idx  ON ordens_servico (prioridade DESC, criado_em) WHERE aberta;
CREATE INDEX os_fechadas_idx ON ordens_servico (atualizado_em DESC) WHERE NOT aberta;

CREATE TABLE os_eventos (
  id              bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  os_id           bigint      NOT NULL REFERENCES ordens_servico(id) ON DELETE CASCADE,
  acao            text        NOT NULL,
  status_de       text        NOT NULL DEFAULT '',
  status_para     text        NOT NULL DEFAULT '',
  usuario         text        NOT NULL,
  observacao      text        NOT NULL DEFAULT '',
  criado_em       timestamptz NOT NULL DEFAULT clock_timestamp()
);
CREATE INDEX os_eventos_os_idx ON os_eventos (os_id, id);

-- 6. NOTIFICAÇÕES -------------------------------------------------------------
CREATE TABLE notificacoes (
  id              bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  tipo            text        NOT NULL,
  titulo          text        NOT NULL CHECK (length(titulo) <= 120),
  corpo           text        NOT NULL DEFAULT '' CHECK (length(corpo) <= 300),
  autor           text        NOT NULL DEFAULT '',
  destinos        text[]      NOT NULL DEFAULT '{}',
  criado_em       timestamptz NOT NULL DEFAULT clock_timestamp()
);
CREATE INDEX notif_criado_idx ON notificacoes (criado_em DESC);

CREATE TABLE notificacao_leituras (
  notificacao_id  bigint      NOT NULL REFERENCES notificacoes(id) ON DELETE CASCADE,
  usuario_id      bigint      NOT NULL REFERENCES usuarios(id) ON DELETE CASCADE,
  lida_em         timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (usuario_id, notificacao_id)
);

CREATE TABLE usuario_push (
  usuario_id      bigint      NOT NULL REFERENCES usuarios(id) ON DELETE CASCADE,
  canal           text        NOT NULL CHECK (canal IN ('ntfy', 'whatsapp')),
  destino         text        NOT NULL,
  ativo           boolean     NOT NULL DEFAULT true,
  atualizado_em   timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (usuario_id, canal)
);
CREATE UNIQUE INDEX usuario_push_whatsapp_uq ON usuario_push (destino) WHERE canal = 'whatsapp';

-- 7. AUDITORIA (somente inserção) ---------------------------------------------
CREATE TABLE auditoria (
  id              bigint GENERATED ALWAYS AS IDENTITY,
  criado_em       timestamptz NOT NULL DEFAULT now(),
  usuario         text        NOT NULL DEFAULT 'Sistema',
  acao            text        NOT NULL,
  detalhes        text        NOT NULL DEFAULT '',
  ip              text,
  PRIMARY KEY (id, criado_em)
) PARTITION BY RANGE (criado_em);
CREATE TABLE auditoria_padrao PARTITION OF auditoria DEFAULT;
CREATE INDEX auditoria_usuario_idx ON auditoria (usuario, criado_em DESC);

-- 8. INTEGRAÇÕES --------------------------------------------------------------
CREATE TABLE whatsapp_eventos (
  id              bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  instancia       text        NOT NULL,
  evento_id       text        NOT NULL,
  tipo            text        NOT NULL,
  remetente       text,
  payload         jsonb       NOT NULL,
  recebido_em     timestamptz NOT NULL DEFAULT now(),
  processado_em   timestamptz,
  erro            text,
  CONSTRAINT whatsapp_evento_uq UNIQUE (instancia, evento_id)
);

-- 9. REGRAS NO BANCO ----------------------------------------------------------
-- Encerra a busca automaticamente: "encontrado" na hora; "esgotado" quando todas as caixas foram verificadas.
-- +goose StatementBegin
CREATE FUNCTION trg_verificacao_encerra() RETURNS trigger LANGUAGE plpgsql SET search_path = scoaci, public AS $$
BEGIN
  IF NEW.encontrado THEN
    UPDATE perdido_buscas SET status = 'encontrado', caixa_encontrada = NEW.caixa, encerrado_em = NEW.verificado_em, atualizado_em = now()
     WHERE id = NEW.busca_id AND status = 'em_pesquisa';
  ELSIF NOT EXISTS (
          SELECT 1 FROM perdido_plano_caixas pc
           WHERE pc.busca_id = NEW.busca_id
             AND NOT EXISTS (SELECT 1 FROM perdido_verificacoes v WHERE v.busca_id = pc.busca_id AND v.caixa = pc.caixa)) THEN
    UPDATE perdido_buscas SET status = 'esgotado', encerrado_em = NEW.verificado_em, atualizado_em = now()
     WHERE id = NEW.busca_id AND status = 'em_pesquisa';
  ELSE
    UPDATE perdido_buscas SET atualizado_em = now() WHERE id = NEW.busca_id;
  END IF;
  RETURN NEW;
END $$;
-- +goose StatementEnd
CREATE TRIGGER verificacao_encerra AFTER INSERT ON perdido_verificacoes FOR EACH ROW EXECUTE FUNCTION trg_verificacao_encerra();

-- +goose StatementBegin
CREATE FUNCTION trg_verificacao_so_ativa() RETURNS trigger LANGUAGE plpgsql SET search_path = scoaci, public AS $$
BEGIN
  PERFORM 1 FROM perdido_buscas WHERE id = NEW.busca_id AND status = 'em_pesquisa' FOR UPDATE;
  IF NOT FOUND THEN RAISE EXCEPTION 'busca % não está em pesquisa', NEW.busca_id USING ERRCODE = 'check_violation'; END IF;
  PERFORM 1 FROM perdido_plano_caixas WHERE busca_id = NEW.busca_id AND caixa = NEW.caixa;
  IF NOT FOUND THEN RAISE EXCEPTION 'caixa % fora do plano da busca %', NEW.caixa, NEW.busca_id USING ERRCODE = 'foreign_key_violation'; END IF;
  RETURN NEW;
END $$;
-- +goose StatementEnd
CREATE TRIGGER verificacao_so_ativa BEFORE INSERT ON perdido_verificacoes FOR EACH ROW EXECUTE FUNCTION trg_verificacao_so_ativa();

-- Nunca ficar sem ADM ativo.
-- +goose StatementBegin
CREATE FUNCTION trg_garante_adm() RETURNS trigger LANGUAGE plpgsql SET search_path = scoaci, public AS $$
BEGIN
  IF NOT EXISTS (SELECT 1 FROM usuarios u JOIN cargos c ON c.id = u.cargo_id WHERE c.administrativo AND u.ativo) THEN
    RAISE EXCEPTION 'operação deixaria o sistema sem ADM ativo' USING ERRCODE = 'check_violation';
  END IF;
  RETURN NULL;
END $$;
-- +goose StatementEnd
CREATE CONSTRAINT TRIGGER garante_adm AFTER UPDATE OR DELETE ON usuarios
  DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION trg_garante_adm();

-- +goose StatementBegin
CREATE FUNCTION trg_atualizado_em() RETURNS trigger LANGUAGE plpgsql SET search_path = scoaci, public AS $$
BEGIN NEW.atualizado_em := now(); RETURN NEW; END $$;
-- +goose StatementEnd
CREATE TRIGGER usuarios_atualizado BEFORE UPDATE ON usuarios       FOR EACH ROW EXECUTE FUNCTION trg_atualizado_em();
CREATE TRIGGER cargos_atualizado   BEFORE UPDATE ON cargos         FOR EACH ROW EXECUTE FUNCTION trg_atualizado_em();
CREATE TRIGGER rec_atualizado      BEFORE UPDATE ON os_recorrentes FOR EACH ROW EXECUTE FUNCTION trg_atualizado_em();

-- 10. CARGA INICIAL -----------------------------------------------------------
INSERT INTO cargos (nome, peso, sistema, administrativo, codigo_os) VALUES
  ('Operador', 1, true, false, '05'),
  ('Supervisor', 2, true, false, '02'),
  ('ADM', 3, true, true, '01');

INSERT INTO caixas (numero) SELECT g FROM generate_series(0, 12500) g;

-- +goose Down
DROP SCHEMA IF EXISTS scoaci CASCADE;
