-- 0141: o canal do Telegram diz quem aprovou o quê (docs/telegram.md).
-- telegram_posts: as mensagens do canal com o botão Aprovar que ainda têm o que decidir. O robô as atualiza com quem decidiu, e a linha sai
-- quando não sobra nada. Os botões ficam aqui também: reiniciar o servidor não os vence.
CREATE TABLE telegram_posts (
    chat_id    bigint      NOT NULL,
    message_id bigint      NOT NULL,
    kind       text        NOT NULL,
    posted_at  timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    items      jsonb       NOT NULL DEFAULT '[]',
    PRIMARY KEY (chat_id, message_id)
);

-- O aviso novo, "aprovacoes", já vem ligado no canal. Quem escolheu os avisos pela tela tem a lista gravada: ele entra nela.
UPDATE settings SET value = value || ',aprovacoes'
 WHERE key = 'PATCHD_TELEGRAM_EVENTS' AND value <> '' AND NOT ('aprovacoes' = ANY (string_to_array(replace(value, ' ', ''), ',')));

CREATE INDEX selfservice_requests_decided_idx ON selfservice_requests (decided_at DESC) WHERE decided_at IS NOT NULL;
