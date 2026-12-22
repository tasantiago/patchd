-- 0115: o perfil da conta vinculada ao robô do Telegram (docs/telegram.md). Até aqui só o admin
-- vinculava: as linhas que existem são de admin. O painel atualiza o perfil a cada login da conta, e
-- quem perdeu o perfil perde o robô no próximo login.
ALTER TABLE telegram_links ADD COLUMN role text NOT NULL DEFAULT 'admin' CHECK (role IN ('admin', 'atendimento', 'leitura'));
