-- O que a mídia de cada imagem diz dela, como a pessoa colou: confere o cadastro (internal/provision/media.go). Não faz parte do que se instala, e por isso não cria revisão.
ALTER TABLE provision_images ADD COLUMN media text NOT NULL DEFAULT '' CHECK (length(media) <= 20000);
