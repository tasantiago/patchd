-- 0090: remove o teto de 50 registros do token da rede interna e do relé.
-- Como nos tokens comuns, max_uses = 0 representa usos ilimitados. A separação
-- dos modos continua: um token both_ports não pode ser também relay (uso único).
-- Os limites escolhidos para tokens existentes são preservados.
ALTER TABLE enrollment_tokens
    DROP CONSTRAINT enrollment_tokens_ambos,
    ADD CONSTRAINT enrollment_tokens_ambos
        CHECK (NOT both_ports OR (NOT relay AND max_uses >= 0));
