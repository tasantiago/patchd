-- 0116: computador roubado, perdido ou não localizado (docs/desaparecidos.md). Com o caso aberto, o
-- servidor guarda de onde ele falou (rede, endereço, quem estava usando) e avisa; e a máquina não
-- pode ser aposentada, porque a credencial deixaria de valer e ela nunca mais daria sinal.

CREATE TABLE missing_cases (
    id         bigint      GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    machine_id text        NOT NULL REFERENCES machines (id) ON DELETE CASCADE,
    kind       text        NOT NULL CHECK (kind IN ('roubado', 'perdido', 'nao-localizado')),
    note       text        NOT NULL DEFAULT '' CHECK (char_length(note) <= 1000),
    opened_at  timestamptz NOT NULL,
    opened_by  text        NOT NULL,
    closed_at  timestamptz,
    closed_by  text        NOT NULL DEFAULT '',
    close_note text        NOT NULL DEFAULT '' CHECK (char_length(close_note) <= 1000)
);

CREATE UNIQUE INDEX missing_cases_aberto ON missing_cases (machine_id) WHERE closed_at IS NULL;
CREATE INDEX missing_cases_maquina ON missing_cases (machine_id, id DESC);

-- Um lugar por linha: o mesmo endereço, com as mesmas pessoas, só conta de novo.
CREATE TABLE missing_sightings (
    id       bigint      GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    case_id  bigint      NOT NULL REFERENCES missing_cases (id) ON DELETE CASCADE,
    first_at timestamptz NOT NULL,
    last_at  timestamptz NOT NULL,
    contacts integer     NOT NULL DEFAULT 1,
    relay    boolean     NOT NULL,
    addr     text        NOT NULL,
    net      text        NOT NULL,
    people   text        NOT NULL,
    UNIQUE (case_id, relay, addr, net, people)
);
CREATE INDEX missing_sightings_novas ON missing_sightings (first_at);
