-- 0125: a senha do administrador de fábrica de cada Windows (docs/admin-local.md): uma por computador,
-- sorteada aqui e guardada fechada. Só o servidor, com a chave de guarda, abre.

CREATE TABLE local_admin_passwords (
    id               bigint      GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    machine_id       text        NOT NULL REFERENCES machines (id) ON DELETE CASCADE,
    state            text        NOT NULL CHECK (state IN ('pendente', 'ativa', 'incerta', 'falhou', 'substituida')),
    escrow           bytea       NOT NULL,
    escrow_key_id    text        NOT NULL,
    created_at       timestamptz NOT NULL,
    created_by       text        NOT NULL,
    updated_at       timestamptz NOT NULL,
    job_id           bigint      NOT NULL DEFAULT 0,
    result           text        NOT NULL DEFAULT '',
    reveals          integer     NOT NULL DEFAULT 0,
    last_revealed_at timestamptz,
    last_revealed_by text        NOT NULL DEFAULT ''
);
CREATE UNIQUE INDEX local_admin_passwords_pendente ON local_admin_passwords (machine_id) WHERE state = 'pendente';
CREATE UNIQUE INDEX local_admin_passwords_ativa ON local_admin_passwords (machine_id) WHERE state = 'ativa';
CREATE INDEX local_admin_passwords_maquina ON local_admin_passwords (machine_id, id DESC);
