-- 0160: o roteiro da casa (docs/provisionamento.md): os passos que só a equipe conhece, antes de formatar e depois que o computador volta, e o termo de
-- responsabilidade que sai no relatório de entrega. Uma linha só. Em cada ficha, os passos já feitos, com quem os fez e quando.

CREATE TABLE provision_playbook (
    id         integer     PRIMARY KEY DEFAULT 1 CHECK (id = 1),
    before     text[]      NOT NULL DEFAULT '{}',
    after      text[]      NOT NULL DEFAULT '{}',
    terms      text        NOT NULL DEFAULT '' CHECK (char_length(terms) <= 6000),
    updated_at timestamptz NOT NULL,
    updated_by text        NOT NULL
);

ALTER TABLE provision_orders ADD COLUMN steps jsonb NOT NULL DEFAULT '[]';
