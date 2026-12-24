#!/bin/bash
# um-arquivo.sh: um servidor patchd de verdade neste Windows, o instalador baixado do painel dele, e o que acontece com ele em cada caso.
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
echo "##### a página do token"; T=$(token 3); sed 's/<[^>]*>/ /g' $D/resp | tr -s ' \n' ' ' | grep -oE 'Windows patchd-agent.{0,1500}' | head -1
baixa $T $D/patchd-agente-0.90.0.exe; baixa $T $D/arm.exe arm64; ls -la $D/patchd-agente-0.90.0.exe $D/dist/patchd-agent-windows-amd64.exe; E=$D/patchd-agente-0.90.0.exe
echo "##### 1. calado"; S0=$SECONDS; $E /quiet; echo "FATO calado saiu $? em $((SECONDS-S0))s"; servico; maquinas
echo "FATO o instalado é o publicado: $(soma "$INST") $(soma $D/dist/patchd-agent-windows-amd64.exe), e o instalador é $(soma $E)"; sql "select 'FATO usos do token: ' || uses || ' de ' || max_uses from enrollment_tokens"; cat $PD/logs/instalacao.log; ls -la $PD; echo "FATO arquivos com o token: $(grep -rlaF "$T" $PD "/c/Program Files/patchd" 2>/dev/null | wc -l)"
echo "##### 2. de novo, como a GPO a cada partida"; $E /quiet; echo "FATO de novo saiu $?"; servico; sql "select 'FATO usos do token: ' || uses from enrollment_tokens"
echo "##### 3. dois cliques: a janela do fim"; powershell -NoProfile -ExecutionPolicy Bypass -File sonda/win/janela.ps1 -Arquivo "$E" -Foto ja-estava
echo "##### 4. sem o servidor"; limpa; desliga; S0=$SECONDS; $E /quiet; echo "FATO sem o servidor saiu $? em $((SECONDS-S0))s"; servico; ls $PD; liga; for _ in $(seq 60); do [ "$(sql 'select count(*) from machines')" = 1 ] && break; sleep 2; done; maquinas; sleep 2; ls $PD; echo "FATO arquivos com o token: $(grep -rlaF "$T" $PD 2>/dev/null | wc -l)"
echo "##### 5. a versão nova por cima, e a antiga depois"; publica v0.90.1; T2=$(token 5); baixa $T2 $D/patchd-agente-0.90.1.exe; $D/patchd-agente-0.90.1.exe /quiet; echo "FATO a nova saiu $?: $("$INST" -version)"; $E /quiet; echo "FATO a antiga por cima saiu $?: $("$INST" -version)"; servico; maquinas
echo "##### 6. máquina nova, dois cliques"; limpa; powershell -NoProfile -ExecutionPolicy Bypass -File sonda/win/janela.ps1 -Arquivo "$D/patchd-agente-0.90.1.exe" -Foto pronto; servico; maquinas
echo "##### 7. o token que acabou"; limpa; T3=$(token 1); baixa $T3 $D/x.exe; sql "update enrollment_tokens set uses=max_uses where id=(select max(id) from enrollment_tokens)" >/dev/null; $D/x.exe /quiet; echo "FATO token gasto saiu $?"; powershell -NoProfile -ExecutionPolicy Bypass -File sonda/win/janela.ps1 -Arquivo "$D/x.exe" -Foto recusado; servico
echo "##### 8. o arquivo estragado"; cp $D/x.exe $D/ruim.exe; python -c "import sys;p=sys.argv[1];b=bytearray(open(p,'rb').read());b[-100]^=1;open(p,'wb').write(b)" $D/ruim.exe; $D/ruim.exe /quiet; echo "FATO estragado saiu $?"
echo "##### 9. sem ser administrador"; powershell -NoProfile -ExecutionPolicy Bypass -File sonda/win/comum.ps1 -Arquivo "$D/patchd-agente-0.90.1.exe"; servico; maquinas
echo "##### 10. como o SYSTEM, sem o /quiet"; limpa; powershell -NoProfile -Command "\$a=New-ScheduledTaskAction -Execute '$D/patchd-agente-0.90.1.exe'; Register-ScheduledTask -TaskName inst -Action \$a -User SYSTEM -RunLevel Highest -Force | Out-Null; Start-ScheduledTask inst; for (\$i=0; \$i -lt 40; \$i++) { Start-Sleep 2; if ((Get-ScheduledTask inst).State -ne 'Running') { break } }; \"FATO como SYSTEM: \$((Get-ScheduledTask inst).State) saiu \$((Get-ScheduledTaskInfo inst).LastTaskResult)\""; servico; maquinas
echo "##### 11. de uma pasta da rede"; limpa; net share patchd$="$(cygpath -w "$D")" /GRANT:Everyone,READ >/dev/null 2>&1; powershell -NoProfile -Command "& '\\\\localhost\\patchd\$\\patchd-agente-0.90.1.exe' /quiet; \"FATO da rede saiu \$LASTEXITCODE\""; servico; maquinas
echo "##### 12. o install com os dados do arquivo, sem rede e à espera"; limpa; $D/patchd-agente-0.90.1.exe install -offline; echo "FATO offline saiu $?"; for _ in $(seq 40); do [ "$(sql 'select count(*) from machines')" = 1 ] && break; sleep 2; done; maquinas
servico; ls $PD; echo "FATO arquivos com o token: $(grep -rlaF "$T2" $PD 2>/dev/null | wc -l)"
echo "##### 13. a imagem padrão"; limpa; $D/patchd-agente-0.90.1.exe install -offline -image; echo "FATO imagem saiu $?"; sleep 5; servico; maquinas; "$INST" activate; echo "FATO activate saiu $?"; for _ in $(seq 40); do [ "$(sql 'select count(*) from machines')" = 1 ] && break; sleep 2; done; maquinas
"$D/patchd-agente-0.90.1.exe" -version; limpa; grep "level=ERROR" $D/srv.log | cut -c1-300 | head -5; desliga; exit 0
