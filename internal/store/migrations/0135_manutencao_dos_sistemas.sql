-- 0135: a manutenção programada de um sistema (docs/sistemas.md). A pessoa sabe antes, e o que cai dentro da janela não
-- é surpresa para ninguém: a queda fica marcada como prevista, sem aviso e fora da conta de disponibilidade. Se a
-- janela acaba e o sistema não volta, a prevista se encerra ali e começa uma queda de verdade.

ALTER TABLE systems
    ADD COLUMN maint_from  timestamptz,
    ADD COLUMN maint_until timestamptz,
    ADD COLUMN maint_note  text NOT NULL DEFAULT '' CHECK (char_length(maint_note) <= 160),
    ADD CONSTRAINT systems_manutencao CHECK ((maint_from IS NULL) = (maint_until IS NULL) AND (maint_from IS NULL OR maint_until > maint_from));

ALTER TABLE system_outages ADD COLUMN planned boolean NOT NULL DEFAULT false;
