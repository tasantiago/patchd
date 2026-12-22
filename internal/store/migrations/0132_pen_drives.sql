-- 0132: os pen drives e discos USB vistos em cada computador (docs/pen-drives.md): o modelo, o número de
-- série e quando. Nunca o que há dentro.

CREATE TABLE usb_devices (
    machine_id text        NOT NULL REFERENCES machines (id) ON DELETE CASCADE,
    name       text        NOT NULL,
    serial     text        NOT NULL,
    bytes      bigint      NOT NULL DEFAULT 0,
    first_at   timestamptz NOT NULL,
    last_at    timestamptz NOT NULL,
    PRIMARY KEY (machine_id, serial, name)
);
CREATE INDEX usb_devices_quando ON usb_devices (last_at DESC);
CREATE INDEX usb_devices_serie ON usb_devices (serial) WHERE serial <> '';
