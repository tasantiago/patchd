-- 0173: as vezes em que o agente deixou de funcionar num computador, e como voltou (docs/recuperacao.md). Quem conta é a recuperação, que vigia o agente.
-- since é a hora em que ela viu, e identifica a ocorrência; sem fixed_at, ele ainda não voltou.
CREATE TABLE agent_recoveries (
    machine_id  text        NOT NULL REFERENCES machines (id) ON DELETE CASCADE,
    since       timestamptz NOT NULL,
    problem     text        NOT NULL,
    tries       integer     NOT NULL DEFAULT 0,
    fixed_at    timestamptz,
    ours        boolean     NOT NULL DEFAULT false,
    why         text        NOT NULL DEFAULT '',
    failure     text        NOT NULL DEFAULT '',
    reported_at timestamptz NOT NULL,
    PRIMARY KEY (machine_id, since)
);
CREATE INDEX agent_recoveries_quando ON agent_recoveries (since DESC);
