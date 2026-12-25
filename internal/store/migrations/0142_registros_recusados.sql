-- 0142: os computadores que tentaram se registrar e não puderam (docs/registros-recusados.md). O token venceu, acabou ou foi revogado, e antes
-- só o log do servidor sabia. Uma linha por computador, que sai quando ele entra. O que ele diz de si não foi provado: a rota aceita qualquer um
-- da rede, por isso a lista tem teto.
CREATE TABLE enrollment_refusals (
    id            bigint      GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    computer      text        NOT NULL UNIQUE,
    token_id      bigint      REFERENCES enrollment_tokens (id) ON DELETE CASCADE, -- nulo: o servidor não conhece o token
    reason        text        NOT NULL,
    hostname      text        NOT NULL DEFAULT '',
    os_family     text        NOT NULL DEFAULT '',
    agent_version text        NOT NULL DEFAULT '',
    address       text        NOT NULL DEFAULT '',
    via_relay     boolean     NOT NULL DEFAULT false,
    tries         integer     NOT NULL DEFAULT 1,
    first_at      timestamptz NOT NULL,
    last_at       timestamptz NOT NULL
);
CREATE INDEX enrollment_refusals_last_idx ON enrollment_refusals (last_at DESC);
CREATE INDEX machines_enrollment_token_idx ON machines (enrollment_token_id, enrolled_at) WHERE enrollment_token_id IS NOT NULL;

-- Quando o token ganhou o prazo de agora: o aviso de que ele vai vencer olha para o prazo, e não para a idade.
ALTER TABLE enrollment_tokens ADD COLUMN renewed_at timestamptz;

-- O aviso novo, "registros", já vem ligado no canal. Quem escolheu os avisos pela tela tem a lista gravada: ele entra nela.
UPDATE settings SET value = value || ',registros'
 WHERE key = 'PATCHD_TELEGRAM_EVENTS' AND value <> '' AND NOT ('registros' = ANY (string_to_array(replace(value, ' ', ''), ',')));
