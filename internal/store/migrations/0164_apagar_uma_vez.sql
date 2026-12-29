-- 0164: apagar sem perguntar vale uma vez (docs/provisionamento.md): quando o pen drive gastou a permissão, e em que partida do computador. Outra partida pede
-- que alguém libere, ou outro pen drive.

ALTER TABLE provision_orders
    ADD COLUMN wipe_at   timestamptz,
    ADD COLUMN wipe_boot text NOT NULL DEFAULT '';

ALTER TABLE provision_orders
    DROP CONSTRAINT provision_orders_stage_check,
    ADD CONSTRAINT provision_orders_stage_check CHECK (stage IN ('', 'comecou', 'copiado', 'outro-computador', 'parou', 'repetida'));
