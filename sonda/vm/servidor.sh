# servidor.sh: um servidor patchd de verdade no hospedeiro, o instalador baixado do painel dele, e o agente cuidando desta máquina.
D=/tmp/srv; mkdir -p $D/dist $D/versoes; M=github.com/tasantiago/patchd; P=https://127.0.0.1:8443; cd "$R" || exit 1
sudo systemctl start postgresql; sleep 3
sudo -u postgres psql -qc "create user patchd superuser password 'patchd'" -c "create database patchd owner patchd"
cat > $D/env <<X
export PATCHD_DATABASE_URL="postgres://patchd:patchd@127.0.0.1:5432/patchd?sslmode=disable" PATCHD_LISTEN_ADDR=0.0.0.0:8443 PATCHD_CATALOG_INTERVAL=${CATALOGO:-0} PATCHD_LOG_FORMAT=text PATCHD_JOB_SIGNING_KEY_FILE=$D/job.key PATCHD_PUBLIC_URL=https://10.0.2.2:8443 PATCHD_TLS_CERT_FILE=$D/srv.crt PATCHD_TLS_KEY_FILE=$D/srv.key PATCHD_AGENT_CA_FILE=$D/ca.crt PATCHD_RELEASES_DIR=$D/versoes PATCHD_BIOS_ESCROW_KEY_FILE=$D/guarda.key
X
. $D/env; export CGO_ENABLED=0; V=v0.90.0; VS=${NOVA:-$V}
openssl req -x509 -newkey rsa:2048 -nodes -keyout $D/ca.key -out $D/ca.crt -days 30 -subj "/CN=CA de teste" 2>/dev/null
openssl req -newkey rsa:2048 -nodes -keyout $D/srv.key -out $D/srv.csr -subj "/CN=patchd.exemplo.local" 2>/dev/null
openssl x509 -req -in $D/srv.csr -CA $D/ca.crt -CAkey $D/ca.key -CAcreateserial -days 30 -out $D/srv.crt -extfile <(echo "subjectAltName=IP:127.0.0.1,IP:10.0.2.2,DNS:patchd.exemplo.local") 2>/dev/null
go build -ldflags "-X $M/internal/buildinfo.Version=$VS" -o $D/patchd-server ./cmd/server && go build -o $D/patchd-release ./cmd/release || exit 1
$D/patchd-server job keygen -out $D/job.key > $D/keygen.txt 2>&1; J=$(grep -oE '[A-Za-z0-9+/]{43}=' $D/keygen.txt | head -1)
$D/patchd-release keygen -key $D/release.key > $D/rel.txt 2>&1; U=$(grep -oE '[A-Za-z0-9+/]{43}=' $D/rel.txt | head -1)
for x in windows/amd64/.exe windows/arm64/.exe linux/amd64/ linux/arm64/ darwin/amd64/ darwin/arm64/; do IFS=/ read o a e <<<"$x"; GOOS=$o GOARCH=$a go build -ldflags "-s -w -X $M/internal/buildinfo.Version=$V -X $M/internal/jobs.PublicKey=$J -X $M/internal/release.PublicKey=$U" -o $D/dist/patchd-agent-$o-$a$e ./cmd/agent || echo "FATO nao compilou $x"; done
$D/patchd-release sign -key $D/release.key -version $V -dist $D/dist -out $D/versoes 2>&1 | tail -3
$D/patchd-server bios keygen -out $D/guarda.key > /dev/null 2>&1
(setsid nohup $D/patchd-server > $D/srv.log 2>&1 &) ; for _ in $(seq 60); do curl -fsS --cacert $D/ca.crt $P/healthz >/dev/null 2>&1 && break; sleep 1; done
$D/patchd-server release publish $V 2>&1 | tail -1
SENHA=$(head -c 18 /dev/urandom | base64 | tr -d '/+='); echo "$SENHA" | $D/patchd-server user create -name ti -role admin 2>&1 | tail -1
cd /tmp/vm || exit 1
pg() { curl -sS --cacert $D/ca.crt -b $D/cj -c $D/cj "$@"; }
envia() { local c=$1; shift; pg -o $D/resp -w "envia $c: %{http_code} %{redirect_url}\n" -H "Origin: $P" "$P$c" "$@"; }
sql() { psql "$PATCHD_DATABASE_URL" -At -F ' | ' -c "$1"; }
envia /painel/entrar --data-urlencode usuario=ti --data-urlencode "senha=$SENHA"
token() { envia /painel/configuracao/agente/token -d nota=vm -d validade=24 -d usos=${1:-1} -d onde=interna >&2; grep -oE 'patchd_enr_[A-Za-z0-9_-]+' $D/resp | head -1; }
F=deb; case $alvo in fedora*|rocky*|leap*|tumble) F=rpm ;; esac
baixa() { pg -o "$2" -w "baixa: %{http_code} %{size_download} %{header_json}\n" -H "Origin: $P" $P/painel/configuracao/agente/linux -d token=$1 -d processador=amd64 -d formato=$F | tr -d '\n' | cut -c1-400; echo; }
[ $F = deb ] && poe='sudo apt-get install -y' tira='sudo apt-get remove -y' || { poe='sudo dnf install -y'; tira='sudo dnf remove -y'; }
case $alvo in leap*|tumble) poe='sudo zypper -n install --allow-unsigned-rpm' tira='sudo zypper -n remove' ;; esac
estado() { v 'echo "FATO servico $(systemctl is-active patchd-agent) $(systemctl is-enabled patchd-agent 2>/dev/null)"; sudo ls -la /usr/lib/patchd-instalador /etc/patchd 2>&1; ls -lZ /usr/local/sbin/patchd-agent 2>&1; (dpkg -l patchd-agente 2>/dev/null || rpm -q patchd-agente) | tail -1; getenforce 2>/dev/null' 2>&1; }
pede() { local n=$1 c=$2; shift 2; envia "/painel/maquinas/$ID/$c" "$@"; local j; j=$(sql "select max(id) from jobs"); for _ in $(seq ${VOLTAS:-60}); do [ "$(sql "select state in ('pendente','entregue') from jobs where id=${j:-0}")" = f ] && break; sleep 3; done; echo "FATO $n: $(sql "select type, state, left(replace(detail, chr(10), ' / '), 700) from jobs where id=${j:-0}")"; }
