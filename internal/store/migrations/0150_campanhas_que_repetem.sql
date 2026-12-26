-- 0150: campanhas que repetem. Cada execução é uma campanha; origin_id liga as de um conjunto à primeira delas (nula nela mesma). Sem chave
-- estrangeira: excluir a primeira não mexe nas outras. A repetição é uma por conjunto, e leva os dados da execução mais nova.
ALTER TABLE campaigns ADD COLUMN origin_id bigint;
CREATE INDEX campaigns_origin_idx ON campaigns (origin_id) WHERE origin_id IS NOT NULL;

CREATE TABLE campaign_repeats (
    origin_id     bigint      PRIMARY KEY,
    kind          text        NOT NULL CHECK (kind IN ('semana', 'mes', 'patch')),
    days          smallint    NOT NULL DEFAULT 0,
    day           smallint    NOT NULL DEFAULT 0,
    start_min     integer     NOT NULL CHECK (start_min BETWEEN 0 AND 1439),
    tz            text        NOT NULL,
    all_buildings boolean     NOT NULL DEFAULT false,
    next_at       timestamptz NOT NULL,
    note          text        NOT NULL DEFAULT '',
    note_at       timestamptz,
    set_by        text        NOT NULL,
    set_at        timestamptz NOT NULL DEFAULT now()
);
