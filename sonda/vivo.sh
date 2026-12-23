#!/bin/bash
# O agente inteiro, instalado como serviço num Mac de verdade, contra um servidor de verdade. Só num executor descartável.
D=/private/tmp/vivo; U=http://127.0.0.1:18080; M=github.com/tasantiago/patchd; mkdir -p "$D"
V=${V:-}
passo() { echo; echo "### $* [$(date +%H:%M:%S)]"; }
passo "PostgreSQL"
PG="$D/pgsql"
for v in 17.6-1 17.5-1 17.4-1 17.2-1 16.6-1 16.4-1 16.2-1; do
  curl -fsSL -m 240 -o "$D/pg.zip" "https://get.enterprisedb.com/postgresql/postgresql-$v-osx-binaries.zip" && unzip -q -o "$D/pg.zip" 'pgsql/bin/*' 'pgsql/lib/*' 'pgsql/share/*' -d "$D" && { echo "versao=$v"; break; }
done; rm -f "$D/pg.zip"; "$PG/bin/postgres" --version || exit 1
"$PG/bin/initdb" -D "$D/pg" -U postgres -A trust > "$D/initdb.log" 2>&1 || tail -3 "$D/initdb.log"
"$PG/bin/pg_ctl" -D "$D/pg" -o "-p 5439 -c listen_addresses=127.0.0.1 -k /private/tmp" -l "$D/pg.log" -w start > /dev/null || tail -5 "$D/pg.log"
"$PG/bin/createdb" -h 127.0.0.1 -p 5439 -U postgres patchd
Q() { "$PG/bin/psql" -h 127.0.0.1 -p 5439 -U postgres -At -F ' | ' -c "$1" patchd; }
passo "servidor"
go build -o "$D/srv" ./cmd/server || exit 1
"$D/srv" job keygen -out "$D/job.key" > "$D/keygen.txt" 2>&1; "$D/srv" bios keygen -out "$D/guarda.key" > "$D/guarda.txt" 2>&1
PUB=$(grep -oE '[A-Za-z0-9+/]{43}=' "$D/keygen.txt" | head -1)
go build -ldflags "-X $M/internal/jobs.PublicKey=$PUB" -o "$D/ag" ./cmd/agent || exit 1
export PATCHD_DATABASE_URL="postgres://postgres@127.0.0.1:5439/patchd?sslmode=disable" PATCHD_LISTEN_ADDR=127.0.0.1:18080 PATCHD_CATALOG_INTERVAL=0 PATCHD_LOG_FORMAT=text PATCHD_JOB_SIGNING_KEY_FILE="$D/job.key" PATCHD_BIOS_ESCROW_KEY_FILE="$D/guarda.key" PATCHD_ADMIN_LOCAL_MAC=suporte
nohup "$D/srv" > "$D/srv.log" 2>&1 &
for i in $(seq 60); do curl -fsS $U/healthz > /dev/null 2>&1 && break; sleep 0.5; done
SENHA=$(head -c 18 /dev/urandom | base64 | tr -d '/+='); echo "$SENHA" | "$D/srv" user create -name adm -role admin 2>&1 | tail -1
"$D/srv" token create -note vivo > "$D/tok.txt" 2>&1; grep -oE '[A-Za-z0-9_-]{30,}' "$D/tok.txt" | head -1 > "$D/tok"; chmod 600 "$D/tok"
curl -s -c "$D/jar" -o /dev/null -w 'entrar: %{http_code}\n' --data-urlencode usuario=adm --data-urlencode "senha=$SENHA" $U/painel/entrar
passo "instalar o agente como serviço"
mkdir -p "$D"; sudo -n "$D/ag" install -server $U -enroll-token-file "$D/tok" -checkin-interval 1m 2>&1 | tail -5
MAQ=; for i in $(seq 90); do MAQ=$(Q "SELECT id FROM machines WHERE current_scan_id IS NOT NULL LIMIT 1"); [ -n "$MAQ" ] && break; sleep 2; done
echo "maquina=$MAQ"; sudo -n launchctl print system/com.patchd.agent 2>/dev/null | grep -E 'state|pid|last exit' | head -4
LOG="/Library/Application Support/patchd/logs/agent.log"
P=$U/painel/maquinas/$MAQ
estado() { Q "SELECT coalesce(state->'mac', 'null'::jsonb) FROM machines WHERE id = '$MAQ'" 2>&1 | cut -c1-600; }
espera() { # JOB_ID_ANTERIOR
  for i in $(seq ${T:-60}); do l=$(Q "SELECT id, type, state, coalesce(detail,'') FROM jobs WHERE id > $1 ORDER BY id DESC LIMIT 1"); case "$l" in *"| pendente |"*|*"| entregue |"*|"") sleep 2;; *) break;; esac; done; echo "   $l"
}
pede() { # descrição caminho campos...
  local d=$1 c=$2 a; shift 2; a=$(Q "SELECT coalesce(max(id),0) FROM jobs")
  echo "-- $d: $(curl -s -b "$D/jar" -o "$D/resp.html" -w '%{http_code} %{redirect_url}' "$@" "$P/$c" | sed "s#$U##" | cut -c1-300)"; espera "$a"
}
passo "o que o Mac contou"; estado; Q "SELECT count(*) || ' programas' FROM jsonb_array_elements((SELECT report->'software' FROM inventory_reports ORDER BY id DESC LIMIT 1))" 2>&1 | tail -1
passo "correções rápidas"
for c in dns impressao seg-firewall protecoes-mac som-mac; do pede "$c" corrigir -d correcao=$c; done
passo "recado na tela"; pede recado recado --data-urlencode 'texto=Teste do patchd: pode fechar.'
passo "administrador por tempo limitado"
sudo -n sysadminctl -addUser pessoa -password 'Zk4w-9rTq-mmPL-22xy' 2>&1 | sed 's/.*] //' | tail -1
pede dar admin-tempo -d conta=pessoa -d minutos=15 --data-urlencode 'motivo=instalar o driver do scanner'
dseditgroup -o checkmember -m pessoa admin
pede tirar admin-tempo/1/tirar -d x=1; dseditgroup -o checkmember -m pessoa admin
passo "conta de suporte que já existe, com a senha de hoje"
HOJE='Suporte é "2026" $x'
printf '%s\n%s\n' "$HOJE" "$V" > /dev/null
sudo -n sysadminctl -addUser suporte -password "$HOJE" -admin -adminUser runner -adminPassword "$V" 2>&1 | sed 's/.*] //' | tail -1; sysadminctl -secureTokenStatus suporte 2>&1 | sed 's/.*] //'
pede "assumir sem a senha de hoje" admin-local/trocar -d x=1
C=$U/painel/macs/conta-de-suporte
echo "guardar: $(curl -s -b "$D/jar" -o /dev/null -w '%{http_code} %{redirect_url}' --data-urlencode "senha=$HOJE" --data-urlencode "confirmacao=$HOJE" --data-urlencode 'motivo=a mesma em todos' "$C/guardar")"
a=$(Q "SELECT coalesce(max(id),0) FROM jobs"); echo "assumir: $(curl -s -b "$D/jar" -o /dev/null -w '%{http_code} %{redirect_url}' -d x=1 "$C/assumir")"; espera "$a"
echo "continua com o token: $(sysadminctl -secureTokenStatus suporte 2>&1 | sed 's/.*] //')"; dscl . -authonly suporte "$HOJE" 2>&1 | head -1
revela() { curl -s -b "$D/jar" --data-urlencode 'motivo=chamado 1234 do teste' "$P/$1" | sed -n 's/.*<pre class="comando">\([^<]*\)<.*/\1/p' | head -1; }
N=$(Q "SELECT id FROM local_admin_passwords WHERE state='ativa'"); X=$(revela "admin-local/$N/revelar"); [ -n "$X" ] && echo "::add-mask::$X"; dscl . -authonly suporte "$X" && echo "a senha revelada vale"
pede "trocar, com o token" admin-local/trocar -d x=1; sysadminctl -secureTokenStatus suporte 2>&1 | sed 's/.*] //'
passo "FileVault"
for i in $(seq 60); do estado | grep -q '"suporte"' && break; sleep 2; done; estado
pede ligar filevault/ligar -d x=1; fdesetup status
K=$(Q "SELECT id FROM disk_keys WHERE state='ativa'"); X=$(revela "filevault/$K/revelar"); [ -n "$X" ] && echo "::add-mask::$X"
printf '<?xml version="1.0"?><plist version="1.0"><dict><key>Password</key><string>%s</string></dict></plist>' "$X" | sudo -n fdesetup validaterecovery -inputplist
pede conferir filevault/conferir -d x=1; pede trocar filevault/trocar -d x=1; Q "SELECT id, state, checked_at IS NOT NULL, reveals FROM disk_keys ORDER BY id"
sudo -n ls -la "/Library/Application Support/patchd/filevault"
passo "remover um programa"
mkdir -p "$D/raiz/Exemplo Vivo.app/Contents/MacOS"; printf '#!/bin/sh\nsleep 1\n' > "$D/raiz/Exemplo Vivo.app/Contents/MacOS/x"; chmod +x "$D/raiz/Exemplo Vivo.app/Contents/MacOS/x"
cat > "$D/raiz/Exemplo Vivo.app/Contents/Info.plist" <<'Y'
<?xml version="1.0" encoding="UTF-8"?><plist version="1.0"><dict><key>CFBundleIdentifier</key><string>com.exemplo.vivo</string><key>CFBundleShortVersionString</key><string>1.0</string><key>CFBundleExecutable</key><string>x</string><key>CFBundlePackageType</key><string>APPL</string></dict></plist>
Y
pkgbuild --root "$D/raiz" --install-location /Applications --identifier com.exemplo.vivo.pkg --version 1.0 "$D/vivo.pkg" > /dev/null; rm -rf "$D/raiz"; sudo -n installer -pkg "$D/vivo.pkg" -target / | tail -1
for i in $(seq 90); do Q "SELECT 1 FROM inventory_reports WHERE report::text LIKE '%Exemplo Vivo%' LIMIT 1" | grep -q 1 && break; sleep 2; done; echo "apareceu no inventário depois de $((i*2)) s"
curl -s -b "$D/jar" "$P?aba=software&q=Exemplo+Vivo" > "$D/soft.html"; grep -o '<form[^>]*software/remover.*' "$D/soft.html" | grep -o '<input[^>]*>' | head -6 | cut -c1-300
python3 - "$D/soft.html" > "$D/campos.txt" <<'Y'
import html, re, sys
t = open(sys.argv[1], encoding='utf-8').read()
for f in re.findall(r'<form[^>]*software/remover.*?</form>', t, re.S):
    c = dict((html.unescape(a), html.unescape(b)) for a, b in re.findall(r'name="([^"]*)" value="([^"]*)"', f))
    if 'Exemplo Vivo' in ' '.join(c.values()):
        print('\n'.join(f'{k}={v}' for k, v in c.items())); break
