-- 0102: os jobs pedidos pelo robô do Telegram que esperam o resultado (docs/telegram.md,
-- "Suporte pelo robô"). Quando o job chega a um estado final, o robô manda o resultado na
-- conversa privada de quem pediu e apaga a linha. Sem o job (máquina apagada), some junto.

CREATE TABLE telegram_job_watch (
    job_id      bigint      PRIMARY KEY REFERENCES jobs (id) ON DELETE CASCADE,
    machine_id  text        NOT NULL,
    telegram_id bigint      NOT NULL,
    created_at  timestamptz NOT NULL
);
