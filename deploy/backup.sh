#!/usr/bin/env bash
# Cópia do banco de produção, no compose ou no Podman (Aulas 10.1, 10.3 e 23.1).
#
#   ./deploy/backup.sh [PASTA]
#   ./deploy/backup.sh --limpar     só apaga as cópias além do limite (sem cópia nova)
#
# pg_dump no formato custom (-Fc, comprimido com zstd, restaurável tabela a tabela) de dentro do
# container do Postgres, sem parar o servidor: o pg_dump lê uma foto consistente do banco.
# A cópia é conferida (pg_restore --list lê o arquivo inteiro) antes de ganhar o nome final,
# recebe um .sha256 ao lado e as contagens do momento; cópias mais velhas que
# PATCHD_BACKUP_KEEP_DAYS (padrão 14) são apagadas. Com PATCHD_BACKUP_KEEP_COUNT=N (do
# ambiente ou do deploy/.env), ficam também só as N mais recentes (e a de antes da última
# atualização, que o atualizar.sh --voltar --confirmo usa). Duas execuções ao mesmo tempo: a
# segunda espera.
#
# A cópia tem tudo o que está no banco (hashes de senha, de credenciais, a fila de jobs).
# Com deploy/secrets/backup_recipients (chaves PÚBLICAS do age, uma por linha), a cópia sai
# cifrada (patchd-*.dump.age): a conferência roda dentro do container, antes da cifra, e o
# texto claro nunca é gravado neste host. A chave privada fica fora do servidor; só quem a
# tem restaura (restaurar.sh). Sem o arquivo, a cópia sai sem cifra, com aviso. Em todo
# caso a pasta é 700 e os arquivos 600. No fim, a cópia é registrada no banco (tabela
# backup_runs): o servidor publica a mais recente nas métricas (Aula 10.2).
# O que NÃO está no banco e também precisa de cópia, à parte: deploy/secrets, deploy/tls,
# deploy/.env e, offline, a chave privada de release (docs/operacao.md).
set -euo pipefail
cd "$(dirname "$0")/.."

. deploy/comum.sh   # pg: o Postgres do motor do deploy/.env (Aulas 10.4 e 23.1)
so_limpar=false
if [ "${1:-}" = --limpar ]; then so_limpar=true; shift; fi
DEST="${1:-$(backup_dir)}"   # PATCHD_BACKUP_DIR: do ambiente ou do deploy/.env
RECIPIENTS="${PATCHD_BACKUP_RECIPIENTS_FILE:-deploy/secrets/backup_recipients}"
KEEP_DAYS="${PATCHD_BACKUP_KEEP_DAYS:-14}"
case "$KEEP_DAYS" in ''|*[!0-9]*) echo "PATCHD_BACKUP_KEEP_DAYS deve ser um número de dias" >&2; exit 2 ;; esac
KEEP_COUNT="${PATCHD_BACKUP_KEEP_COUNT:-$(env_get PATCHD_BACKUP_KEEP_COUNT | tr -d '\r"'"'")}"
case "$KEEP_COUNT" in ''|0) KEEP_COUNT=0 ;; *[!0-9]*) echo "PATCHD_BACKUP_KEEP_COUNT deve ser um número de cópias" >&2; exit 2 ;; esac

# podar: apaga as cópias com mais de KEEP_DAYS dias e, com KEEP_COUNT, as além das
# KEEP_COUNT mais recentes (o nome leva a data: a ordem do nome é a da cópia). A cópia de
# antes da última atualização (não desfeita) fica: é a do atualizar.sh --voltar --confirmo.
removed=0
podar() {
  local old f i=0 protegida=""
  while IFS= read -r -d '' old; do
    rm -f "$old" "$old.sha256" "$old.contagens"
    removed=$((removed + 1))
  done < <(find "$DEST" -maxdepth 1 \( -name 'patchd-*.dump' -o -name 'patchd-*.dump.age' \) -mtime +"$KEEP_DAYS" -print0)
  [ "$KEEP_COUNT" -gt 0 ] || return 0
  if [ -s deploy/.atualizacao ] && ! grep -q '^DESFEITA=' deploy/.atualizacao; then
    protegida="$(sed -n 's/^COPIA=//p' deploy/.atualizacao | tail -1)"
    protegida="${protegida##*/}"
  fi
  while IFS= read -r f; do
    i=$((i + 1))
    [ "$i" -le "$KEEP_COUNT" ] && continue
    if [ -n "$protegida" ] && [ "$f" = "$protegida" ]; then
      echo "fica também $f: a cópia de antes da última atualização (atualizar.sh --voltar --confirmo)"
      continue
    fi
    rm -f "$DEST/$f" "$DEST/$f.sha256" "$DEST/$f.contagens"
    removed=$((removed + 1))
  done < <(find "$DEST" -maxdepth 1 -type f \( -name 'patchd-*.dump' -o -name 'patchd-*.dump.age' \) -printf '%f\n' | sort -r)
}
limite() {
  if [ "$KEEP_COUNT" -gt 0 ]; then echo "além das $KEEP_COUNT mais recentes ou com mais de $KEEP_DAYS dias"; else echo "com mais de $KEEP_DAYS dias"; fi
}

