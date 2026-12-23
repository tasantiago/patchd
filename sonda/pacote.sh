#!/bin/bash
# Do instalador feito pelo painel à versão seguinte do agente, num Mac de verdade, contra um servidor de verdade com HTTPS e CA própria.
# Só num executor descartável.
D=/private/tmp/pacote; H=patchd.exemplo.local; U=https://$H:18443; M=github.com/tasantiago/patchd; mkdir -p "$D/dist" "$D/rel"
passo() { echo; echo "### $* [$(date +%H:%M:%S)]"; }
uname -m; sw_vers -productVersion; git status --porcelain | head -3
passo "PostgreSQL"; PG="$D/pgsql"
for v in 17.6-1 17.5-1 17.4-1; do curl -fsSL -m 240 -o "$D/pg.zip" "https://get.enterprisedb.com/postgresql/postgresql-$v-osx-binaries.zip" && unzip -q -o "$D/pg.zip" 'pgsql/bin/*' 'pgsql/lib/*' 'pgsql/share/*' -d "$D" && break; done; rm -f "$D/pg.zip"; "$PG/bin/postgres" --version || exit 1
"$PG/bin/initdb" -D "$D/pg" -U postgres -A trust > "$D/initdb.log" 2>&1 || tail -3 "$D/initdb.log"
"$PG/bin/pg_ctl" -D "$D/pg" -o "-p 5439 -c listen_addresses=127.0.0.1 -k /private/tmp" -l "$D/pg.log" -w start > /dev/null || tail -5 "$D/pg.log"
"$PG/bin/createdb" -h 127.0.0.1 -p 5439 -U postgres patchd
Q() { "$PG/bin/psql" -h 127.0.0.1 -p 5439 -U postgres -At -F ' | ' -c "$1" patchd; }
passo "certificado, chaves e servidor"
echo "127.0.0.1 $H" | sudo -n tee -a /etc/hosts > /dev/null
openssl req -x509 -newkey rsa:2048 -nodes -keyout "$D/ca.key" -out "$D/ca.pem" -days 30 -subj "/CN=CA de teste" -addext "basicConstraints=critical,CA:TRUE" 2>/dev/null
openssl req -newkey rsa:2048 -nodes -keyout "$D/tls.key" -out "$D/tls.csr" -subj "/CN=$H" 2>/dev/null; printf "subjectAltName=DNS:$H\nextendedKeyUsage=serverAuth\nbasicConstraints=CA:FALSE\n" > "$D/ext"
openssl x509 -req -in "$D/tls.csr" -CA "$D/ca.pem" -CAkey "$D/ca.key" -CAcreateserial -days 20 -extfile "$D/ext" -out "$D/tls.pem" 2>/dev/null; chmod 600 "$D/tls.key"
go build -ldflags "-X $M/internal/buildinfo.Version=v0.99.0" -o "$D/srv" ./cmd/server && go build -o "$D/assina" ./cmd/release || exit 1
"$D/srv" job keygen -out "$D/job.key" > "$D/keygen.txt" 2>&1; JP=$(grep -oE '[A-Za-z0-9+/]{43}=' "$D/keygen.txt" | head -1); UP=$("$D/assina" keygen -key "$D/release.key" 2>/dev/null)
versao() { # compila, assina e publica
  for a in amd64 arm64; do GOARCH=$a CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X $M/internal/buildinfo.Version=$1 -X $M/internal/release.PublicKey=$UP -X $M/internal/jobs.PublicKey=$JP" -o "$D/dist/patchd-agent-darwin-$a" ./cmd/agent || exit 1; done
  "$D/assina" sign -key "$D/release.key" -version "$1" -dist "$D/dist" -out "$D/rel" && "$D/srv" release publish "$1" 2>&1 | tail -1; }
