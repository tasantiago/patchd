-- 0093: o Vision One também lista vulnerabilidades com identificador que não é CVE-AAAA-NNNN
-- (de fabricante ou de outra base). A regra só do formato CVE derrubava a gravação inteira;
-- agora vale qualquer identificador curto de letras, números e . _ : - (o servidor confere o
-- mesmo antes de gravar e ignora o resto).
ALTER TABLE visionone_device_cves DROP CONSTRAINT IF EXISTS visionone_device_cves_cve_id_check;
ALTER TABLE visionone_device_cves ADD CONSTRAINT visionone_device_cves_cve_id_check CHECK (cve_id ~ '^[A-Za-z0-9][A-Za-z0-9._:-]{0,63}$');
