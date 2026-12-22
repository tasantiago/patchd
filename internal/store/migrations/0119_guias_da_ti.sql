-- 0119: "Como fazer" (docs/como-fazer.md): os guias curtos que a TI escreve e a pessoa lê na Central.
-- help_guide_votes: ajudou ou não, um voto por conta em cada guia. A conta vai como resumo SHA-256: o
-- voto conta uma vez, e a tabela não diz quem leu o quê.

CREATE TABLE help_guides (
    id         bigint      GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    title      text        NOT NULL CHECK (char_length(title) BETWEEN 1 AND 80),
    body       text        NOT NULL CHECK (char_length(body) BETWEEN 1 AND 2000),
    category   text        NOT NULL,
    updated_at timestamptz NOT NULL,
    updated_by text        NOT NULL
);

CREATE UNIQUE INDEX help_guides_titulo ON help_guides (lower(title));

CREATE TABLE help_guide_votes (
    guide_id bigint      NOT NULL REFERENCES help_guides (id) ON DELETE CASCADE,
    voter    text        NOT NULL,
    helped   boolean     NOT NULL,
    at       timestamptz NOT NULL,
    PRIMARY KEY (guide_id, voter)
);
