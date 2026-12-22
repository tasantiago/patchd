-- 0113: respostas prontas do atendimento (docs/pedir-ajuda.md). {nome} vira o primeiro nome de quem
-- pediu. Sem nenhuma linha, o painel oferece as sugestões que vêm com ele.

CREATE TABLE help_canned (
    id         bigint      GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    title      text        NOT NULL CHECK (char_length(title) BETWEEN 1 AND 60),
    body       text        NOT NULL CHECK (char_length(body) BETWEEN 1 AND 1000),
    created_at timestamptz NOT NULL,
    created_by text        NOT NULL
);

CREATE UNIQUE INDEX help_canned_titulo ON help_canned (lower(title));
