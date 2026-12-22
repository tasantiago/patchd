-- 0114: a pergunta "o que inicia sozinho" (docs/investigar.md). O catálogo do banco precisa
-- conhecer o sensor "inicializacao", ou a pergunta cai na regra e o painel mostra falha interna.
ALTER TABLE questions DROP CONSTRAINT questions_sensor_check;
ALTER TABLE questions ADD CONSTRAINT questions_sensor_check
    CHECK (sensor IN ('arquivo', 'processo', 'servico', 'registro', 'programa', 'extensoes', 'arquivo-usuario', 'compartilhamentos', 'inicializacao'));
