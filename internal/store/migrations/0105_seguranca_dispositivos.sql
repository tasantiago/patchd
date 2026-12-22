-- 0105: a segurança dos dispositivos (docs/seguranca-dispositivos.md). machine_posture: a última
-- coleta de cada máquina (só fatos; o que é problema é calculado na hora, com a política de
-- agora) e o último resultado conhecido de cada conferência, para saber o que mudou.
-- machine_posture_events: cada mudança, para o histórico da máquina e os avisos.

CREATE TABLE machine_posture (
    machine_id text        PRIMARY KEY REFERENCES machines (id) ON DELETE CASCADE,
    data       jsonb       NOT NULL,
    levels     jsonb       NOT NULL,
    changed_at timestamptz NOT NULL,
    seen_at    timestamptz NOT NULL
);

CREATE TABLE machine_posture_events (
    id         bigint      GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    machine_id text        NOT NULL REFERENCES machines (id) ON DELETE CASCADE,
    at         timestamptz NOT NULL,
    check_id   text        NOT NULL,
    from_level text        NOT NULL,
    to_level   text        NOT NULL,
    worse      boolean     NOT NULL,
    detail     text        NOT NULL DEFAULT ''
);

CREATE INDEX machine_posture_events_maquina ON machine_posture_events (machine_id, id DESC);
CREATE INDEX machine_posture_events_quando ON machine_posture_events (at DESC);
