-- 0161: a versão mínima da BIOS que a casa exige de cada modelo (docs/bios-versoes.md). A chave é a de internal/biosver. A data de publicação vai junto: é por ela
-- que se compara, quando a placa a informa.

CREATE TABLE bios_minimums (
    model    text        PRIMARY KEY CHECK (char_length(model) BETWEEN 1 AND 300),
    name     text        NOT NULL,
    version  text        NOT NULL CHECK (char_length(version) BETWEEN 1 AND 200),
    released date,
    set_by   text        NOT NULL,
    set_at   timestamptz NOT NULL
);
