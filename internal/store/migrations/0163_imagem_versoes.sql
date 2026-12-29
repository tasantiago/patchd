-- 0163: as versões da imagem (docs/provisionamento.md): o que se instala com ela nunca é trocado por cima. A ficha guarda a versão que foi autorizada, e o
-- pen drive sai dela, mesmo que a imagem mude depois.

ALTER TABLE provision_images ADD COLUMN revision integer NOT NULL DEFAULT 1 CHECK (revision > 0);

CREATE TABLE provision_image_revisions (
    image_id bigint      NOT NULL REFERENCES provision_images (id),
    number   integer     NOT NULL CHECK (number > 0),
    at       timestamptz NOT NULL,
    by       text        NOT NULL,
    content  jsonb       NOT NULL,
    PRIMARY KEY (image_id, number)
);

-- As que já existem ficam com o que dizem hoje. O que elas diziam antes não foi guardado.
INSERT INTO provision_image_revisions (image_id, number, at, by, content)
SELECT id, 1, updated_at, updated_by, jsonb_build_object('nome', name, 'sistema', os, 'instalador', kind, 'versao', version, 'edicao', edition, 'arquitetura', arch,
       'origem', source, 'sha256', sha256, 'respostas', answer)
FROM provision_images;

CREATE FUNCTION provision_revisao_imutavel() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'a versão de uma imagem não muda';
END $$;
CREATE TRIGGER provision_revisao_imutavel BEFORE UPDATE OR DELETE ON provision_image_revisions FOR EACH ROW EXECUTE FUNCTION provision_revisao_imutavel();

-- Zero: ninguém autorizou, ou foi antes de existirem versões.
ALTER TABLE provision_orders ADD COLUMN image_revision integer NOT NULL DEFAULT 0;
UPDATE provision_orders SET image_revision = 1 WHERE state IN ('autorizada', 'instalando');
