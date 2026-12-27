-- 0155: a mensagem de cada ficha no canal do Telegram (docs/telegram.md): o robô a atualiza, em vez de mandar uma nova a cada passo. channel_state é o estado
-- que ela mostra, e channel_at, a mudança da ficha que ela já conta.

ALTER TABLE provision_orders
    ADD COLUMN channel_chat  bigint NOT NULL DEFAULT 0,
    ADD COLUMN channel_msg   bigint NOT NULL DEFAULT 0,
    ADD COLUMN channel_state text   NOT NULL DEFAULT '',
    ADD COLUMN channel_at    timestamptz;
