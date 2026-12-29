-- O pen drive ligado depois de a autorização vencer ouve que não, e a ficha passa a dizer isso em vez de "a instalação começou".
ALTER TABLE provision_orders
    DROP CONSTRAINT provision_orders_stage_check,
    ADD CONSTRAINT provision_orders_stage_check CHECK (stage IN ('', 'comecou', 'copiado', 'outro-computador', 'parou', 'repetida', 'outro-disco', 'falhou', 'sem-autorizacao'));
