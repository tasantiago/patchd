-- 0133: os sistemas da instituição que o servidor confere (docs/sistemas.md). A situação fica aqui, e não
-- só na memória de quem confere: todos os servidores do mesmo banco mostram o mesmo. status vazio: ainda
-- não respondeu nenhuma vez.

CREATE TABLE systems (
    id         bigint      GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    name       text        NOT NULL CHECK (char_length(name) BETWEEN 2 AND 60),
    address    text        NOT NULL CHECK (char_length(address) BETWEEN 3 AND 300),
    hint       text        NOT NULL DEFAULT '' CHECK (char_length(hint) <= 160),
    shown      boolean     NOT NULL DEFAULT true,
    balloon    boolean     NOT NULL DEFAULT false,
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    updated_by text        NOT NULL,
    status     text        NOT NULL DEFAULT '' CHECK (status IN ('', 'ok', 'fora')),
    since      timestamptz,
    checked_at timestamptz,
    took_ms    integer     NOT NULL DEFAULT 0,
    slow       boolean     NOT NULL DEFAULT false,
    reason     text        NOT NULL DEFAULT '',
    note       text        NOT NULL DEFAULT '',
    cert_until timestamptz
);

CREATE UNIQUE INDEX systems_nome ON systems (lower(name));

CREATE TABLE system_outages (
    id         bigint      GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    system_id  bigint      NOT NULL REFERENCES systems (id) ON DELETE CASCADE,
    started_at timestamptz NOT NULL,
    ended_at   timestamptz,
    reason     text        NOT NULL DEFAULT ''
);

CREATE UNIQUE INDEX system_outages_aberta ON system_outages (system_id) WHERE ended_at IS NULL;
CREATE INDEX system_outages_inicio ON system_outages (started_at);
