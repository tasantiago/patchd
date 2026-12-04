-- 0095: a pergunta das pastas compartilhadas (Windows). O catálogo do banco não tinha o sensor
-- "compartilhamentos": a pergunta caía na regra do sensor e o painel mostrava a falha interna.
ALTER TABLE questions DROP CONSTRAINT questions_sensor_check;
ALTER TABLE questions ADD CONSTRAINT questions_sensor_check
    CHECK (sensor IN ('arquivo', 'processo', 'servico', 'registro', 'programa', 'extensoes', 'arquivo-usuario', 'compartilhamentos'));
