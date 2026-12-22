-- 0110: o perfil atendimento (o N1, docs/perfis.md), entre a leitura e o admin. As restrições
-- ganham o valor novo; nenhuma linha muda.

ALTER TABLE panel_users DROP CONSTRAINT IF EXISTS panel_users_role_check;
ALTER TABLE panel_users ADD CONSTRAINT panel_users_role_check CHECK (role IN ('admin', 'atendimento', 'leitura'));

ALTER TABLE panel_sessions DROP CONSTRAINT IF EXISTS panel_sessions_role_check;
ALTER TABLE panel_sessions ADD CONSTRAINT panel_sessions_role_check CHECK (role IN ('admin', 'atendimento', 'leitura'));
