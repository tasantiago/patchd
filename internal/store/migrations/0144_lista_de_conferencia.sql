-- 0144: a lista de computadores contra a qual o parque é conferido (docs/cobertura.md): a do AD, do ITSM ou do patrimônio, colada ou enviada por quem
-- administra. Uma só: a nova toma o lugar da anterior. Só o nome, o serial, o tombo, o sistema e o último uso; o resto do arquivo não é guardado.
CREATE TABLE coverage_list (
    only_one    boolean     PRIMARY KEY DEFAULT true CHECK (only_one),
    items       jsonb       NOT NULL,
    source      text        NOT NULL DEFAULT '', -- o nome do arquivo; vazio: colada
    columns     text        NOT NULL DEFAULT '', -- as colunas usadas
    disabled    integer     NOT NULL DEFAULT 0,  -- contas desabilitadas, que ficaram de fora
    uploaded_by text        NOT NULL,
    uploaded_at timestamptz NOT NULL
);

-- Quem não precisa do agente (um servidor cuidado por outra ferramenta, por exemplo): sai da conta. name: em minúsculas, com * no lugar do que varia.
CREATE TABLE coverage_exempt (
    name       text        PRIMARY KEY CHECK (length(name) BETWEEN 3 AND 64),
    reason     text        NOT NULL DEFAULT '',
    created_by text        NOT NULL,
    created_at timestamptz NOT NULL
);
