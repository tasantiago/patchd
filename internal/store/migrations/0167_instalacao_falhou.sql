-- O instalador do Linux conta quando para com erro.
ALTER TABLE provision_orders
    DROP CONSTRAINT provision_orders_stage_check,
    ADD CONSTRAINT provision_orders_stage_check CHECK (stage IN ('', 'comecou', 'copiado', 'outro-computador', 'parou', 'repetida', 'outro-disco', 'falhou'));