export PATCHD_DATABASE_URL="postgres://postgres@127.0.0.1:5439/patchd?sslmode=disable" PATCHD_LISTEN_ADDR=127.0.0.1:18443 PATCHD_CATALOG_INTERVAL=0 PATCHD_LOG_FORMAT=text PATCHD_JOB_SIGNING_KEY_FILE="$D/job.key" PATCHD_TLS_CERT_FILE="$D/tls.pem" PATCHD_TLS_KEY_FILE="$D/tls.key" PATCHD_TLS_CERT="$D/tls.pem" PATCHD_TLS_KEY="$D/tls.key" PATCHD_PUBLIC_URL=$U PATCHD_AGENT_CA_FILE="$D/ca.pem" PATCHD_RELEASES_DIR="$D/rel"
versao v0.90.1
nohup "$D/srv" > "$D/srv.log" 2>&1 &
C() { curl -s --cacert "$D/ca.pem" -b "$D/jar" -c "$D/jar" "$@"; }
for i in $(seq 60); do C -f $U/healthz > /dev/null 2>&1 && break; sleep 0.5; done; [ "$i" = 60 ] && tail -5 "$D/srv.log"
SENHA=$(head -c 18 /dev/urandom | base64 | tr -d '/+='); echo "$SENHA" | "$D/srv" user create -name adm -role admin 2>&1 | tail -1
C -o /dev/null -w 'entrar: %{http_code}\n' --data-urlencode usuario=adm --data-urlencode "senha=$SENHA" $U/painel/entrar
passo "o instalador, como a TI o baixa"
C -d nota=Macs -d validade=24 -d usos=5 -d onde=interna $U/painel/configuracao/agente/token > "$D/tok.html"; T=$(grep -oE 'patchd_enr_[A-Za-z0-9_-]+' "$D/tok.html" | head -1); echo "::add-mask::$T"
C -D "$D/cab" -o "$D/baixado.pkg" --data-urlencode "token=$T" $U/painel/configuracao/agente/mac; grep -iE '^(HTTP|content-)' "$D/cab"; P=$(sed -n 's/.*filename="\([^"]*\)".*/\1/p' "$D/cab" | tr -d '\r'); mv "$D/baixado.pkg" "$D/$P"; ls -l "$D/$P" | awk '{print $5, $9}'
xattr -w com.apple.quarantine "0083;$(printf %x $(date +%s));Safari;" "$D/$P"; pkgutil --check-signature "$D/$P" | head -3; installer -pkginfo -pkg "$D/$P"
passo "instalar, como a documentação manda"; sudo -n installer -pkg "$D/$P" -target /; echo "saida $?"; sudo -n cat /Library/Logs/patchd-instalacao.log | cut -c1-300; pkgutil --pkgs | grep -i patchd
[ -x /usr/local/sbin/patchd-agent ] || exit 1
MAQ=; for i in $(seq 150); do MAQ=$(Q "SELECT id FROM machines WHERE current_scan_id IS NOT NULL LIMIT 1"); [ -n "$MAQ" ] && break; sleep 2; done; echo "maquina=$MAQ, depois de $((i*2)) s"
A=/usr/local/sbin/patchd-agent; situacao() { "$A" -version; codesign --verify --strict "$A" && echo "assinatura boa"; codesign -d -r- "$A" 2>&1 | grep designated; codesign -d --verbose=2 "$A" 2>&1 | grep -E 'flags|Authority'; sudo -n launchctl print system/io.github.tasantiago.patchd.agent 2>/dev/null | grep -E '^	(state|pid|runs|last exit)'; Q "SELECT agent_version FROM machines WHERE id='$MAQ'"; }
situacao; Q "SELECT state->'mac' FROM machines WHERE id='$MAQ'" | cut -c1-500
passo "recado na tela"; a=$(Q "SELECT coalesce(max(id),0) FROM jobs"); C -o /dev/null -w '%{http_code}\n' --data-urlencode 'texto=Teste do patchd: pode fechar.' "$U/painel/maquinas/$MAQ/recado"; for i in $(seq 60); do l=$(Q "SELECT id, type, state, coalesce(detail,'') FROM jobs WHERE id > $a ORDER BY id DESC LIMIT 1"); case "$l" in *"| pendente |"*|*"| entregue |"*|"") sleep 2;; *) break;; esac; done; echo "   $l"
passo "a versão seguinte: o agente se atualiza sozinho"; versao v0.90.2; C -o /dev/null -w 'buscar agora: %{http_code}\n' -d x=1 "$U/painel/maquinas/$MAQ/buscar"
for i in $(seq 90); do [ "$(Q "SELECT agent_version FROM machines WHERE id='$MAQ'")" = v0.90.2 ] && break; sleep 4; done; echo "depois de $((i*4)) s"; situacao
passo "log do agente"; sudo -n cat "/Library/Application Support/patchd/logs/agent.log" | python3 -c '
import json,sys
for l in sys.stdin:
    try: d=json.loads(l)
    except Exception: print(l[:300].rstrip()); continue
    if d.get("level") in ("WARN","ERROR") or "atualiza" in d.get("msg","").lower() or "vers" in d.get("msg","").lower(): print(d["level"], d.get("msg"), {k:v for k,v in d.items() if k not in ("time","level","msg","app")})' | cut -c1-420 | tail -40
passo "log do servidor"; grep -E 'level=(WARN|ERROR)' "$D/srv.log" | cut -c1-300 | tail -20; Q "SELECT id, type, state, left(coalesce(detail,''),160) FROM jobs ORDER BY id"
passo "desinstalar"; sudo -n "$A" service uninstall 2>&1 | tail -3; ls /Library/LaunchDaemons | grep -i patchd; sudo -n launchctl print system/io.github.tasantiago.patchd.agent 2>&1 | head -1
