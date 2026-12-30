-- 0176: quando a senha revelada tem de ser trocada (docs/admin-local.md): 5 minutos depois de vista na Tela remota, 8 horas
-- depois de vista na página do computador. Fica no banco para valer também depois de o servidor reiniciar.
ALTER TABLE local_admin_passwords ADD COLUMN rotate_at timestamptz;
UPDATE local_admin_passwords SET rotate_at = last_revealed_at + interval '8 hours' WHERE last_revealed_at IS NOT NULL AND state IN ('ativa', 'incerta');
CREATE INDEX local_admin_passwords_trocar ON local_admin_passwords (rotate_at) WHERE rotate_at IS NOT NULL AND state IN ('ativa', 'incerta');
