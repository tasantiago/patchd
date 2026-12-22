-- 0109: "avise quando ligar" (docs/telegram.md): quem pediu, pelo robô, para saber quando uma
-- máquina desligada voltar a fazer contato. Uma linha por pessoa e máquina; some ao avisar ou ao
-- vencer.

CREATE TABLE telegram_return_watch (
    machine_id  text        NOT NULL REFERENCES machines (id) ON DELETE CASCADE,
    telegram_id bigint      NOT NULL,
    created_at  timestamptz NOT NULL,
    expires_at  timestamptz NOT NULL,
    PRIMARY KEY (machine_id, telegram_id)
);
