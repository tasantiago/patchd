-- 0127: a demora para ligar e os programas que fecham sozinhos (docs/lentidao.md): a última leitura de
-- cada computador, como o agente a mandou.

CREATE TABLE machine_experience (
    machine_id text        PRIMARY KEY REFERENCES machines (id) ON DELETE CASCADE,
    data       jsonb       NOT NULL,
    seen_at    timestamptz NOT NULL
);
