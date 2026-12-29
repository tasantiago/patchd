-- 0165: o disco que o pen drive pode apagar sem perguntar (docs/provisionamento.md): os que o parque conhecia no computador na hora da autorização, o que ficou
-- autorizado e o que o pen drive encontrou.

ALTER TABLE provision_orders
    ADD COLUMN disks     jsonb NOT NULL DEFAULT '[]',
    ADD COLUMN disk_id   text  NOT NULL DEFAULT '',
    ADD COLUMN disk_seen jsonb,
    DROP CONSTRAINT provision_orders_stage_check,
    ADD CONSTRAINT provision_orders_stage_check CHECK (stage IN ('', 'comecou', 'copiado', 'outro-computador', 'parou', 'repetida', 'outro-disco'));