if $so_limpar; then
  [ -d "$DEST" ] || { echo "a pasta das cópias $DEST não existe" >&2; exit 1; }
  exec 9>"$DEST/.lock"
  flock 9
  podar
  echo "$removed cópia(s) $(limite) removida(s) de $DEST; ficaram:"
  find "$DEST" -maxdepth 1 -type f \( -name 'patchd-*.dump' -o -name 'patchd-*.dump.age' \) -printf '%f\n' | sort -r | sed 's/^/  /'
  exit 0
fi


# Cifra: decidida e conferida antes do pg_dump (destinatário inválido falha já, sem cópia).
encrypt=false
if [ -s "$RECIPIENTS" ]; then
  if grep -q 'AGE-SECRET-KEY-' "$RECIPIENTS"; then
    echo "$RECIPIENTS tem uma chave PRIVADA do age: ela não fica no servidor. Deixe só a linha age1… (pública) e guarde a privada fora daqui." >&2
    exit 1
  fi
  command -v age >/dev/null || { echo "$RECIPIENTS existe, mas o age não está instalado (Ubuntu/Debian: sudo apt install age; RHEL: pacote age do EPEL)" >&2; exit 1; }
  : | age -R "$RECIPIENTS" > /dev/null || { echo "$RECIPIENTS: destinatário inválido (use as linhas age1… do age-keygen -y)" >&2; exit 1; }
  encrypt=true
  nrec="$(grep -cvE '^[[:space:]]*(#|$)' "$RECIPIENTS")"
else
  echo "aviso: cópia SEM cifra (falta $RECIPIENTS; docs/operacao.md, \"Cópias cifradas\")" >&2
fi

umask 077
mkdir -p "$DEST"
chmod 700 "$DEST"
exec 9>"$DEST/.lock"
flock 9

ts="$(date -u +%Y%m%dT%H%M%SZ)"
name="patchd-$ts.dump"
$encrypt && name="$name.age"
tmp="$DEST/.$name.parcial"
trap 'rm -f "$tmp"; pg rm -f /tmp/patchd-backup.dump' EXIT

# O pg_dump grava num arquivo dentro do container (e não num pipe): assim o índice da cópia
# leva a posição de cada tabela, e a restauração não depende da ordem de leitura.
echo "copiando o banco (pg_dump; num banco grande leva alguns minutos)..."
# zstd (PostgreSQL 16+): bem mais rápido que a compressão padrão (gzip) no mesmo tamanho; a
# restauração lê os dois. Se o pg_dump do container não tiver zstd, repete com a padrão.
if ! aguarda "ainda copiando" pg pg_dump -U patchd -d patchd --format=custom --compress=zstd --no-owner -f /tmp/patchd-backup.dump; then
  echo "aviso: o pg_dump falhou com zstd; repetindo com a compressão padrão" >&2
  aguarda "ainda copiando" pg pg_dump -U patchd -d patchd --format=custom --no-owner -f /tmp/patchd-backup.dump
fi
# Conferência: um arquivo cortado (disco cheio, container reiniciado) não passa daqui.
aguarda "conferindo a cópia" pg pg_restore --list /tmp/patchd-backup.dump > /dev/null
trazer() {
  if $encrypt; then
    # Cifrada no caminho: o texto claro sai do container direto para o age.
    pg cat /tmp/patchd-backup.dump | age -R "$RECIPIENTS" > "$tmp"
  else
    pg cat /tmp/patchd-backup.dump > "$tmp"
    pg pg_restore --list < "$tmp" > /dev/null
  fi
}
aguarda "trazendo a cópia para $DEST" trazer
pg rm -f /tmp/patchd-backup.dump
mv "$tmp" "$DEST/$name"
trap - EXIT
(cd "$DEST" && sha256sum "$name" > "$name.sha256")
# Contagens no momento da cópia, para conferir uma restauração (restaurar.sh --testar). Falhar
# aqui não desfaz a cópia (já conferida acima), mas avisa: sem o arquivo, o ensaio confere só a
# restauração. Antes, o erro deixava o arquivo vazio, e o ensaio comparava vazio com vazio.
if ! pg psql -U patchd -d patchd -v ON_ERROR_STOP=1 -AtX -f - < deploy/contagens.sql > "$DEST/$name.contagens"; then
  rm -f "$DEST/$name.contagens"
  echo "aviso: as contagens da cópia falharam (deploy/contagens.sql); a cópia vale, mas o ensaio de restauração não terá com o que comparar" >&2
fi
# Registro no banco, para as métricas (Aula 10.3). Falhar aqui não desfaz a cópia.
bytes="$(stat -c %s "$DEST/$name")"
if ! pg psql -U patchd -d patchd -v ON_ERROR_STOP=1 -qAtX -v arq="$name" -v bytes="$bytes" -v cif="$encrypt" > /dev/null <<'SQL'
INSERT INTO backup_runs (file, bytes, encrypted) VALUES (:'arq', :bytes, :cif);
DELETE FROM backup_runs WHERE finished_at < now() - interval '400 days';
SQL
then
  echo "aviso: a cópia não foi registrada no banco (o servidor já aplicou a migration 0023?)" >&2
fi

podar

size="$(du -h "$DEST/$name" | cut -f1)"
if $encrypt; then cifra="cifrada para $nrec destinatário(s)"; else cifra="SEM cifra"; fi
echo "cópia $DEST/$name ($size, $cifra) conferida; $removed cópia(s) $(limite) removida(s)"
