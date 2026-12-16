-- +goose Up
-- (instalação do zero: o search_path do banco, fixado na 00002, só vale para sessões novas)
SET LOCAL search_path = scoaci, public;
-- Memória do assistente da Tabela de Temporalidade: casos marcados como Certo/Errado pelos usuários.
-- Todo caso entra PENDENTE; só os APROVADOS pelo arquivista entram no contexto do assistente.
-- A tabela (Decreto 4.999/2025) segue sendo a fonte oficial: aqui só ficam códigos que existem nela.
CREATE TABLE tt_casos (
  id                 bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  descricao          text        NOT NULL CHECK (length(btrim(descricao)) BETWEEN 3 AND 600),
  cod_sugerido       text        NOT NULL CHECK (cod_sugerido ~ '^\d{3}\.\d{2}\.\d{2}\.\d{3}$'),
  tipologia_sugerida text        NOT NULL,
  cod_correto        text        CHECK (cod_correto IS NULL OR cod_correto ~ '^\d{3}\.\d{2}\.\d{2}\.\d{3}$'),
  tipologia_correta  text,
  resultado          text        NOT NULL CHECK (resultado IN ('certo', 'errado')),
  motivo             text        CHECK (motivo IS NULL OR length(motivo) <= 600),
  status             text        NOT NULL DEFAULT 'pendente' CHECK (status IN ('pendente', 'aprovado', 'rejeitado')),
  revisar            boolean     NOT NULL DEFAULT false,  -- aprovado contradito por uma correção: volta para o arquivista
  revisar_motivo     text,
  origem_id          bigint      REFERENCES tt_casos(id) ON DELETE SET NULL, -- caso lembrado em que a resposta se baseou
  confirmacoes       integer     NOT NULL DEFAULT 0 CHECK (confirmacoes >= 0),
  marcado_por        bigint      REFERENCES usuarios(id) ON DELETE SET NULL,
  marcado_em         timestamptz NOT NULL DEFAULT now(),
  revisado_por       bigint      REFERENCES usuarios(id) ON DELETE SET NULL,
  revisado_em        timestamptz,
  atualizado_em      timestamptz NOT NULL DEFAULT now(),
  CHECK (resultado = 'certo' OR (cod_correto IS NOT NULL AND tipologia_correta IS NOT NULL))
);
CREATE INDEX tt_casos_status_idx ON tt_casos (status, marcado_em DESC);
CREATE INDEX tt_casos_marcado_idx ON tt_casos (marcado_por, marcado_em DESC);
CREATE INDEX tt_casos_revisar_idx ON tt_casos (revisar) WHERE revisar;

-- +goose Down
DROP TABLE tt_casos;
