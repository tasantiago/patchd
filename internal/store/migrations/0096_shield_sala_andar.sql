-- 0096: o andar de cada sala no ranking do Shield (a faixa onde está a maioria das máquinas
-- dela, nos prédios com mais de uma faixa): a Central mostra as 3 primeiras salas do andar da
-- pessoa e a posição da sala dela. Nas outras linhas, vazio.
ALTER TABLE shield_rankings ADD COLUMN floor text NOT NULL DEFAULT '';
