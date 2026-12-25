-- 0145: os eventos de segurança que vão para o SIEM da instituição (docs/siem.md), se ele estiver ligado em Parâmetros. A trilha de auditoria tem a tabela
-- dela, e o envio só guarda até onde já mandou. Aqui ficam os que não são ação de ninguém: um computador que se registrou, uma credencial recusada, a
-- proteção que caiu. Saem da tabela uma semana depois.
CREATE TABLE security_events (
    id          bigint      GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    recorded_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    at          timestamptz NOT NULL,
    action      text        NOT NULL,
    machine_id  text        NOT NULL DEFAULT '',
    target      text        NOT NULL DEFAULT '',
    detail      text        NOT NULL DEFAULT '',
    remote      text        NOT NULL DEFAULT '',
    request_id  text        NOT NULL DEFAULT ''
);

-- Até onde cada fila já foi mandada, e como está o envio.
CREATE TABLE siem_state (
    only_one    boolean     PRIMARY KEY DEFAULT true CHECK (only_one),
    audit_id    bigint      NOT NULL,
    security_id bigint      NOT NULL,
    sent        bigint      NOT NULL DEFAULT 0,
    sent_at     timestamptz,
    failing     timestamptz,                 -- desde quando não consegue; null: está bem
    problem     text        NOT NULL DEFAULT ''
);
