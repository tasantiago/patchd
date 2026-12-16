-- 0103: o terminal pelo Telegram, com a permissão do usuário da máquina (docs/terminal.md,
-- "Pelo Telegram, com a permissão do usuário"). Uma linha por pedido: o job terminal-pergunta,
-- a permissão (o que vai em cada comando e o agente confere), quem pediu, o motivo, o prazo e
-- a resposta de quem estava na máquina. Permitido, a sessão do terminal (terminal_sessions)
-- é aberta para quem pediu, até o prazo; os comandos ficam no registro de sempre.

CREATE TABLE telegram_terminals (
    job_id       bigint      PRIMARY KEY REFERENCES jobs (id) ON DELETE CASCADE,
    consent      text        NOT NULL UNIQUE CHECK (consent ~ '^[0-9a-f]{32}$'),
    machine_id   text        NOT NULL,
    username     text        NOT NULL,
    source       text        NOT NULL,
    telegram_id  bigint      NOT NULL,
    reason       text        NOT NULL CHECK (char_length(reason) <= 200),
    until        timestamptz NOT NULL,
    state        text        NOT NULL DEFAULT 'aguardando' CHECK (state IN ('aguardando', 'permitido', 'negado', 'encerrado')),
    answer       text        NOT NULL DEFAULT '' CHECK (char_length(answer) <= 500),
    session_id   bigint,
    created_at   timestamptz NOT NULL,
    decided_at   timestamptz
);

CREATE INDEX telegram_terminals_ativo ON telegram_terminals (telegram_id, created_at DESC) WHERE state = 'permitido';
