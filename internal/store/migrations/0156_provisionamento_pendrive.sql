-- 0156: o pen drive de instalação (docs/provisionamento.md): o que a imagem responde ao instalador (idioma, teclado, conta local, chave), e o token de
-- registro que vai dentro dele, preso à ficha: é por ele que o computador é reconhecido na volta, mesmo sem número de série.

ALTER TABLE provision_images ADD COLUMN answer jsonb NOT NULL DEFAULT '{}';
ALTER TABLE enrollment_tokens ADD COLUMN provision_order_id bigint REFERENCES provision_orders (id) ON DELETE SET NULL;
CREATE INDEX enrollment_tokens_ficha ON enrollment_tokens (provision_order_id) WHERE provision_order_id IS NOT NULL;
