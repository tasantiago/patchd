-- 0175: na conversa (0174), saber se a pessoa percebeu, e o técnico chamar a atenção dela (docs/conversa.md).
ALTER TABLE talks
    ADD COLUMN noticed_at timestamptz, -- a última vez em que a pessoa mexeu na janela da conversa, ou escreveu
    ADD COLUMN nudges     integer NOT NULL DEFAULT 0,
    ADD COLUMN nudged_at  timestamptz; -- a última vez em que o técnico chamou a atenção
