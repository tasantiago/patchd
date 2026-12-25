-- 0143: um token só, que vale dentro da rede e fora dela, pelo relé (pedido de 25/12/2026, docs/rele.md). Antes havia três: o da rede interna, o do
-- relé (uma máquina, 7 dias) e o dos dois. Os que já existem passam a valer dos dois lados, com o prazo, a quantidade e a revogação que tinham. As
-- duas colunas que os separavam ficam, sem uso; saem só as regras delas, que não deixariam renovar o do relé para mais de uma máquina.
ALTER TABLE enrollment_tokens
    DROP CONSTRAINT enrollment_tokens_relay_uso_unico,
    DROP CONSTRAINT enrollment_tokens_ambos;
COMMENT ON COLUMN enrollment_tokens.relay IS 'sem uso desde a migração 0143';
COMMENT ON COLUMN enrollment_tokens.both_ports IS 'sem uso desde a migração 0143';
