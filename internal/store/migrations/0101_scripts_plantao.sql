-- 0101: o pacote de scripts liberado para o plantão (docs/telegram.md, "Suporte pelo robô").
-- O robô do Telegram só oferece executar os pacotes marcados no painel (Automação › Scripts),
-- com o Run e os parâmetros salvos; os outros continuam só pelo painel.

ALTER TABLE script_bundles ADD COLUMN on_call boolean NOT NULL DEFAULT false;
