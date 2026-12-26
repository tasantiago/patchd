-- 0146: quando cada queda começou em cada computador (docs/lentidao.md, "Começou depois de uma atualização"). O agente só manda o que caiu nos
-- últimos 7 dias; aqui fica a primeira vez, para comparar com o que foi instalado antes.

CREATE TABLE crash_onsets (
    machine_id text        NOT NULL REFERENCES machines (id) ON DELETE CASCADE,
    kind       text        NOT NULL, -- programa, sistema ou video
    name       text        NOT NULL, -- o programa, em minúsculas; vazio nos outros
    label      text        NOT NULL DEFAULT '',
    version    text        NOT NULL DEFAULT '',
    first_at   timestamptz,          -- null: já caía quando o patchd começou a anotar
    last_at    timestamptz NOT NULL,
    PRIMARY KEY (machine_id, kind, name)
);
CREATE INDEX crash_onsets_last_idx ON crash_onsets (last_at);

-- O que já caía antes desta versão não começou hoje.
INSERT INTO crash_onsets (machine_id, kind, name, label, version, last_at)
SELECT DISTINCT ON (1, 2, 3) e.machine_id,
       CASE c->>'kind' WHEN 'travou' THEN 'programa' ELSE c->>'kind' END,
       CASE WHEN c->>'kind' IN ('programa', 'travou') THEN lower(coalesce(c->>'name', '')) ELSE '' END,
       coalesce(c->>'name', ''), coalesce(c->>'version', ''), (c->>'last')::timestamptz
  FROM machine_experience e, jsonb_array_elements(CASE jsonb_typeof(e.data->'crashes') WHEN 'array' THEN e.data->'crashes' ELSE '[]' END) c
 WHERE c->>'kind' IN ('programa', 'travou', 'sistema', 'video') AND (c->>'kind' NOT IN ('programa', 'travou') OR coalesce(c->>'name', '') <> '')
 ORDER BY 1, 2, 3, 6 DESC;
