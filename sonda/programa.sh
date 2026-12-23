#!/bin/bash
# Um programa velho num Mac de verdade: aprovar no painel, atualizar com o programa aberto e fechado, e a campanha que insiste. Só num
# executor descartável.
D=/private/tmp/programa; U=http://127.0.0.1:18080; M=github.com/tasantiago/patchd; mkdir -p "$D/conteudo"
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
passo "programas velhos"
curl -fsSL -m 300 -o "$D/ff.pkg" "https://releases.mozilla.org/pub/firefox/releases/160.0/mac/en-US/Firefox%20160.0.pkg" && sudo -n rm -rf /Applications/Firefox.app && sudo -n installer -pkg "$D/ff.pkg" -target / | tail -1
curl -fsSL -m 300 -o "$D/vlc.dmg" "https://get.videolan.org/vlc/3.0.21/macosx/vlc-3.0.21-universal.dmg" && hdiutil attach -nobrowse -quiet -mountpoint "$D/vlcm" "$D/vlc.dmg" && sudo -n cp -R "$D/vlcm/VLC.app" /Applications/ && hdiutil detach -quiet "$D/vlcm"
versoes() { for a in Firefox VLC; do echo "$a $(defaults read "/Applications/$a.app/Contents/Info" CFBundleShortVersionString 2>/dev/null)"; done; }
versoes
sudo -n "$D/ag" install -server $U -enroll-token-file "$D/tok" -checkin-interval 1m 2>&1 | tail -2
MAQ=; for i in $(seq 150); do MAQ=$(Q "SELECT id FROM machines WHERE current_scan_id IS NOT NULL LIMIT 1"); [ -n "$MAQ" ] && break; sleep 2; done; echo "maquina=$MAQ"
wait $CAT
pag() { C "$U/painel/macs/programas" | sed 's/<[^>]*>/ /g' | tr -s ' \n' ' ' | grep -oE 'Esperam aprovação.*Observação|Programas dos Macs .{0,2500}' | tail -1 | cut -c1-1800; }
passo "a página dos programas"; pag
jobs() { a=$1; n=$2; for i in $(seq 240); do k=$(Q "SELECT count(*) FROM jobs WHERE id > $a AND state NOT IN ('pendente','entregue')"); [ "$k" -ge "$n" ] && break; sleep 2; done; Q "SELECT id, type, state, coalesce(detail,'') FROM jobs WHERE id > $a ORDER BY id" | cut -c1-500; }
ult() { Q "SELECT coalesce(max(id),0) FROM jobs"; }
sel() { V=$(Q "SELECT version FROM thirdparty_versions WHERE app='$1' AND os='macos'"); echo "sel=app%3D$1%26versao%3D$V"; }
passo "aprovar o Firefox e o VLC"
C -o /dev/null -w '%{http_code} %{redirect_url}\n' -d "$(sel mozilla-firefox)" -d "$(sel vlc)" -d nota=sonda "$U/painel/macs/programas/aprovar" | sed "s#$U##"
passo "com o Firefox aberto"; open -a Firefox; sleep 12; pgrep -lx firefox; a=$(ult)
C -o /dev/null -w '%{http_code} %{redirect_url}\n' -d "$(sel mozilla-firefox)" -d "$(sel vlc)" "$U/painel/macs/programas/atualizar" | sed "s#$U##"; jobs "$a" 2; versoes
passo "campanha só dos Macs, com o Firefox ainda aberto"; a=$(ult)
"$D/srv" campaign create -name macs -type thirdparty -app mozilla-firefox/macos -version "$(Q "SELECT version FROM thirdparty_versions WHERE app='mozilla-firefox' AND os='macos'")" -all-buildings -unlocated -observe 0 -ttl 24h 2>&1 | tail -2
for i in $(seq 100); do [ "$(Q "SELECT count(*) FROM jobs WHERE id > $a")" -ge 1 ] && break; sleep 2; done; jobs "$a" 1
passo "a pessoa fecha o Firefox: o Mac avisa, e a campanha manda de novo"; date +%T; osascript -e 'tell application "Firefox" to quit' 2>&1 | head -1; sleep 3; pgrep -lx firefox || echo fechado
for i in $(seq 200); do [ "$(Q "SELECT count(*) FROM jobs WHERE id > $a")" -ge 2 ] && break; sleep 2; done; date +%T; jobs "$a" 2; versoes
Q "SELECT id, state, coalesce(detail,'') FROM campaigns" | cut -c1-300
passo "a página depois"; sleep 45; pag
passo "a assinatura e o que ficou"; for a in Firefox VLC; do codesign -d --verbose=2 "/Applications/$a.app" 2>&1 | grep -E "^TeamIdentifier"; codesign --verify --deep --strict "/Applications/$a.app" && echo "$a inteiro"; done
sudo -n tail -6 "/Library/Application Support/patchd/logs/"installomator-job-*.log | cut -c1-200
passo "log do agente"; sudo -n cat "/Library/Application Support/patchd/logs/agent.log" | grep -iE '"level":"(WARN|ERROR)"|programa fechado|terceiros' | cut -c1-330 | tail -20
passo "log do servidor"; grep -E 'level=(WARN|ERROR)' "$D/srv.log" | cut -c1-300 | tail -12
