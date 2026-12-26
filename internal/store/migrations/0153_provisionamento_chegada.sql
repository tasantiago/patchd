-- 0153: o computador que volta formatado (docs/provisionamento.md): o registro novo dele, quando chegou, e o que ele era antes, escrito na hora em que a
-- ficha foi feita (o registro antigo pode ser aposentado ou mesclado depois).

ALTER TABLE provision_orders
    ADD COLUMN previous       text NOT NULL DEFAULT '',
    ADD COLUMN new_machine_id text REFERENCES machines (id) ON DELETE SET NULL,
    ADD COLUMN installed_at   timestamptz;
CREATE INDEX provision_orders_nova ON provision_orders (new_machine_id);
