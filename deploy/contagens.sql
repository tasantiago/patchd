-- Contagens para conferir uma cópia do banco (Aula 10.1): versão do esquema e o tamanho
-- das tabelas que só existem aqui. O catálogo (MSRC, USN, Fedora, Apple, KEV) fica de fora:
-- ele se refaz sozinho na próxima sincronização.
--
-- Cada tabela só entra se existe no banco (to_regclass): o esquema muda com as versões (a
-- 0094 apagou maintenance_windows) e a mesma consulta precisa servir a cópias antigas e novas.
-- O restaurar.sh compara só as linhas que a cópia e a restauração têm em comum. Ao apagar ou
-- renomear uma tabela daqui numa migration, nada quebra; ao criar uma, acrescente a linha.
SELECT 'versao_do_banco' AS item, max(version)::bigint AS n FROM schema_migrations
UNION ALL SELECT 'maquinas_ativas', count(*) FROM machines WHERE retired_at IS NULL
UNION ALL SELECT 'maquinas_aposentadas', count(*) FROM machines WHERE retired_at IS NOT NULL
UNION ALL
SELECT t.item, (xpath('/row/n/text()', query_to_xml(format('SELECT count(*) AS n FROM %I', t.tabela), false, true, '')))[1]::text::bigint
  FROM (VALUES ('inventarios', 'inventory_reports'), ('buscas', 'scan_reports'), ('jobs', 'jobs'),
               ('campanhas', 'campaigns'), ('predios', 'buildings'), ('tokens_de_registro', 'enrollment_tokens'),
               ('usuarios_locais', 'panel_users')) AS t(item, tabela)
 WHERE to_regclass(t.tabela) IS NOT NULL
ORDER BY 1;
