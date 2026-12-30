-- 0178: as vezes em que alguém mexeu na conta de suporte de um computador por fora do patchd (docs/admin-local.md): o que mudou, e o que o
-- patchd fez. Enquanto não volta ao normal, closed_at é nulo.
CREATE TABLE support_incidents (
    id         bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    machine_id text        NOT NULL REFERENCES machines (id) ON DELETE CASCADE,
    account    text        NOT NULL,
    problems   text[]      NOT NULL,
    at         timestamptz NOT NULL,
    tries      integer     NOT NULL DEFAULT 0,
    tried_at   timestamptz,
    failure    text        NOT NULL DEFAULT '',
    held       boolean     NOT NULL DEFAULT false,
    closed_at  timestamptz,
    fixed      boolean     NOT NULL DEFAULT false
);
CREATE UNIQUE INDEX support_incidents_aberta ON support_incidents (machine_id) WHERE closed_at IS NULL;
CREATE INDEX support_incidents_maquina ON support_incidents (machine_id, id DESC);
CREATE INDEX support_incidents_quando ON support_incidents (at DESC);
