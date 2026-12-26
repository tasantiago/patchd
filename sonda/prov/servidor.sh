#!/bin/bash
# servidor.sh: um servidor patchd de verdade no runner, ao alcance da máquina virtual em 10.0.2.2, e o painel pelo curl.
R=$PWD; D=/tmp/srv; mkdir -p $D/dist $D/versoes; M=github.com/tasantiago/patchd; P=https://10.0.2.2:8443; L=https://127.0.0.1:8443
sudo systemctl start postgresql; sudo -u postgres psql -qc "create role patchd login superuser password 'x'" -c "create database patchd owner patchd"
export PATCHD_DATABASE_URL="postgres://patchd:x@127.0.0.1:5432/patchd?sslmode=disable" PATCHD_LISTEN_ADDR=0.0.0.0:8443 PATCHD_CATALOG_INTERVAL=0 PATCHD_LOG_FORMAT=text PATCHD_JOB_SIGNING_KEY_FILE=$D/job.key PATCHD_PUBLIC_URL=$P PATCHD_TLS_CERT_FILE=$D/srv.crt PATCHD_TLS_KEY_FILE=$D/srv.key PATCHD_AGENT_CA_FILE=$D/ca.crt PATCHD_RELEASES_DIR=$D/versoes CGO_ENABLED=0
openssl req -x509 -newkey rsa:2048 -nodes -keyout $D/ca.key -out $D/ca.crt -days 30 -subj "/CN=CA de teste" 2>/dev/null
openssl req -newkey rsa:2048 -nodes -keyout $D/srv.key -out $D/srv.csr -subj "/CN=patchd" 2>/dev/null
printf 'subjectAltName=IP:10.0.2.2,IP:127.0.0.1\n' > $D/ext; openssl x509 -req -in $D/srv.csr -CA $D/ca.crt -CAkey $D/ca.key -CAcreateserial -days 30 -out $D/srv.crt -extfile $D/ext 2>/dev/null
go build -ldflags "-X $M/internal/buildinfo.Version=v0.90.0" -o $D/patchd-server ./cmd/server && go build -o $D/patchd-release ./cmd/release || exit 1
$D/patchd-server job keygen -out $D/job.key > $D/keygen.txt 2>&1; J=$(grep -oE '[A-Za-z0-9+/]{43}=' $D/keygen.txt | head -1)
$D/patchd-release keygen -key $D/release.key > $D/rel.txt 2>&1; U=$(grep -oE '[A-Za-z0-9+/]{43}=' $D/rel.txt | head -1)
for x in windows/amd64/.exe windows/arm64/.exe linux/amd64/ linux/arm64/ darwin/amd64/ darwin/arm64/; do IFS=/ read o a e <<<"$x"; GOOS=$o GOARCH=$a go build -ldflags "-s -w -X $M/internal/buildinfo.Version=v0.90.0 -X $M/internal/jobs.PublicKey=$J -X $M/internal/release.PublicKey=$U" -o $D/dist/patchd-agent-$o-$a$e ./cmd/agent || echo "FATO nao compilou $x"; done
$D/patchd-release sign -key $D/release.key -version v0.90.0 -dist $D/dist -out $D/versoes 2>&1 | tail -1; $D/patchd-server release publish v0.90.0 2>&1 | tail -1
(cd $D && exec ./patchd-server > $D/srv.log 2>&1) & for _ in $(seq 60); do curl -fsS --cacert $D/ca.crt $L/healthz >/dev/null 2>&1 && break; sleep 1; done
SENHA=$(openssl rand -hex 16); echo "$SENHA" | $D/patchd-server user create -name ti -role admin 2>&1 | tail -1
# A sessão é do endereço do painel: o curl vai a 10.0.2.2 pelo laço local.
pg() { curl -sS --cacert $D/ca.crt --connect-to 10.0.2.2:8443:127.0.0.1:8443 -b $D/cj -c $D/cj "$@"; }
envia() { local c=$1; shift; pg -o $D/resp -w "envia $c: %{http_code} %{redirect_url}\n" -H "Origin: $P" "$P$c" "$@"; }
sql() { PGPASSWORD=x psql -h 127.0.0.1 -U patchd -d patchd -At -F ' | ' -c "$1"; }
envia /painel/entrar --data-urlencode usuario=ti --data-urlencode "senha=$SENHA"
# ficha <tombo> <série> <nome> <imagem>: abre, autoriza e diz o número.
ficha() {
  envia /painel/provisionamento -d tombo=$1 -d serie=$2 -d nome=$3 -d imagem=$4 -d setor=PROTOCOLO
  N=$(sql "select max(id) from provision_orders"); V=$(pg "$P/painel/provisionamento/$N" | grep -oE 'name="versao" value="[0-9]+"' | grep -oE '[0-9]+')
  envia /painel/provisionamento/$N/autorizar -d confirma=$1 -d prazo=3 -d ciente=sim -d versao=$V
}
