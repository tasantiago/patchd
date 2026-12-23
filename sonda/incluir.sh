#!/bin/bash
# Dois programas que não vêm prontos, em versão velha: incluir pelo painel, aprovar e atualizar. Só num executor descartável.
D=/private/tmp/incluir; U=http://127.0.0.1:18080; M=github.com/tasantiago/patchd; mkdir -p "$D/conteudo"
passo() { echo; echo "### $* [$(date +%H:%M:%S)]"; }
uname -m; sw_vers -productVersion
passo "PostgreSQL e servidor"; PG="$D/pgsql"
for v in 17.6-1 17.5-1 17.4-1; do curl -fsSL -m 240 -o "$D/pg.zip" "https://get.enterprisedb.com/postgresql/postgresql-$v-osx-binaries.zip" && unzip -q -o "$D/pg.zip" 'pgsql/bin/*' 'pgsql/lib/*' 'pgsql/share/*' -d "$D" && break; done; rm -f "$D/pg.zip"
"$PG/bin/initdb" -D "$D/pg" -U postgres -A trust > "$D/initdb.log" 2>&1 || tail -3 "$D/initdb.log"
"$PG/bin/pg_ctl" -D "$D/pg" -o "-p 5439 -c listen_addresses=127.0.0.1 -k /private/tmp" -l "$D/pg.log" -w start > /dev/null || tail -5 "$D/pg.log"
"$PG/bin/createdb" -h 127.0.0.1 -p 5439 -U postgres patchd
Q() { "$PG/bin/psql" -h 127.0.0.1 -p 5439 -U postgres -At -F ' | ' -c "$1" patchd; }
go build -o "$D/srv" ./cmd/server || exit 1
"$D/srv" job keygen -out "$D/job.key" > "$D/keygen.txt" 2>&1; PUB=$(grep -oE '[A-Za-z0-9+/]{43}=' "$D/keygen.txt" | head -1)
go build -ldflags "-X $M/internal/jobs.PublicKey=$PUB" -o "$D/ag" ./cmd/agent || exit 1
export PATCHD_DATABASE_URL="postgres://postgres@127.0.0.1:5439/patchd?sslmode=disable" PATCHD_LISTEN_ADDR=127.0.0.1:18080 PATCHD_CATALOG_INTERVAL=0 PATCHD_LOG_FORMAT=text PATCHD_JOB_SIGNING_KEY_FILE="$D/job.key" PATCHD_CONTENT_DIR="$D/conteudo"
nohup "$D/srv" > "$D/srv.log" 2>&1 &
for i in $(seq 60); do curl -fsS $U/healthz > /dev/null 2>&1 && break; sleep 0.5; done
SENHA=$(head -c 18 /dev/urandom | base64 | tr -d '/+='); echo "$SENHA" | "$D/srv" user create -name adm -role admin 2>&1 | tail -1
"$D/srv" token create -note programa > "$D/tok.txt" 2>&1; grep -oE '[A-Za-z0-9_-]{30,}' "$D/tok.txt" | head -1 > "$D/tok"; chmod 600 "$D/tok"
C() { curl -s -b "$D/jar" -c "$D/jar" "$@"; }
C -o /dev/null -w 'entrar: %{http_code}\n' --data-urlencode usuario=adm --data-urlencode "senha=$SENHA" $U/painel/entrar
passo "o catálogo dos programas de terceiros"; "$D/srv" catalog sync -source terceiros 2>&1 | grep -iE "macos|installomator|falh|erro" | head -60 &
CAT=$!
passo "programas velhos, que não vêm prontos"
poe() { curl -fsSL -m 300 -o "$D/x.dmg" "$2" && hdiutil attach -nobrowse -quiet -noautoopen -mountpoint "$D/m" "$D/x.dmg" < /dev/null && sudo -n cp -R "$D/m/$1.app" /Applications/ && hdiutil detach -quiet "$D/m"; }
poe Zotero "https://download.zotero.org/client/release/7.0.0/Zotero-7.0.0.dmg"
yes | poe BBEdit "https://s3.amazonaws.com/BBSW-download/BBEdit_15.5.1.dmg"
versoes() { for a in Zotero BBEdit; do echo "$a $(defaults read "/Applications/$a.app/Contents/Info" CFBundleShortVersionString 2>/dev/null)"; done; }
versoes
sudo -n "$D/ag" install -server $U -enroll-token-file "$D/tok" -checkin-interval 1m 2>&1 | tail -2
MAQ=; for i in $(seq 150); do MAQ=$(Q "SELECT id FROM machines WHERE current_scan_id IS NOT NULL LIMIT 1"); [ -n "$MAQ" ] && break; sleep 2; done; echo "maquina=$MAQ"
wait $CAT
txt() { sed 's/<[^>]*>/ /g' | tr -s ' \n' ' '; }
I=$U/painel/macs/programas/incluir
passo "o que falta acompanhar"; C "$I" | txt | sed 's/.*sem acompanhamento/sem acompanhamento/' | cut -c1-1500
for p in Zotero BBEdit; do passo "conferir $p"; C -G --data-urlencode "programa=$p" "$I" | python3 -c '
import re,sys
h=sys.stdin.read(); i=h.find("id=\"escolhido\""); b=h[i:h.find("id=\"faltam\"")]
print(re.sub(r"\s+"," ",re.sub(r"<[^>]*>"," ",b))[:900]); print("campos:",re.findall(r"name=\"(nome|cask|rotulo)\" value=\"([^\"]*)\"",b), "pode incluir:", "method=\"post\"" in b)'; done
passo "incluir os dois, o Zotero já aprovado"
C -o /dev/null -w '%{http_code} %{redirect_url}\n' -d programa=Zotero -d aprovar=1 "$I" | sed "s#$U##"
C -o /dev/null -w '%{http_code} %{redirect_url}\n' -d programa=BBEdit "$I" | sed "s#$U##"
Q "SELECT id, rule::text FROM thirdparty_custom_apps ORDER BY id"; Q "SELECT app, os, version, source FROM thirdparty_versions WHERE app IN ('zotero','bbedit')"; Q "SELECT app_id, version, approved_by FROM thirdparty_approvals"
passo "o catálogo seguinte guarda os dois"; "$D/srv" catalog sync -source terceiros 2>&1 | grep -E "zotero|bbedit|regra\(s\)"; Q "SELECT app, version FROM thirdparty_versions WHERE app IN ('zotero','bbedit')"
passo "a página dos programas"; for i in $(seq 12); do C "$U/painel/macs/programas" > "$D/p.html"; grep -q 'id="zotero"' "$D/p.html" && break; sleep 10; done; python3 - "$D/p.html" <<'P'
import re,sys
h=open(sys.argv[1]).read()
for i in ("zotero","bbedit"):
    m=re.search(r'<tr id="%s">.*?</tr>'%i,h,re.S); print(i,":",re.sub(r"\s+"," ",re.sub(r"<[^>]*>"," ",m.group(0))) if m else "FORA DA LISTA")
