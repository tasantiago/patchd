-- 0179: o que vale diferente num computador, por decisão de um administrador, com o motivo (docs/excecoes.md). A que terminou fica, para a investigação.
CREATE TABLE machine_exceptions (
    id           bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    kind         text        NOT NULL CHECK (kind IN ('tela', 'bios')),
    machine_id   text        NOT NULL REFERENCES machines (id) ON DELETE CASCADE,
    account      text        NOT NULL DEFAULT '',
    reason       text        NOT NULL,
    created_by   text        NOT NULL,
    created_at   timestamptz NOT NULL,
    until        timestamptz,
    ended_at     timestamptz,
    ended_by     text        NOT NULL DEFAULT '',
    end_reason   text        NOT NULL DEFAULT '',
    uses         integer     NOT NULL DEFAULT 0,
    last_used_at timestamptz,
    last_used_by text        NOT NULL DEFAULT ''
);
CREATE UNIQUE INDEX machine_exceptions_aberta ON machine_exceptions (kind, machine_id) WHERE ended_at IS NULL;
CREATE INDEX machine_exceptions_maquina ON machine_exceptions (machine_id, id DESC);
