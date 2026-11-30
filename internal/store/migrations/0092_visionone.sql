-- 0092: a integração com o Trend Vision One (docs/visionone.md), só leitura. O token é um
-- envelope HPKE com a chave mestra das integrações (PATCHD_INTEGRATIONS_KEY_FILE), fora do
-- banco: o painel nunca o devolve. Cada sincronização troca o retrato de cada seção que deu
-- certo (endpoints, CVEs dos dispositivos, risco); a que falhou fica como estava. machine_id é
-- o vínculo com a máquina do patchd (pelo nome curto único ou pelo IP único): só diz de quem é
-- a informação, não funde identidades.
CREATE TABLE visionone_integration (
    id                smallint    PRIMARY KEY DEFAULT 1 CHECK (id = 1),
    enabled           boolean     NOT NULL DEFAULT false,
    region            text        NOT NULL DEFAULT 'us' CHECK (region ~ '^[a-z]{2,3}$'),
    sealed_token      bytea,
    interval_hours    smallint    NOT NULL DEFAULT 6 CHECK (interval_hours BETWEEN 1 AND 168),
    updated_by        text        NOT NULL DEFAULT '',
    updated_at        timestamptz NOT NULL DEFAULT now(),
    sync_requested_at timestamptz,
    last_sync_at      timestamptz,
    last_status       jsonb       NOT NULL DEFAULT '{}'
);

CREATE TABLE visionone_endpoints (
    agent_guid         text PRIMARY KEY CHECK (agent_guid <> ''),
    name               text NOT NULL,
    type               text NOT NULL DEFAULT '',
    os_name            text NOT NULL DEFAULT '',
    os_platform        text NOT NULL DEFAULT '',
    ips                text[] NOT NULL DEFAULT '{}',
    isolation          text NOT NULL DEFAULT '',
    epp_status         text NOT NULL DEFAULT '',
    epp_version        text NOT NULL DEFAULT '',
    epp_component      text NOT NULL DEFAULT '',
    epp_products       text NOT NULL DEFAULT '',
    epp_policy         text NOT NULL DEFAULT '',
    epp_last_connected timestamptz,
    epp_last_scanned   timestamptz,
    edr_connectivity   text NOT NULL DEFAULT '',
    edr_status         text NOT NULL DEFAULT '',
    edr_last_connected timestamptz,
    machine_id         text REFERENCES machines (id) ON DELETE SET NULL,
    match_via          text NOT NULL DEFAULT ''
);
CREATE INDEX visionone_endpoints_machine ON visionone_endpoints (machine_id) WHERE machine_id IS NOT NULL;

CREATE TABLE visionone_device_cves (
    device_id         text NOT NULL,
    device_name       text NOT NULL,
    cve_id            text NOT NULL CHECK (cve_id ~ '^CVE-[0-9]{4}-[0-9]{4,}$'),
    cvss              numeric(3,1),
    exploit_activity  text NOT NULL DEFAULT '',
    event_risk        text NOT NULL DEFAULT '',
    mitigation_status text NOT NULL DEFAULT '',
    exploit_attempts  integer NOT NULL DEFAULT 0,
    published_at      timestamptz,
    kbs               text[] NOT NULL DEFAULT '{}',
    linux             jsonb NOT NULL DEFAULT '[]',
    machine_id        text REFERENCES machines (id) ON DELETE SET NULL,
    match_via         text NOT NULL DEFAULT '',
    PRIMARY KEY (device_id, cve_id)
);
CREATE INDEX visionone_device_cves_machine ON visionone_device_cves (machine_id) WHERE machine_id IS NOT NULL;
CREATE INDEX visionone_device_cves_cve ON visionone_device_cves (cve_id);

CREATE TABLE visionone_risk (
    device_id   text PRIMARY KEY,
    device_name text NOT NULL,
    os          text NOT NULL DEFAULT '',
    risk_score  integer NOT NULL,
    machine_id  text REFERENCES machines (id) ON DELETE SET NULL,
    match_via   text NOT NULL DEFAULT ''
);
CREATE INDEX visionone_risk_machine ON visionone_risk (machine_id) WHERE machine_id IS NOT NULL;
