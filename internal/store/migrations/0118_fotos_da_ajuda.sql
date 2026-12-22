-- 0118: a foto da tela num pedido de ajuda (docs/pedir-ajuda.md). A imagem é a que o servidor
-- refez, nunca o arquivo recebido. Sai 30 dias depois de o pedido encerrar (a retenção) e junto com
-- o pedido apagado.

CREATE TABLE help_photos (
    id        bigint      GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    ticket_id bigint      NOT NULL REFERENCES help_tickets (id) ON DELETE CASCADE,
    at        timestamptz NOT NULL,
    width     integer     NOT NULL,
    height    integer     NOT NULL,
    jpeg      bytea       NOT NULL
);

CREATE INDEX help_photos_pedido ON help_photos (ticket_id, id);
