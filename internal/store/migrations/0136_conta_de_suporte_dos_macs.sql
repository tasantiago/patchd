-- 0136: a senha guardada diz de que conta é (docs/admin-local.md). Vazio: a de fábrica do Windows. No Mac, a conta de suporte
-- que a TI escolheu, que pode mudar com o tempo.
ALTER TABLE local_admin_passwords ADD COLUMN account text NOT NULL DEFAULT '';
