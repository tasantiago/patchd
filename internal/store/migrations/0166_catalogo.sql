-- 0166: o sistema de cada imagem, do catálogo (internal/provision/catalog.go). Vazio nas que já existem: a próxima gravação o descobre pelo nome, ou pergunta.

ALTER TABLE provision_images ADD COLUMN product text NOT NULL DEFAULT '';
