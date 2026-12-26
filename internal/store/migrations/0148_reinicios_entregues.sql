-- 0148: os reinícios pedidos pelo patchd, por hora de entrega. O aviso de queda em massa confere a cada passada quem está fora porque foi
-- mandado reiniciar; antes, olhava só os 1.000 jobs mais novos, e num parque grande reiniciar um prédio virava alarme falso.
CREATE INDEX jobs_reinicio_idx ON jobs (delivered_at) WHERE type IN ('reboot', 'desligar') AND delivered_at IS NOT NULL;
