-- 0106: programas não autorizados (docs/programas-nao-autorizados.md). software_rules: a lista
-- do admin. software_exceptions: a máquina que pode ter o programa de uma regra.
-- software_findings: o que o inventário atual de cada máquina tem e a lista não autoriza;
-- first_seen é quando apareceu, e at_rule diz que já estava lá quando a regra foi criada (não é
-- novidade para avisar).

CREATE TABLE software_rules (
    id         bigint      GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    name       text        NOT NULL,
    publisher  text        NOT NULL DEFAULT '',
    os         text        NOT NULL DEFAULT '' CHECK (os IN ('', 'windows', 'linux', 'darwin')),
    reason     text        NOT NULL DEFAULT '',
    created_by text        NOT NULL,
    created_at timestamptz NOT NULL
);

CREATE UNIQUE INDEX software_rules_uma ON software_rules (lower(name), lower(publisher), os);

CREATE TABLE software_exceptions (
    rule_id    bigint      NOT NULL REFERENCES software_rules (id) ON DELETE CASCADE,
    machine_id text        NOT NULL REFERENCES machines (id) ON DELETE CASCADE,
    created_by text        NOT NULL,
    created_at timestamptz NOT NULL,
    PRIMARY KEY (rule_id, machine_id)
);

CREATE INDEX software_exceptions_maquina ON software_exceptions (machine_id);

CREATE TABLE software_findings (
    id           bigint      GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    machine_id   text        NOT NULL REFERENCES machines (id) ON DELETE CASCADE,
    rule_id      bigint      NOT NULL REFERENCES software_rules (id) ON DELETE CASCADE,
    name         text        NOT NULL,
    source       text        NOT NULL DEFAULT '',
    publisher    text        NOT NULL DEFAULT '',
    version      text        NOT NULL DEFAULT '',
    scope        text        NOT NULL DEFAULT '',
    uninstall    text        NOT NULL DEFAULT '',
    product_code text        NOT NULL DEFAULT '',
    user_name    text        NOT NULL DEFAULT '',
    at_rule      boolean     NOT NULL DEFAULT false,
    first_seen   timestamptz NOT NULL,
    last_seen    timestamptz NOT NULL,
    UNIQUE (machine_id, rule_id, name, source)
);

CREATE INDEX software_findings_regra ON software_findings (rule_id);
CREATE INDEX software_findings_quando ON software_findings (first_seen DESC);
