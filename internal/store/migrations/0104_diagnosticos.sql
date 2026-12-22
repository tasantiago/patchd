-- 0104: o diagnóstico da máquina para o atendimento (docs/diagnostico.md). Uma linha por job
-- diagnostico concluído: o retrato que o agente mandou (só fatos; o que é problema e o que fazer
-- é calculado na hora de mostrar). Ficam os últimos de cada máquina; a limpeza é do próprio
-- INSERT, e a máquina ou o job apagado leva os seus.

CREATE TABLE machine_diagnostics (
    job_id       bigint      PRIMARY KEY REFERENCES jobs (id) ON DELETE CASCADE,
    machine_id   text        NOT NULL REFERENCES machines (id) ON DELETE CASCADE,
    requested_by text        NOT NULL,
    received_at  timestamptz NOT NULL,
    data         jsonb       NOT NULL
);

CREATE INDEX machine_diagnostics_maquina ON machine_diagnostics (machine_id, received_at DESC, job_id DESC);
