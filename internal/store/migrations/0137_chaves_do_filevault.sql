-- 0137: as chaves de recuperação do FileVault de cada Mac (docs/filevault.md). O Mac a faz e a manda já fechada; só o servidor,
-- com a chave de guarda, abre. Chave nova não apaga a de antes: ela fica, como substituída.

CREATE TABLE disk_keys (
    id               bigint      GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    machine_id       text        NOT NULL REFERENCES machines (id) ON DELETE CASCADE,
    state            text        NOT NULL CHECK (state IN ('ativa', 'substituida', 'invalida')),
    escrow           bytea       NOT NULL,
    escrow_key_id    text        NOT NULL,
    job_id           bigint      NOT NULL, -- o pedido que a fez
    made_at          timestamptz NOT NULL, -- pelo relógio do Mac
    created_at       timestamptz NOT NULL,
    updated_at       timestamptz NOT NULL,
    checked_at       timestamptz,          -- a última vez que o Mac confirmou que ela abre o disco
    reveals          integer     NOT NULL DEFAULT 0,
    last_revealed_at timestamptz,
    last_revealed_by text        NOT NULL DEFAULT ''
);
CREATE UNIQUE INDEX disk_keys_ativa ON disk_keys (machine_id) WHERE state = 'ativa';
CREATE INDEX disk_keys_maquina ON disk_keys (machine_id, id DESC);
