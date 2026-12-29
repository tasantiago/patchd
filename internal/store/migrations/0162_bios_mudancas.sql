-- 0162: o que mudou na BIOS de cada computador, de um inventário para o seguinte, e se foi o patchd que pediu (docs/bios-mudancas.md).

CREATE TABLE bios_changes (
    id         bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    machine_id text        NOT NULL REFERENCES machines (id) ON DELETE CASCADE,
    at         timestamptz NOT NULL,
    name       text        NOT NULL,
    from_value text        NOT NULL,
    to_value   text        NOT NULL,
    weaker     boolean     NOT NULL,
    cause      text        NOT NULL CHECK (cause IN ('patchd', 'versao', 'por_fora')),
    job_id     bigint
);
CREATE INDEX bios_changes_maquina ON bios_changes (machine_id, id DESC);
CREATE INDEX bios_changes_quando ON bios_changes (at DESC);
