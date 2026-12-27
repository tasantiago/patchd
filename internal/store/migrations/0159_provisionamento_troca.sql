-- 0159: a troca de computador (docs/provisionamento.md): o novo substitui um que já está no parque. O nome fica guardado, porque o registro do antigo pode
-- ser aposentado depois.

ALTER TABLE provision_orders
    ADD COLUMN replaces_id text REFERENCES machines (id) ON DELETE SET NULL,
    ADD COLUMN replaces    text NOT NULL DEFAULT '';
CREATE INDEX provision_orders_troca ON provision_orders (replaces_id) WHERE replaces_id IS NOT NULL;
