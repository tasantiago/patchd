-- 0124: o segundo fator do login do painel (docs/segundo-fator.md): o segredo do autenticador, cifrado com
-- a chave mestra das integrações e preso à conta, e os códigos de reserva, só o hash.

CREATE TABLE panel_factors (
    source     text        NOT NULL,
    username   text        NOT NULL,
    secret     bytea       NOT NULL,
    codes      text[]      NOT NULL,
    enabled_at timestamptz NOT NULL,
    last_step  bigint      NOT NULL DEFAULT 0,
    used_at    timestamptz,
    PRIMARY KEY (source, username)
);
