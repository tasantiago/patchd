-- 0130: o que a pessoa achou do atendimento (docs/pedir-ajuda.md). Vazio: não respondeu.

ALTER TABLE help_tickets ADD COLUMN rating text NOT NULL DEFAULT '' CHECK (rating IN ('', 'bom', 'ruim'));
