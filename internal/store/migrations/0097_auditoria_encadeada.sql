-- 0097: a trilha de auditoria à prova de adulteração. Cada evento leva o hash do anterior
-- (prev_hash) e o próprio (hash): SHA-256 dos campos, cada um precedido do tamanho em bytes
-- (sem separador ambíguo), na ordem: prev_hash, id, at (UTC, microssegundos), username, source,
-- action, target, detail, remote, request_id. Apagar ou alterar um evento do meio quebra a
-- corrente (a conferência aponta onde). O UPDATE continua recusado (0032).
--
-- O gatilho trava (advisory lock da transação), lê o último hash e só então tira o id da
-- sequência: com gravações ao mesmo tempo, a ordem dos ids é a ordem da corrente. Os eventos
-- de antes desta migração ficam sem hash (legado); a corrente começa no primeiro depois dela.
-- Apagar os mais antigos (retenção) não quebra nada; apagar os mais novos não aparece na
-- corrente: é para isso a âncora diária no log do servidor (o último id e o último hash).
ALTER TABLE audit_events ADD COLUMN prev_hash text NOT NULL DEFAULT '';
ALTER TABLE audit_events ADD COLUMN hash text NOT NULL DEFAULT '';

CREATE FUNCTION audit_event_hash(prev text, id bigint, at timestamptz, username text, source text, action text,
                                 target text, detail text, remote text, request_id text) RETURNS text
LANGUAGE sql STABLE AS $$
    SELECT encode(sha256(convert_to(string_agg(octet_length(v)::text || ':' || v, '' ORDER BY n), 'UTF8')), 'hex')
      FROM unnest(ARRAY[coalesce(prev, ''), id::text, to_char(at AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS.US'),
                        coalesce(username, ''), coalesce(source, ''), coalesce(action, ''), coalesce(target, ''),
                        coalesce(detail, ''), coalesce(remote, ''), coalesce(request_id, '')]) WITH ORDINALITY AS t(v, n)
$$;

CREATE FUNCTION audit_events_encadeia() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    anterior text;
BEGIN
    PERFORM pg_advisory_xact_lock(7243042097);
    SELECT hash INTO anterior FROM audit_events WHERE hash <> '' ORDER BY id DESC LIMIT 1;
    NEW.id := nextval(pg_get_serial_sequence('audit_events', 'id'));
    NEW.prev_hash := coalesce(anterior, '');
    NEW.hash := audit_event_hash(NEW.prev_hash, NEW.id, NEW.at, NEW.username, NEW.source, NEW.action,
                                 NEW.target, NEW.detail, NEW.remote, NEW.request_id);
    RETURN NEW;
END;
$$;

CREATE TRIGGER audit_events_encadeia BEFORE INSERT ON audit_events
    FOR EACH ROW EXECUTE FUNCTION audit_events_encadeia();
