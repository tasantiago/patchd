-- 0099: o robô de aprovação do Telegram (docs/telegram.md). Uma linha por conta do painel que
-- se vinculou: o ID do Telegram (um ID, uma conta), o segredo do autenticador (TOTP) pedido a
-- cada aprovação, selado com a chave mestra das integrações (nunca em claro), o último passo
-- de 30 s aceito (o mesmo código não vale duas vezes), o código de vínculo de uso único (só o
-- hash, com prazo) e as tentativas erradas, que travam o vínculo por um tempo. O vínculo vale
-- por um prazo (o painel e o robô conferem a data).

CREATE TABLE telegram_links (
    source         text        NOT NULL,
    username       text        NOT NULL,
    telegram_id    bigint      UNIQUE,
    telegram_name  text        NOT NULL DEFAULT '' CHECK (char_length(telegram_name) <= 100),
    totp_secret    bytea,
    totp_step      bigint      NOT NULL DEFAULT 0,
    totp_at        timestamptz,
    code_hash      text        UNIQUE,
    code_expires   timestamptz,
    failures       integer     NOT NULL DEFAULT 0,
    locked_until   timestamptz,
    linked_at      timestamptz,
    updated_at     timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (source, username)
);
