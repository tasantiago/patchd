-- 0170: a instalação pela ISO (docs/provisionamento-iso.md). As sequências e as pastas de rede com as imagens, uma por prédio. A senha da conta que lê a pasta é
-- um envelope HPKE com a chave mestra das integrações, fora do banco, preso ao caminho e à conta: o painel nunca a devolve. O computador à espera, com o
-- código na tela, fica só na memória do servidor.
CREATE TABLE provision_shares (
    id              bigint      GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    name            text        NOT NULL CHECK (name <> ''),
    path            text        NOT NULL CHECK (path <> ''),
    networks        text[]      NOT NULL DEFAULT '{}',
    username        text        NOT NULL,
    sealed_password bytea       NOT NULL,
    active          boolean     NOT NULL DEFAULT true,
    updated_at      timestamptz NOT NULL,
    updated_by      text        NOT NULL
);
CREATE UNIQUE INDEX provision_shares_nome ON provision_shares (lower(name));

CREATE TABLE provision_sequences (
    id         bigint      GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    name       text        NOT NULL CHECK (name <> ''),
    image_id   bigint      NOT NULL REFERENCES provision_images (id),
    file       text        NOT NULL CHECK (file <> ''),
    drivers    boolean     NOT NULL DEFAULT false,
    standards  bigint[]    NOT NULL DEFAULT '{}',
    active     boolean     NOT NULL DEFAULT true,
    updated_at timestamptz NOT NULL,
    updated_by text        NOT NULL
);
CREATE UNIQUE INDEX provision_sequences_nome ON provision_sequences (lower(name));
CREATE INDEX provision_sequences_imagem ON provision_sequences (image_id);
