-- 0158: os programas do setor (docs/provisionamento.md). A ficha diz em que grupos da Padronização o computador entra quando volta: ele volta com um registro
-- novo, e sem isso sairia dos grupos em que o antigo estava.

ALTER TABLE provision_orders ADD COLUMN standards bigint[] NOT NULL DEFAULT '{}';
