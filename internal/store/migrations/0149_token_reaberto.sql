-- 0149: baixar de novo o instalador de um token que já existe. O valor do token não é guardado, só o hash dele; então cada download novo leva um
-- segredo próprio, que vale pelo mesmo token: o mesmo prazo, a mesma contagem de computadores e a mesma revogação.
CREATE TABLE enrollment_token_copies (
    token_hash bytea       PRIMARY KEY,
    token_id   bigint      NOT NULL REFERENCES enrollment_tokens (id) ON DELETE CASCADE,
    created_at timestamptz NOT NULL DEFAULT now(),
    created_by text        NOT NULL
);
