-- 0157: as etapas da instalação (docs/provisionamento.md). O pen drive da ficha conta ao servidor quando começa, quando acaba de copiar o sistema e quando
-- para sozinho, e pergunta antes de tocar no disco se a autorização ainda vale. Aqui fica a última; as outras estão na história da ficha.

ALTER TABLE provision_orders
    ADD COLUMN stage    text        NOT NULL DEFAULT '' CHECK (stage IN ('', 'comecou', 'copiado', 'outro-computador', 'parou')),
    ADD COLUMN stage_at timestamptz;
