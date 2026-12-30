-- 0177: o job que ligou a conta de fábrica do Windows para o atendimento em que esta senha foi vista (docs/admin-local.md). 0: nenhum.
ALTER TABLE local_admin_passwords ADD COLUMN on_job_id bigint NOT NULL DEFAULT 0;
