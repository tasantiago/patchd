-- 0122: computador isolado da rede (docs/isolar.md). Uma linha por isolamento: quem pediu, por quê e
-- até quando; quando o agente confirmou; e como terminou.

CREATE TABLE machine_isolations (
    id           bigint      GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    machine_id   text        NOT NULL REFERENCES machines (id) ON DELETE CASCADE,
    reason       text        NOT NULL DEFAULT '' CHECK (char_length(reason) <= 500),
    requested_at timestamptz NOT NULL,
    requested_by text        NOT NULL,
    job_id       bigint      NOT NULL DEFAULT 0,
    until        timestamptz NOT NULL,
    seen_at      timestamptz,
    proven       boolean     NOT NULL DEFAULT false,
    release_at   timestamptz,
    release_by   text        NOT NULL DEFAULT '',
    ended_at     timestamptz,
    ended_how    text        NOT NULL DEFAULT '' CHECK (ended_how IN ('', 'liberado', 'prazo', 'local', 'falhou', 'cancelado')),
    detail       text        NOT NULL DEFAULT ''
);

CREATE UNIQUE INDEX machine_isolations_aberto ON machine_isolations (machine_id) WHERE ended_at IS NULL;
CREATE INDEX machine_isolations_maquina ON machine_isolations (machine_id, id DESC);
CREATE INDEX machine_isolations_fim ON machine_isolations (ended_at);
