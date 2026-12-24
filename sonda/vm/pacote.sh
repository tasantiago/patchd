# pacote.sh: um servidor patchd de verdade no hospedeiro, o instalador baixado do painel dele, e o agente cuidando desta máquina.
D=/tmp/srv; mkdir -p $D/dist $D/versoes; M=github.com/tasantiago/patchd; P=https://127.0.0.1:8443; cd "$R" || exit 1
sudo systemctl start postgresql; sleep 3
sudo -u postgres psql -qc "create user patchd superuser password 'patchd'" -c "create database patchd owner patchd"
cat > $D/env <<X
export PATCHD_DATABASE_URL="postgres://patchd:patchd@127.0.0.1:5432/patchd?sslmode=disable" PATCHD_LISTEN_ADDR=0.0.0.0:8443 PATCHD_CATALOG_INTERVAL=0 PATCHD_LOG_FORMAT=text PATCHD_JOB_SIGNING_KEY_FILE=$D/job.key PATCHD_PUBLIC_URL=https://10.0.2.2:8443 PATCHD_TLS_CERT_FILE=$D/srv.crt PATCHD_TLS_KEY_FILE=$D/srv.key PATCHD_AGENT_CA_FILE=$D/ca.crt PATCHD_RELEASES_DIR=$D/versoes PATCHD_BIOS_ESCROW_KEY_FILE=$D/guarda.key
X
. $D/env; export CGO_ENABLED=0; V=v0.90.0
openssl req -x509 -newkey rsa:2048 -nodes -keyout $D/ca.key -out $D/ca.crt -days 30 -subj "/CN=CA de teste" 2>/dev/null
openssl req -newkey rsa:2048 -nodes -keyout $D/srv.key -out $D/srv.csr -subj "/CN=patchd.exemplo.local" 2>/dev/null
openssl x509 -req -in $D/srv.csr -CA $D/ca.crt -CAkey $D/ca.key -CAcreateserial -days 30 -out $D/srv.crt -extfile <(echo "subjectAltName=IP:127.0.0.1,IP:10.0.2.2,DNS:patchd.exemplo.local") 2>/dev/null
go build -ldflags "-X $M/internal/buildinfo.Version=$V" -o $D/patchd-server ./cmd/server && go build -o $D/patchd-release ./cmd/release || exit 1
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
F=deb; case $alvo in fedora*|rocky*) F=rpm ;; esac
baixa() { pg -o "$2" -w "baixa: %{http_code} %{size_download} %{header_json}\n" -H "Origin: $P" $P/painel/configuracao/agente/linux -d token=$1 -d processador=amd64 -d formato=$F | tr -d '\n' | cut -c1-400; echo; }
[ $F = deb ] && poe='sudo apt-get install -y' tira='sudo apt-get remove -y' || { poe='sudo dnf install -y'; tira='sudo dnf remove -y'; }
estado() { v 'echo "FATO servico $(systemctl is-active patchd-agent) $(systemctl is-enabled patchd-agent 2>/dev/null)"; sudo ls -la /usr/lib/patchd-instalador /etc/patchd 2>&1; ls -lZ /usr/local/sbin/patchd-agent 2>&1; (dpkg -l patchd-agente 2>/dev/null || rpm -q patchd-agente) | tail -1; getenforce 2>/dev/null' 2>&1; }

echo "##### 1. Sem o servidor no ar: o motivo, e a nova tentativa"
T=$(token 5); baixa $T a.$F; pega a.$F /tmp/a.$F
v 'sudo iptables -I OUTPUT -d 10.0.2.2 -p tcp --dport 8443 -j REJECT 2>/dev/null || { sudo nft add table inet corta; sudo nft add chain inet corta o "{ type filter hook output priority 0; }"; sudo nft add rule inet corta o ip daddr 10.0.2.2 tcp dport 8443 reject; }'
v "cd /tmp && $poe ./a.$F > /tmp/i.log 2>&1; echo \"FATO sem o servidor, saiu \$?\"; tail -12 /tmp/i.log"; estado
v 'sudo iptables -D OUTPUT -d 10.0.2.2 -p tcp --dport 8443 -j REJECT 2>/dev/null; sudo nft delete table inet corta 2>/dev/null; sudo /usr/lib/patchd-instalador/instalar.sh; echo "FATO nova tentativa, saiu $?"; sudo tail -5 /var/log/patchd-instalacao.log'; estado
sleep 5; sql "select evidence->>'hostname', left(id,8), enrolled_at::time(0), agent_version from machines"
if [ $F = deb ]; then v 'sudo dpkg --configure -a; echo "FATO dpkg --configure -a: $?"; dpkg -l patchd-agente | tail -1; sudo apt-get check 2>&1 | tail -1'; fi

