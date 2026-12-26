-- 0151: provisionamento de computadores (docs/provisionamento.md): as imagens que a TI usa para formatar, a ficha de cada computador que vai ser
-- formatado ou entregue, e a história dela. O patchd não apaga disco: ele guarda qual imagem vai em qual computador, para onde ele vai e quem pediu.

CREATE TABLE provision_images (
    id         bigint      GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    name       text        NOT NULL CHECK (char_length(name) BETWEEN 3 AND 80),
    os         text        NOT NULL CHECK (os IN ('windows', 'linux')),
    kind       text        NOT NULL CHECK (kind IN ('windows', 'ubuntu', 'kickstart', 'debian', 'outro')),
    version    text        NOT NULL DEFAULT '' CHECK (char_length(version) <= 60),
    edition    text        NOT NULL DEFAULT '' CHECK (char_length(edition) <= 60),
    arch       text        NOT NULL CHECK (arch IN ('amd64', 'arm64')),
    source     text        NOT NULL DEFAULT '' CHECK (char_length(source) <= 300),
    sha256     text        NOT NULL DEFAULT '' CHECK (sha256 ~ '^([0-9a-f]{64})?$'),
    notes      text        NOT NULL DEFAULT '' CHECK (char_length(notes) <= 1000),
    active     boolean     NOT NULL DEFAULT true,
    created_at timestamptz NOT NULL,
    created_by text        NOT NULL,
    updated_at timestamptz NOT NULL,
    updated_by text        NOT NULL
);
CREATE UNIQUE INDEX provision_images_nome ON provision_images (lower(name));

-- A ficha. O computador é o tombo, a série ou os dois; machine_id é o registro dele de antes, quando já tinha o agente.
CREATE TABLE provision_orders (
    id         bigint      GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    state      text        NOT NULL CHECK (state IN ('preparada', 'autorizada', 'instalando', 'instalada', 'entregue', 'cancelada')),
    tombo      text        NOT NULL DEFAULT '',
    serial     text        NOT NULL DEFAULT '',
    machine_id text        REFERENCES machines (id) ON DELETE SET NULL,
    image_id   bigint      NOT NULL REFERENCES provision_images (id),
    image_name text        NOT NULL,
    hostname   text        NOT NULL,
    building   text        NOT NULL DEFAULT '',
    room       text        NOT NULL DEFAULT '',
    unit       text        NOT NULL DEFAULT '',
    person     text        NOT NULL DEFAULT '',
    ticket     text        NOT NULL DEFAULT '',
    reason     text        NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL,
    created_by text        NOT NULL,
    updated_at timestamptz NOT NULL,
    closed_at  timestamptz,
    closed_by  text        NOT NULL DEFAULT '',
    close_note text        NOT NULL DEFAULT '',
    CHECK (tombo <> '' OR serial <> ''),
    CHECK ((closed_at IS NOT NULL) = (state IN ('entregue', 'cancelada')))
);
-- Um computador só tem uma ficha aberta, e um nome não vai para dois computadores ao mesmo tempo.
CREATE UNIQUE INDEX provision_orders_tombo ON provision_orders (tombo) WHERE closed_at IS NULL AND tombo <> '';
CREATE UNIQUE INDEX provision_orders_serial ON provision_orders (serial) WHERE closed_at IS NULL AND serial <> '';
CREATE UNIQUE INDEX provision_orders_nome ON provision_orders (lower(hostname)) WHERE closed_at IS NULL;
CREATE INDEX provision_orders_maquina ON provision_orders (machine_id);

CREATE TABLE provision_events (
    id       bigint      GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    order_id bigint      NOT NULL REFERENCES provision_orders (id) ON DELETE CASCADE,
    at       timestamptz NOT NULL,
    kind     text        NOT NULL,
    detail   text        NOT NULL DEFAULT '',
    by       text        NOT NULL DEFAULT ''
);
CREATE INDEX provision_events_ficha ON provision_events (order_id, id);
