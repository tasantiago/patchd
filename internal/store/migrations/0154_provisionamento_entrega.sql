-- 0154: a entrega (docs/provisionamento.md): o relatório de conformidade como estava na hora, com quem recebeu. O que o computador virar depois não o muda.

ALTER TABLE provision_orders ADD COLUMN delivery jsonb;
