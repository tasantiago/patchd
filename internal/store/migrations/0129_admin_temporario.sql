-- 0129: quem ficou administrador de um computador por tempo limitado (docs/admin-temporario.md): quem
-- deu, por quê, e quando acabou. ticket_id: o pedido de ajuda, quando nasceu dele (0: não).

CREATE TABLE temp_admins (
    id         bigint      GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    machine_id text        NOT NULL REFERENCES machines (id) ON DELETE CASCADE,
    account    text        NOT NULL,
    minutes    integer     NOT NULL,
    reason     text        NOT NULL,
    ticket_id  bigint      NOT NULL DEFAULT 0,
    given_by   text        NOT NULL,
    given_at   timestamptz NOT NULL,
    job_id     bigint      NOT NULL,
    state      text        NOT NULL CHECK (state IN ('enviado', 'ativo', 'encerrado', 'falhou')),
    since      timestamptz,
    until      timestamptz,
    ended_at   timestamptz,
    result     text        NOT NULL DEFAULT ''
);
CREATE UNIQUE INDEX temp_admins_aberto ON temp_admins (machine_id, lower(account)) WHERE state IN ('enviado', 'ativo');
CREATE INDEX temp_admins_maquina ON temp_admins (machine_id, id DESC);
CREATE INDEX temp_admins_quando ON temp_admins (given_at DESC);
