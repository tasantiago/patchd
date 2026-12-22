-- 0107: pedir ajuda (docs/pedir-ajuda.md). help_tickets: o atendimento aberto por quem usa o
-- computador, pela Central. help_events: o histórico (o que a TI fez, respondeu e anotou);
-- public diz o que a pessoa vê. A máquina apagada não leva o atendimento.

CREATE TABLE help_tickets (
    id          bigint      GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    machine_id  text        REFERENCES machines (id) ON DELETE SET NULL,
    account     text        NOT NULL,
    person      text        NOT NULL DEFAULT '',
    category    text        NOT NULL,
    body        text        NOT NULL,
    contact     text        NOT NULL DEFAULT '',
    state       text        NOT NULL CHECK (state IN ('novo', 'atendendo', 'resolvido', 'cancelado')),
    level       smallint    NOT NULL DEFAULT 1 CHECK (level IN (1, 2)),
    assigned    text        NOT NULL DEFAULT '',
    created_at  timestamptz NOT NULL,
    updated_at  timestamptz NOT NULL,
    assigned_at timestamptz,
    closed_at   timestamptz,
    closed_by   text        NOT NULL DEFAULT '',
    version     integer     NOT NULL DEFAULT 1
);

CREATE INDEX help_tickets_abertos ON help_tickets (created_at) WHERE state IN ('novo', 'atendendo');
CREATE INDEX help_tickets_conta ON help_tickets (lower(account), id DESC);
CREATE INDEX help_tickets_maquina ON help_tickets (machine_id, id DESC);

CREATE TABLE help_events (
    id        bigint      GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    ticket_id bigint      NOT NULL REFERENCES help_tickets (id) ON DELETE CASCADE,
    at        timestamptz NOT NULL,
    by_name   text        NOT NULL,
    kind      text        NOT NULL,
    body      text        NOT NULL DEFAULT '',
    public    boolean     NOT NULL DEFAULT false
);

CREATE INDEX help_events_pedido ON help_events (ticket_id, id);
