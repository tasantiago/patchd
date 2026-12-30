-- 0174: a conversa entre o técnico e quem está no computador, antes do acesso remoto (docs/conversa.md). Uma aberta por computador.
-- target é a conta que o técnico escolheu; account, a que recebeu (a única que lê e escreve).
CREATE TABLE talks (
    id           bigint      GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    machine_id   text        NOT NULL REFERENCES machines (id) ON DELETE CASCADE,
    opened_by    text        NOT NULL,
    opened_at    timestamptz NOT NULL,
    target       text        NOT NULL DEFAULT '',
    account      text        NOT NULL DEFAULT '',
    display_name text        NOT NULL DEFAULT '',
    seen_at      timestamptz, -- a página abriu na tela da pessoa pela primeira vez
    person_at    timestamptz, -- a última vez em que a página estava aberta
    busy_at      timestamptz, -- a última vez em que havia uma apresentação em tela cheia
    last_at      timestamptz NOT NULL, -- a última mensagem
    access_at    timestamptz, -- a pessoa autorizou uma Tela remota pedida nesta conversa
    closed_at    timestamptz,
    closed_by    text        NOT NULL DEFAULT '',
    outcome      text        NOT NULL DEFAULT '' CHECK (outcome IN ('', 'resolvida', 'acesso', 'encerrada', 'pessoa', 'parada'))
);
CREATE UNIQUE INDEX talks_aberta ON talks (machine_id) WHERE closed_at IS NULL;
CREATE INDEX talks_maquina ON talks (machine_id, opened_at DESC);
CREATE INDEX talks_quando ON talks (opened_at DESC);

CREATE TABLE talk_lines (
    id      bigint      GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    talk_id bigint      NOT NULL REFERENCES talks (id) ON DELETE CASCADE,
    at      timestamptz NOT NULL,
    who     text        NOT NULL CHECK (who IN ('ti', 'pessoa', 'aviso')),
    by_name text        NOT NULL DEFAULT '',
    body    text        NOT NULL
);
CREATE INDEX talk_lines_conversa ON talk_lines (talk_id, id);

-- A conversa nova acorda o agente, como o job novo (0062).
CREATE TRIGGER talks_canal AFTER INSERT ON talks FOR EACH ROW EXECUTE FUNCTION patchd_canal_job();
