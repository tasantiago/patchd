-- 0171: as paradas do que o patchd faz sozinho na BIOS (docs/bios-rotacao.md): a troca das senhas e o padrão da casa. Uma parada fica até alguém mandar
-- continuar; o escopo vazio é a de todos, e os outros são o nome de um modelo.

CREATE TABLE bios_auto_holds (
    kind       text        NOT NULL CHECK (kind IN ('senha', 'padrao')),
    scope      text        NOT NULL CHECK (char_length(scope) <= 300),
    reason     text        NOT NULL,
    held_at    timestamptz NOT NULL,
    resumed_at timestamptz,
    resumed_by text        NOT NULL DEFAULT '',
    PRIMARY KEY (kind, scope)
);
