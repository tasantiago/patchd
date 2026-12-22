-- 0112: avisos da TI para quem usa os computadores (docs/avisos.md): "a internet do prédio caiu,
-- volta às 14h". Aparecem na Central até vencer ou até alguém encerrar. building vazio: todos.

CREATE TABLE user_notices (
    id         bigint      GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    body       text        NOT NULL CHECK (char_length(body) BETWEEN 1 AND 300),
    level      text        NOT NULL CHECK (level IN ('info', 'atencao')),
    building   text        NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL,
    created_by text        NOT NULL,
    until_at   timestamptz NOT NULL,
    ended_at   timestamptz,
    ended_by   text        NOT NULL DEFAULT ''
);

CREATE INDEX user_notices_validos ON user_notices (until_at) WHERE ended_at IS NULL;
