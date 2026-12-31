-- 0180: os computadores sem os serviços do antivírus que a instituição cadastrou em Shield › Política (docs/antivirus-servicos.md). A primeira leitura
-- ruim cria a linha; opened_at só vem com uma leitura posterior que confirme. fixed: fechou porque os serviços voltaram.
CREATE TABLE antivirus_alerts (
    id         bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    machine_id text        NOT NULL REFERENCES machines (id) ON DELETE CASCADE,
    kind       text        NOT NULL CHECK (kind IN ('ausente', 'parado')),
    detail     text        NOT NULL,
    first_at   timestamptz NOT NULL,
    seen_at    timestamptz NOT NULL,
    opened_at  timestamptz,
    closed_at  timestamptz,
    fixed      boolean     NOT NULL DEFAULT false,
    ack_by     text        NOT NULL DEFAULT '',
    ack_note   text        NOT NULL DEFAULT '',
    ack_at     timestamptz
);
CREATE UNIQUE INDEX antivirus_alerts_um_aberto ON antivirus_alerts (machine_id) WHERE closed_at IS NULL;
CREATE INDEX antivirus_alerts_fechados ON antivirus_alerts (closed_at) WHERE closed_at IS NOT NULL;
