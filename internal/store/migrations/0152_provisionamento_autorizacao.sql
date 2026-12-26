-- 0152: a autorização para formatar (docs/provisionamento.md): quem deu, quando, e até quando ela vale. Vencida, a ficha volta a pedir autorização.

ALTER TABLE provision_orders
    ADD COLUMN authorized_at timestamptz,
    ADD COLUMN authorized_by text NOT NULL DEFAULT '',
    ADD COLUMN expires_at    timestamptz,
    ADD CONSTRAINT provision_orders_prazo CHECK (state <> 'autorizada' OR (authorized_at IS NOT NULL AND expires_at IS NOT NULL));
