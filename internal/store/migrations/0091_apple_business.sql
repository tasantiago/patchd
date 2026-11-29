-- Apple Business uses the existing PostgreSQL, inventory and campaign identities.
-- Secrets are HPKE envelopes; their master private key lives outside this database.
CREATE TABLE apple_business_integrations (
    id smallint PRIMARY KEY DEFAULT 1 CHECK (id = 1),
    revision bigint NOT NULL DEFAULT 0 CHECK (revision >= 0),
    configuration jsonb NOT NULL,
    sealed_key bytea,
    sealed_webhook_secret bytea,
    updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE apple_business_devices (
    id text PRIMARY KEY,
    integration_id smallint NOT NULL DEFAULT 1 REFERENCES apple_business_integrations(id),
    org_id text UNIQUE,
    mdm_id text UNIQUE,
    machine_id text REFERENCES machines(id) ON DELETE SET NULL,
	manual_link boolean NOT NULL DEFAULT false,
	local_exception jsonb,
    serial text NOT NULL DEFAULT '',
    observation jsonb NOT NULL,
    updated_at timestamptz NOT NULL DEFAULT now(),
    CHECK (org_id IS NOT NULL OR mdm_id IS NOT NULL OR machine_id IS NOT NULL OR coalesce(observation->>'source'='patchd_agent',false))
);
CREATE UNIQUE INDEX apple_business_machine_unique ON apple_business_devices(machine_id) WHERE machine_id IS NOT NULL;
CREATE INDEX apple_business_serial_idx ON apple_business_devices(serial) WHERE serial <> '';
CREATE TABLE apple_business_device_history (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    device_id text NOT NULL REFERENCES apple_business_devices(id),
    observed_at timestamptz NOT NULL,
    observation jsonb NOT NULL
);
CREATE INDEX apple_business_device_history_time ON apple_business_device_history(device_id,observed_at DESC);
CREATE TABLE apple_business_blueprints (
    id text PRIMARY KEY,
	present boolean NOT NULL DEFAULT true,
    observation jsonb NOT NULL,
    authorized boolean NOT NULL DEFAULT false,
    created_by_patchd boolean NOT NULL DEFAULT false,
    policy_metadata text NOT NULL DEFAULT '',
    updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE apple_business_configurations (id text PRIMARY KEY, resource jsonb NOT NULL, present boolean NOT NULL DEFAULT true,updated_at timestamptz NOT NULL DEFAULT now());
CREATE TABLE apple_business_blueprint_devices (
    blueprint_id text REFERENCES apple_business_blueprints(id),
    device_id text NOT NULL,
    PRIMARY KEY (blueprint_id, device_id)
);
CREATE TABLE apple_business_blueprint_configurations (
    blueprint_id text REFERENCES apple_business_blueprints(id),
    configuration_id text REFERENCES apple_business_configurations(id),
    PRIMARY KEY (blueprint_id, configuration_id)
);
CREATE TABLE apple_business_sync_jobs (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    started_at timestamptz NOT NULL,
    finished_at timestamptz,
    state text NOT NULL CHECK (state IN ('queued','running','complete','partial','failed','interrupted')),
    record jsonb NOT NULL
);
CREATE INDEX apple_business_sync_jobs_time ON apple_business_sync_jobs(started_at DESC);
CREATE UNIQUE INDEX apple_business_single_queued ON apple_business_sync_jobs(state) WHERE state='queued';
CREATE TABLE apple_business_compliance_history (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    device_id text NOT NULL REFERENCES apple_business_devices(id),
    evaluated_at timestamptz NOT NULL,
    evaluation jsonb NOT NULL
);
CREATE INDEX apple_business_compliance_device_time ON apple_business_compliance_history(device_id,evaluated_at DESC);
CREATE TABLE apple_business_audit_logs (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    created_at timestamptz NOT NULL DEFAULT now(),
    actor text NOT NULL,
    operation text NOT NULL,
    target text NOT NULL DEFAULT '',
    record jsonb NOT NULL
);
CREATE INDEX apple_business_audit_time ON apple_business_audit_logs(created_at DESC);
CREATE TABLE apple_business_permissions (
    username text NOT NULL,
    permission text NOT NULL,
    PRIMARY KEY (username,permission)
);
CREATE TABLE apple_business_webhook_events (
    delivery_id text PRIMARY KEY,
    received_at timestamptz NOT NULL DEFAULT now(),
    expires_at timestamptz NOT NULL
);
ALTER TABLE inventory_reports ADD COLUMN management_source text NOT NULL DEFAULT 'patchd_agent';
-- A check-in confirms the same inventory content without requiring a new report.
ALTER TABLE machines ADD COLUMN inventory_confirmed_at timestamptz;
ALTER TABLE apple_versions ADD COLUMN supported_devices text[] NOT NULL DEFAULT '{}';
ALTER TABLE campaigns ADD COLUMN provider text NOT NULL DEFAULT 'patchd_agent';
ALTER TABLE campaigns ADD COLUMN provider_spec jsonb;
ALTER TABLE campaigns DROP CONSTRAINT campaigns_scope_or_rings;
ALTER TABLE campaigns ADD CONSTRAINT campaigns_scope_or_rings
    CHECK (provider='apple_business' OR scope IS NOT NULL OR cardinality(rings)>0) NOT VALID;
CREATE INDEX campaigns_provider_state_idx ON campaigns(provider,state);
CREATE TABLE apple_business_campaign_devices (
    campaign_id bigint NOT NULL REFERENCES campaigns(id) ON DELETE CASCADE,
    device_id text NOT NULL REFERENCES apple_business_devices(id),
    state text NOT NULL,
    record jsonb NOT NULL,
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (campaign_id,device_id)
);
