-- 0172: a senha da BIOS que o técnico digita (docs/bios-senha.md, seção 15). Nasce na ficha de provisionamento, antes de o computador ter agente, fechada para a
-- chave de guarda, como as outras. Quando ele volta com senha na BIOS, ela entra em bios_passwords como a de hoje (guard_id) e é trocada pela definitiva;
-- trocada, a linha fecha.
CREATE TABLE provision_bios_passwords (
    order_id      bigint      PRIMARY KEY REFERENCES provision_orders (id),
    escrow        bytea       NOT NULL,
    escrow_key_id text        NOT NULL CHECK (escrow_key_id ~ '^[0-9a-f]{12}$'),
    created_at    timestamptz NOT NULL,
    created_by    text        NOT NULL,
    guard_id      bigint      REFERENCES bios_passwords (id) ON DELETE SET NULL,
    closed_at     timestamptz
);
CREATE INDEX provision_bios_abertas ON provision_bios_passwords (order_id) WHERE closed_at IS NULL;
