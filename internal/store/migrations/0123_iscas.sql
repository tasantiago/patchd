-- 0123: as iscas contra sequestro de arquivos que alguém mexeu (docs/isca.md). Uma linha por disparo; o
-- agente repete o aviso por 24 horas, e a hora diz que é o mesmo.

CREATE TABLE bait_hits (
    id          bigint      GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    machine_id  text        NOT NULL REFERENCES machines (id) ON DELETE CASCADE,
    at          timestamptz NOT NULL,
    received_at timestamptz NOT NULL,
    folder      text        NOT NULL,
    what        text[]      NOT NULL,
    writers     jsonb       NOT NULL,
    isolated    boolean     NOT NULL,
    error       text        NOT NULL DEFAULT '',
    UNIQUE (machine_id, at)
);
CREATE INDEX bait_hits_recebida ON bait_hits (received_at);