Y
A=(); while IFS= read -r l; do A+=(--data-urlencode "$l"); done < "$D/campos.txt"; T=90 pede remover software/remover "${A[@]}"; ls -d "/Applications/Exemplo Vivo.app" 2>&1; pkgutil --pkgs | grep exemplo
passo "diagnóstico"; pede diagnostico diagnostico -d x=1
passo "o serviço sem permissão nenhuma (TCC)"
go build -o "$D/tcc" ./sonda/tcc; cat > "$D/tcc.plist" <<Y
<?xml version="1.0" encoding="UTF-8"?><plist version="1.0"><dict><key>Label</key><string>com.exemplo.tcc</string><key>ProgramArguments</key><array><string>$D/tcc</string><string>$D/tcc.txt</string><string>/Applications/Firefox.app</string><string>/Applications/Google Chrome.app</string></array><key>RunAtLoad</key><true/></dict></plist>
Y
sudo -n cp "$D/tcc.plist" /Library/LaunchDaemons/com.exemplo.tcc.plist; sudo -n launchctl bootstrap system /Library/LaunchDaemons/com.exemplo.tcc.plist; for i in $(seq 30); do grep -q FIM "$D/tcc.txt" 2>/dev/null && break; sleep 1; done; cut -c1-300 "$D/tcc.txt"
csrutil status; echo "a mesma coisa pelo sudo do executor:"; sudo -n "$D/tcc" "$D/tcc2.txt" /Applications/Firefox.app; cut -c1-200 "$D/tcc2.txt" | head -14
passo "log do agente"; sudo -n cat "$LOG" | python3 -c '
import json,sys
for l in sys.stdin:
    try: d=json.loads(l)
    except Exception: print(l[:300].rstrip()); continue
    if d.get("level") in ("WARN","ERROR"): print(d["level"], d.get("msg"), {k:v for k,v in d.items() if k not in ("time","level","msg","app","version")})' | cut -c1-420 | tail -60
passo "log do servidor"; grep -E 'level=(WARN|ERROR)' "$D/srv.log" | cut -c1-300 | tail -20
passo "jobs"; Q "SELECT id, type, state, left(coalesce(detail,''),160) FROM jobs ORDER BY id"
passo "desinstalar"; sudo -n /usr/local/sbin/patchd-agent service uninstall 2>&1 | tail -3; ls /Library/LaunchDaemons | grep -i patchd; sudo -n launchctl print system/com.patchd.agent 2>&1 | head -1
