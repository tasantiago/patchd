-- 0121: as impressoras que a Central oferece (docs/impressoras.md). building é o prédio do patrimônio,
-- exato (vazio: de qualquer lugar); floor, o nome do andar como em Configuração > Localizações.

CREATE TABLE printers (
    id         bigint      GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    name       text        NOT NULL CHECK (char_length(name) BETWEEN 1 AND 80),
    path       text        NOT NULL,
    building   text        NOT NULL DEFAULT '',
    floor      text        NOT NULL DEFAULT '',
    note       text        NOT NULL DEFAULT '',
    updated_at timestamptz NOT NULL,
    updated_by text        NOT NULL
);

CREATE UNIQUE INDEX printers_caminho ON printers (lower(path));