echo "##### 2. Tirar e pôr de novo: a mesma máquina"
v "$tira patchd-agente > /tmp/t.log 2>&1; echo \"FATO tirou \$?\"; tail -4 /tmp/t.log; ls /usr/lib/patchd-instalador /etc/systemd/system/patchd-agent.service /usr/local/sbin/patchd-agent 2>&1; sudo ls /var/lib/patchd | head -5"
v "cd /tmp && $poe ./a.$F > /tmp/i.log 2>&1; echo \"FATO pos de novo, saiu \$?\"; tail -4 /tmp/i.log"; estado
sleep 5; sql "select evidence->>'hostname', left(id,8), enrolled_at::time(0), agent_version from machines"; sql "select id, uses, max_uses from enrollment_tokens"

echo "##### 3. Um pacote mais novo por cima"
T=$(token 5); baixa $T b.$F; pega b.$F /tmp/b.$F; v "cd /tmp && $poe ./b.$F > /tmp/i.log 2>&1; echo \"FATO por cima, saiu \$?\"; tail -6 /tmp/i.log"; estado

echo "##### 4. O token já usado, em outro computador"
sleep 60; ID=$(sql "select id from machines limit 1"); sql "select hostname, agent_version, os_name, os_version from inventory_reports order by id desc limit 2"
pede() { local n=$1 c=$2; shift 2; envia "/painel/maquinas/$ID/$c" "$@"; local j; j=$(sql "select max(id) from jobs"); for _ in $(seq ${VOLTAS:-60}); do [ "$(sql "select state in ('pendente','entregue') from jobs where id=${j:-0}")" = f ] && break; sleep 3; done; echo "FATO $n: $(sql "select type, state, left(replace(detail, chr(10), ' / '), 700) from jobs where id=${j:-0}")"; }
echo "##### 5. O dia a dia de quem atende, com as proteções do sistema ligadas (SELinux, AppArmor)"
pede "diagnóstico" diagnostico
for c in dns relogio servicos pacotes-linux som-linux lojas-linux dominio-linux; do pede "correção $c" corrigir -d correcao=$c; done
pede "instalar htop" software/instalar --data-urlencode app= -d pacote=htop; v 'command -v htop; rpm -q htop 2>/dev/null || dpkg -l htop | tail -1'
sudo true; v 'sudo useradd -m -s /bin/bash bia; echo "bia:Prov1soria-xyz" | sudo chpasswd'
pede "administrador por um tempo" admin-tempo -d conta=bia -d minutos=15 --data-urlencode "motivo=chamado 1234"; v 'sudo -l -U bia | tail -2; sudo ls -laZ /etc/sudoers.d; echo "Prov1soria-xyz" | su bia -c "sudo -S -p \"\" id" 2>&1 | tail -1'
envia /painel/configuracao/parametros --data-urlencode "grupo=Segurança dos dispositivos" -d PATCHD_ADMIN_LOCAL_LINUX=suporte; sql "select key, value from settings"
pede "conta de suporte" admin-local/trocar; v 'id suporte; sudo passwd -S suporte'
pede "buscar atualizações" buscar; sql "select count(*) from machine_updates" 2>/dev/null
pg "$P/painel/maquinas/$ID?aba=pendencias" -o $D/pag; grep -oE 'name="item" value="[^"]*"' $D/pag | head -5; grep -oE 'href="/painel/patch/item[^"]*"' $D/pag | sort -u | head -5
echo "##### o que o sistema negou"; v 'sudo journalctl -b -q _TRANSPORT=audit -o cat 2>/dev/null | grep -i denied | sort | uniq -c | sort -rn | head -20; sudo ausearch -m avc -ts boot 2>/dev/null | grep denied | cut -c1-300 | head -20; sudo journalctl -k -q -o cat | grep -i "apparmor=.DENIED" | head -5; sudo journalctl -u patchd-agent -q -o cat -p warning | tail -20'
echo "##### 6. Reiniciar pelo painel"
v 'cat /proc/sys/kernel/random/boot_id'; VOLTAS=120 pede "reiniciar" reiniciar -d aviso=60 -d quando=agora; v 'cat /proc/sys/kernel/random/boot_id; systemctl is-active patchd-agent'
echo "##### 7. Pela instalação da área de trabalho (PackageKit)"
v "$tira patchd-agente > /tmp/t.log 2>&1; echo \"FATO tirou \$?\"; ${poe/ -y/ -y} packagekit packagekit-tools PackageKit > /tmp/p.log 2>&1 || $poe packagekit packagekit-tools > /tmp/p.log 2>&1 || $poe PackageKit > /tmp/p.log 2>&1; command -v pkcon"
v "timeout 120 sudo pkcon -y --allow-untrusted install-local /tmp/b.$F 2>&1 | tail -4; echo \"FATO pkcon \$?\""; estado
tail -5 $D/srv.log | cut -c1-300; grep -c "level=ERROR" $D/srv.log
