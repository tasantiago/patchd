#!/bin/bash
# descoberta.sh: os comandos que a Descoberta mostra, rodados como estão, contra este mesmo Windows.
export MSYS2_ARG_CONV_EXCL='*' MSYS_NO_PATHCONV=1; R=$PWD; D=$(cygpath -m "$RUNNER_TEMP")/srv; mkdir -p "$D/dist" "$D/versoes" /tmp/fotos; M=github.com/tasantiago/patchd; H=patchd.exemplo.local; P=https://$H:8443
echo "127.0.0.1 $H" >> /c/Windows/System32/drivers/etc/hosts
export PATH="$(cygpath -u "${PGBIN:-C:/Program Files/PostgreSQL/17/bin}"):$PATH" PGUSER=postgres PGPASSWORD=root PGHOST=127.0.0.1 PGCLIENTENCODING=UTF8
S=$(powershell -NoProfile -Command "(Get-Service postgresql*).Name" | tr -d '\r' | head -1); powershell -NoProfile -Command "Set-Service $S -StartupType Manual; Start-Service $S"; sleep 4
psql -qc "create database patchd" 2>&1 | tail -1
export PATCHD_DATABASE_URL="postgres://postgres:root@127.0.0.1:5432/patchd?sslmode=disable" PATCHD_LISTEN_ADDR=0.0.0.0:8443 PATCHD_CATALOG_INTERVAL=0 PATCHD_LOG_FORMAT=text PATCHD_JOB_SIGNING_KEY_FILE=$D/job.key PATCHD_PUBLIC_URL=$P PATCHD_TLS_CERT_FILE=$D/srv.crt PATCHD_TLS_KEY_FILE=$D/srv.key PATCHD_AGENT_CA_FILE=$D/ca.crt PATCHD_RELEASES_DIR=$D/versoes CGO_ENABLED=0
openssl req -x509 -newkey rsa:2048 -nodes -keyout $D/ca.key -out $D/ca.crt -days 30 -subj "/CN=CA de teste" 2>/dev/null
openssl req -newkey rsa:2048 -nodes -keyout $D/srv.key -out $D/srv.csr -subj "/CN=$H" 2>/dev/null
printf 'subjectAltName=DNS:%s\n' "$H" > $D/ext; openssl x509 -req -in $D/srv.csr -CA $D/ca.crt -CAkey $D/ca.key -CAcreateserial -days 30 -out $D/srv.crt -extfile $D/ext 2>/dev/null
go build -ldflags "-X $M/internal/buildinfo.Version=v0.90.1" -o $D/patchd-server.exe ./cmd/server && go build -o $D/patchd-release.exe ./cmd/release || exit 1
$D/patchd-server.exe job keygen -out $D/job.key > $D/keygen.txt 2>&1; J=$(grep -oE '[A-Za-z0-9+/]{43}=' $D/keygen.txt | head -1)
$D/patchd-release.exe keygen -key $D/release.key > $D/rel.txt 2>&1; U=$(grep -oE '[A-Za-z0-9+/]{43}=' $D/rel.txt | head -1)
publica() { for x in windows/amd64/.exe windows/arm64/.exe linux/amd64/ linux/arm64/ darwin/amd64/ darwin/arm64/; do IFS=/ read o a e <<<"$x"; GOOS=$o GOARCH=$a go build -ldflags "-s -w -X $M/internal/buildinfo.Version=$1 -X $M/internal/jobs.PublicKey=$J -X $M/internal/release.PublicKey=$U" -o $D/dist/patchd-agent-$o-$a$e ./cmd/agent || echo "FATO nao compilou $x"; done; $D/patchd-release.exe sign -key $D/release.key -version $1 -dist $D/dist -out $D/versoes 2>&1 | tail -1; $D/patchd-server.exe release publish $1 2>&1 | tail -1; }
liga() { (cd $D && exec ./patchd-server.exe > $D/srv.log 2>&1) & for _ in $(seq 60); do curl -fsS --ssl-no-revoke --cacert $D/ca.crt $P/healthz >/dev/null 2>&1 && break; sleep 1; done; }
desliga() { taskkill /F /IM patchd-server.exe >/dev/null 2>&1; sleep 1; }
publica v0.90.0; liga
SENHA=$(openssl rand -hex 16); echo "$SENHA" | $D/patchd-server.exe user create -name ti -role admin 2>&1 | tail -1
pg() { curl -sS --ssl-no-revoke --cacert $D/ca.crt -b $D/cj -c $D/cj "$@"; }
envia() { local c=$1; shift; pg -o $D/resp -w "envia $c: %{http_code} %{redirect_url}\n" -H "Origin: $P" "$P$c" "$@"; }
sql() { psql -d patchd -At -F ' | ' -c "$1" | tr -d '\r'; }
envia /painel/entrar --data-urlencode usuario=ti --data-urlencode "senha=$SENHA"
token() { envia /painel/configuracao/agente/token -d nota=vm -d validade=24 -d usos=${1:-1} -d onde=interna >&2; grep -oE 'patchd_enr_[A-Za-z0-9_-]+' $D/resp | head -1; }
baixa() { pg -o "$2" -w "baixa: %{http_code} %{size_download} %{content_type}\n" -D $D/cab -H "Origin: $P" $P/painel/configuracao/agente/windows -d token=$1 -d processador=${3:-amd64}; grep -i disposition $D/cab | tr -d '\r'; }
maquinas() { echo "FATO máquinas no painel: $(sql 'select count(*) from machines')"; }
servico() { echo "FATO serviço: $(powershell -NoProfile -Command "\$s=Get-CimInstance Win32_Service -Filter \"Name='patchd-agent'\"; if (\$s) { \"\$(\$s.State) pid=\$(\$s.ProcessId) \$(\$s.PathName)\" } else { 'não há' }" | tr -d '\r')"; }
soma() { sha256sum "$1" | cut -c1-16; }
INST="/c/Program Files/patchd/patchd-agent.exe"; PD=/c/ProgramData/patchd
limpa() { "$D/dist/patchd-agent-windows-amd64.exe" service uninstall 2>&1 | tail -1; rm -rf "$PD"; [ -e "$PD" ] && echo "FATO a pasta de dados ficou"; sql "delete from machines" >/dev/null; }
T=$(token 5); mkdir -p $D/pasta; baixa $T $D/pasta/patchd-agente-0.90.0.exe
powershell -NoProfile -Command "Enable-PSRemoting -Force -SkipNetworkProfileCheck | Out-Null; Set-Item WSMan:\\localhost\\Client\\TrustedHosts -Value '*' -Force; Set-Service seclogon -StartupType Manual"
export SENHA_TEC="Aa1!$(openssl rand -hex 8)"
powershell -NoProfile -Command "New-LocalUser tec -Password (ConvertTo-SecureString \$env:SENHA_TEC -AsPlainText -Force) -PasswordNeverExpires | Out-Null; Add-LocalGroupMember Administrators tec"
echo "##### PowerShell remoto, o texto do painel"
go run ./sonda/dica 127.0.0.1 windows powershell | tee $D/ps.txt
{ echo '$ErrorActionPreference="Stop"; $cred = New-Object PSCredential "tec", (ConvertTo-SecureString $env:SENHA_TEC -AsPlainText -Force)'; sed 's/(Get-Credential)/$cred/' $D/ps.txt; } > $D/pasta/ps.ps1
printf '\xEF\xBB\xBF' | cat - $D/pasta/ps.ps1 > $D/pasta/remoto.ps1; rm $D/pasta/ps.ps1
(cd $D/pasta && powershell -NoProfile -ExecutionPolicy Bypass -File remoto.ps1; echo "FATO o comando saiu $?"); servico; maquinas; ls /c/Windows/Temp | grep -c '^patchd-' | sed 's/^/FATO pastas que sobraram: /'
echo "##### PsExec, o texto do painel"; limpa
curl -fsSL -o $D/pasta/PsExec.exe https://live.sysinternals.com/PsExec64.exe; ls -la $D/pasta
go run ./sonda/dica 127.0.0.1 windows psexec | tee $D/pe.txt
sed 's/^PsExec.exe/.\\PsExec.exe -accepteula/; s/-u DOMINIO\\SEU_USUARIO/-u tec -p $env:SENHA_TEC/' $D/pe.txt > $D/pasta/pe.ps1; printf '\xEF\xBB\xBF' | cat - $D/pasta/pe.ps1 > $D/pasta/psexec.ps1; rm $D/pasta/pe.ps1
(cd $D/pasta && powershell -NoProfile -ExecutionPolicy Bypass -File psexec.ps1 2>&1 | tail -8); servico; maquinas; ls /c/Windows/patchd-agente* 2>/dev/null | wc -l | sed 's/^/FATO instaladores que sobraram na pasta do Windows: /'
echo "##### o do guia, sem conta"; limpa; (cd $D/pasta && ./PsExec.exe -accepteula '\\127.0.0.1' -h -c patchd-agente-0.90.0.exe /quiet 2>&1 | tail -4); servico; maquinas
limpa; desliga; exit 0
