-- 0126: o pedido que alguém da TI abriu por quem ligou (docs/pedir-ajuda.md). Vazio: a própria pessoa
-- abriu, pela Central.

ALTER TABLE help_tickets ADD COLUMN opened_by text NOT NULL DEFAULT '';
