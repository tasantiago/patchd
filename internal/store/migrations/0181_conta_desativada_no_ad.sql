-- 0181: a conta desativada no AD fica sem o robô do Telegram enquanto estiver assim (docs/contas-desativadas.md). O vínculo e o autenticador ficam: com a
-- conta reativada, blocked volta a ser vazio. ad_seen: a conta de leitura já achou esta conta alguma vez (só então "não está mais no AD" quer dizer algo).
ALTER TABLE telegram_links
    ADD COLUMN blocked    text        NOT NULL DEFAULT '' CHECK (blocked IN ('', 'desativada', 'vencida', 'apagada')),
    ADD COLUMN blocked_at timestamptz,
    ADD COLUMN ad_seen    boolean     NOT NULL DEFAULT false;
