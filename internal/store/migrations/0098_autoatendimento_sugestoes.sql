-- 0098: sugestões de programa no autoatendimento. O usuário que não acha na loja o programa de
-- que precisa sugere à TI (o nome e, se quiser, para que precisa). A TI responde: vai avaliar,
-- incluído ou recusado, com o motivo, que o usuário vê na Central de software. A sugestão é da
-- conta (o usuário vê as dele de qualquer máquina); a máquina fica como referência e, se o
-- registro dela for apagado, a sugestão continua.

CREATE TABLE selfservice_suggestions (
    id           bigserial   PRIMARY KEY,
    machine_id   text        REFERENCES machines (id) ON DELETE SET NULL,
    account      text        NOT NULL,
    name         text        NOT NULL CHECK (char_length(name) BETWEEN 2 AND 100),
    detail       text        NOT NULL DEFAULT '' CHECK (char_length(detail) <= 500),
    state        text        NOT NULL DEFAULT 'nova',
    created_at   timestamptz NOT NULL DEFAULT now(),
    answered_at  timestamptz,
    answered_by  text        NOT NULL DEFAULT '',
    note         text        NOT NULL DEFAULT '' CHECK (char_length(note) <= 400),
    CHECK (state IN ('nova', 'avaliando', 'adicionado', 'recusado'))
);

CREATE INDEX selfservice_suggestions_open_idx ON selfservice_suggestions (created_at) WHERE state IN ('nova', 'avaliando');
CREATE INDEX selfservice_suggestions_user_idx ON selfservice_suggestions (lower(account), id DESC);