P
jobs() { a=$1; n=$2; for i in $(seq 240); do k=$(Q "SELECT count(*) FROM jobs WHERE id > $a AND state NOT IN ('pendente','entregue')"); [ "$k" -ge "$n" ] && break; sleep 2; done; Q "SELECT id, type, state, coalesce(detail,'') FROM jobs WHERE id > $a ORDER BY id" | cut -c1-500; }
sel() { V=$(Q "SELECT version FROM thirdparty_versions WHERE app='$1' AND os='macos'"); echo "sel=app%3D$1%26versao%3D$V"; }
passo "aprovar o BBEdit e atualizar os dois"
C -o /dev/null -w '%{http_code} %{redirect_url}\n' -d "$(sel bbedit)" "$U/painel/macs/programas/aprovar" | sed "s#$U##"
C -o /dev/null -w '%{http_code} %{redirect_url}\n' -d "$(sel zotero)" -d "$(sel bbedit)" "$U/painel/macs/programas/atualizar" | sed "s#$U##"; jobs 0 2; versoes
passo "tirar um aprovado"; C -o /dev/null -w '%{http_code} %{redirect_url}\n' -d id=zotero "$U/painel/macs/programas/tirar" | sed "s#$U##"; Q "SELECT count(*) FROM thirdparty_custom_apps"
passo "o Homebrew achado pelo nome, em uma amostra dos rótulos"; go run ./sonda/casks "$D/conteudo/pacotes" 2>&1 | tail -60
passo "log do servidor"; grep -E 'level=(WARN|ERROR)' "$D/srv.log" | cut -c1-300 | tail -12
