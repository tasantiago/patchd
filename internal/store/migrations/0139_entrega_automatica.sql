-- 0139: a entrega automática do que foi aprovado (docs/entrega-automatica.md). deliver_since diz desde quando o servidor leva a correção
-- sozinho a cada computador, no contato dele; vazio, ela só vai quando alguém pede, como era. As aprovações de antes desta versão ficam vazias:
-- atualizar o servidor não manda nada para o parque.

ALTER TABLE patch_approvals ADD COLUMN deliver_since timestamptz;
ALTER TABLE thirdparty_approvals ADD COLUMN deliver_since timestamptz;

-- Os jobs da entrega, por tipo: o andamento na página da correção e a parada quando muitos falham.
CREATE INDEX jobs_entrega_idx ON jobs (type, id DESC) WHERE created_by = 'entrega automática';
