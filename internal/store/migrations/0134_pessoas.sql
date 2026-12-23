-- 0134: o nome de quem usa cada computador, como o próprio sistema o mostra (docs/quem-ligou.md): quem atende
-- acha a pessoa pelo nome mesmo com o computador dela desligado. Sai junto com a linha, 180 dias depois do
-- último uso.

ALTER TABLE machine_people ADD COLUMN name text NOT NULL DEFAULT '' CHECK (char_length(name) <= 200);
