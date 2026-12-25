-- 0147: a leitura "Antes de formatar" (docs/antes-de-formatar.md). Como na 0117, o catálogo do banco precisa conhecer o sensor.
ALTER TABLE questions DROP CONSTRAINT questions_sensor_check;
ALTER TABLE questions ADD CONSTRAINT questions_sensor_check
    CHECK (sensor IN ('arquivo', 'processo', 'servico', 'registro', 'programa', 'extensoes', 'arquivo-usuario', 'compartilhamentos', 'inicializacao', 'certificados', 'so-aqui'));
