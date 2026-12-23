-- 0138: a senha que a conta de suporte tem hoje em todos os Macs (docs/admin-local.md), para o patchd assumir a que já existe sem
-- ninguém ir até eles. Só o envelope, fechado para a chave de guarda; uma linha por conta.

CREATE TABLE mac_support_passwords (
    account       text        PRIMARY KEY,
    escrow        bytea       NOT NULL,
    escrow_key_id text        NOT NULL,
    set_at        timestamptz NOT NULL,
    set_by        text        NOT NULL
);
