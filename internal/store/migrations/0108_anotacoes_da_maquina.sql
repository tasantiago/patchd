-- 0108: anotações da equipe sobre uma máquina (docs/linha-do-tempo.md): o que o próximo a
-- atender precisa saber. pinned: aparece no topo da página da máquina. A apagada fica, com quem
-- apagou, fora da tela.

CREATE TABLE machine_notes (
    id         bigint      GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    machine_id text        NOT NULL REFERENCES machines (id) ON DELETE CASCADE,
    created_at timestamptz NOT NULL,
    created_by text        NOT NULL,
    body       text        NOT NULL CHECK (char_length(body) BETWEEN 1 AND 2000),
    pinned     boolean     NOT NULL DEFAULT false,
    removed_at timestamptz,
    removed_by text        NOT NULL DEFAULT ''
);

CREATE INDEX machine_notes_maquina ON machine_notes (machine_id, id DESC) WHERE removed_at IS NULL;
