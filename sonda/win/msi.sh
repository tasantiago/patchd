#!/bin/bash
# msi.sh <parte>: um servidor patchd de verdade neste Windows, o .msi baixado do painel dele, e o que o Windows Installer faz com ele em cada caso.
export MSYS2_ARG_CONV_EXCL='*' MSYS_NO_PATHCONV=1; R=$PWD; D=$(cygpath -m "$RUNNER_TEMP")/srv; mkdir -p "$D/dist" "$D/versoes" /tmp/fotos; M=github.com/tasantiago/patchd; H=patchd.exemplo.local; P=https://$H:8443
echo "127.0.0.1 $H" >> /c/Windows/System32/drivers/etc/hosts
export PATH="$(cygpath -u "${PGBIN:-C:/Program Files/PostgreSQL/17/bin}"):$PATH" PGUSER=postgres PGPASSWORD=root PGHOST=127.0.0.1 PGCLIENTENCODING=UTF8
S=$(powershell -NoProfile -Command "(Get-Service postgresql*).Name" | tr -d '\r' | head -1); powershell -NoProfile -Command "Set-Service $S -StartupType Manual; Start-Service $S"; sleep 4
psql -qc "create database patchd" 2>&1 | tail -1
export PATCHD_DATABASE_URL="postgres://postgres:root@127.0.0.1:5432/patchd?sslmode=disable" PATCHD_LISTEN_ADDR=0.0.0.0:8443 PATCHD_CATALOG_INTERVAL=0 PATCHD_LOG_FORMAT=text PATCHD_JOB_SIGNING_KEY_FILE=$D/job.key PATCHD_PUBLIC_URL=$P PATCHD_TLS_CERT_FILE=$D/srv.crt PATCHD_TLS_KEY_FILE=$D/srv.key PATCHD_AGENT_CA_FILE=$D/ca.crt PATCHD_RELEASES_DIR=$D/versoes CGO_ENABLED=0
certifica() { openssl req -x509 -newkey rsa:2048 -nodes -keyout $D/ca.key -out $D/ca.crt -days 30 -subj "/CN=CA de teste $1" 2>/dev/null
openssl req -newkey rsa:2048 -nodes -keyout $D/srv.key -out $D/srv.csr -subj "/CN=$H" 2>/dev/null
printf 'subjectAltName=DNS:%s\n' "$H" > $D/ext; openssl x509 -req -in $D/srv.csr -CA $D/ca.crt -CAkey $D/ca.key -CAcreateserial -days 30 -out $D/srv.crt -extfile $D/ext 2>/dev/null; }
certifica 1
go build -ldflags "-X $M/internal/buildinfo.Version=v0.90.1" -o $D/patchd-server.exe ./cmd/server & go build -o $D/patchd-release.exe ./cmd/release & wait
$D/patchd-server.exe job keygen -out $D/job.key > $D/keygen.txt 2>&1; J=$(grep -oE '[A-Za-z0-9+/]{43}=' $D/keygen.txt | head -1)
$D/patchd-release.exe keygen -key $D/release.key > $D/rel.txt 2>&1; U=$(grep -oE '[A-Za-z0-9+/]{43}=' $D/rel.txt | head -1)
publica() { go run ./cmd/winres -version $1 -name "Agente patchd" -out cmd/agent >/dev/null || echo "FATO sem recurso de versão"; for x in windows/amd64/.exe windows/arm64/.exe linux/amd64/ linux/arm64/ darwin/amd64/ darwin/arm64/; do IFS=/ read o a e <<<"$x"; GOOS=$o GOARCH=$a go build -ldflags "-s -w -X $M/internal/buildinfo.Version=$1 -X $M/internal/jobs.PublicKey=$J -X $M/internal/release.PublicKey=$U" -o $D/dist/patchd-agent-$o-$a$e ./cmd/agent || echo "FATO nao compilou $x"; done; $D/patchd-release.exe sign -key $D/release.key -version $1 -dist $D/dist -out $D/versoes 2>&1 | tail -1; $D/patchd-server.exe release publish $1 2>&1 | tail -1; }
liga() { (cd $D && exec ./patchd-server.exe >> $D/srv.log 2>&1) & for _ in $(seq 60); do curl -fsS --ssl-no-revoke --cacert $D/ca.crt $P/healthz >/dev/null 2>&1 && break; sleep 1; done; }
desliga() { taskkill /F /IM patchd-server.exe >/dev/null 2>&1; sleep 1; }
publica v0.90.0; liga
SENHA=$(openssl rand -hex 16); echo "$SENHA" | $D/patchd-server.exe user create -name ti -role admin 2>&1 | tail -1
pg() { curl -sS --ssl-no-revoke --cacert $D/ca.crt -b $D/cj -c $D/cj "$@"; }
envia() { local c=$1; shift; pg -o $D/resp -w "envia $c: %{http_code} %{redirect_url}\n" -H "Origin: $P" "$P$c" "$@"; }
sql() { psql -d patchd -At -F ' | ' -c "$1" | tr -d '\r'; }
envia /painel/entrar --data-urlencode usuario=ti --data-urlencode "senha=$SENHA"
token() { envia /painel/configuracao/agente/token -d nota=vm -d validade=24 -d usos=${1:-1} -d onde=interna >&2; grep -oE 'patchd_enr_[A-Za-z0-9_-]+' $D/resp | head -1; }
baixa() { pg -o "$2" -w "baixa: %{http_code} %{size_download} %{content_type}\n" -D $D/cab -H "Origin: $P" $P/painel/configuracao/agente/windows -d token=$1 -d processador=${3:-amd64}; grep -i "disposition\|location" $D/cab | tr -d '\r'; }
maquinas() { echo "FATO máquinas no painel: $(sql 'select count(*) from machines')"; }
espera() { for _ in $(seq ${2:-40}); do [ "$(sql 'select count(*) from machines')" = ${1:-1} ] && break; sleep 1; done; maquinas; }
servico() { echo "FATO serviço: $(powershell -NoProfile -Command "\$s=Get-CimInstance Win32_Service -Filter \"Name='patchd-agent'\"; if (\$s) { \"\$(\$s.State) \$(\$s.StartMode) atrasado=\$(\$s.DelayedAutoStart) pid=\$(\$s.ProcessId) \$(\$s.PathName)\" } else { 'não há' }" | tr -d '\r')"; }
soma() { sha256sum "$1" | cut -c1-16; }
INST="/c/Program Files/patchd/patchd-agent.exe"; PD=/c/ProgramData/patchd; WI=/c/Windows/Installer
limpa() { "$D/dist/patchd-agent-windows-amd64.exe" service uninstall 2>&1 | tail -1; rm -rf "$PD"; [ -e "$PD" ] && echo "FATO a pasta de dados ficou"; [ -e "/c/Program Files/patchd" ] && { echo "FATO a pasta do programa ficou:"; ls -laR "/c/Program Files/patchd"; }; sql "delete from machines" >/dev/null; }
mi() { local f=$1; shift; rm -f $D/i.log; local s=$SECONDS; msiexec.exe /i "$(cygpath -w "$f")" /l*v "$(cygpath -w $D/i.log)" "$@"; echo "FATO msiexec $* saiu $? em $((SECONDS-s))s"; iconv -f UTF-16 -t UTF-8 $D/i.log 2>/dev/null | tr -d '\r' > $D/i.txt; }
diz() { grep -aE "$1" $D/i.txt | cut -c1-260 | head -${2:-12}; }
nolog() { grep -aE "${1:-instalador|registr|ERROR|WARN}" $PD/logs/agent.log | cut -c1-420 | tail -${2:-6}; }
ps1() { powershell -NoProfile -ExecutionPolicy Bypass -File "$@"; }
echo "##### a página do token"; T=$(token 5); sed 's/<[^>]*>/ /g' $D/resp | tr -s ' \n' ' ' | grep -oE 'Windows patchd-agent.{0,900}' | head -1
E=$D/patchd-agente-0.90.0.msi; baixa $T $E; ls -la $E $D/dist/patchd-agent-windows-amd64.exe
case $1 in
a)
echo "##### 0. o que o Windows Installer lê no arquivo"
powershell -NoProfile -Command "\$i=New-Object -ComObject WindowsInstaller.Installer; \$d=\$i.GetType().InvokeMember('OpenDatabase','InvokeMethod',\$null,\$i,@('$(cygpath -w $E)',0)); function L(\$q){ \$v=\$d.GetType().InvokeMember('OpenView','InvokeMethod',\$null,\$d,(\$q)); \$v.GetType().InvokeMember('Execute','InvokeMethod',\$null,\$v,\$null); while(\$r=\$v.GetType().InvokeMember('Fetch','InvokeMethod',\$null,\$v,\$null)){ \$r.GetType().InvokeMember('StringData','GetProperty',\$null,\$r,1) } }; 'FATO tabelas: ' + ((L 'SELECT Name FROM _Tables') -join ' '); 'FATO nome: ' + (L \"SELECT Value FROM Property WHERE Property='ProductName'\"); 'FATO estado do banco: ' + \$d.GetType().InvokeMember('DatabaseState','GetProperty',\$null,\$d,\$null)" 2>&1 | cut -c1-900
[ -n "$WIX" ] && { "$(cygpath -u "$WIX")/bin/smoke.exe" -nologo "$(cygpath -w $E)" 2>&1 | tr -d '\r' | cut -c1-330 | head -60; } || echo "FATO sem o WiX"
ls -la --time-style=full-iso $WI | awk '{print $NF, $5}' | sort > $D/wi0; powershell -NoProfile -Command "(Get-ChildItem 'HKLM:\SOFTWARE\Microsoft\Windows\CurrentVersion\Installer\UserData\S-1-5-18\Products').Count" | tr -d '\r' > $D/pr0
echo "##### 1. calado"; mi $E /qn; servico; espera; echo "FATO instalado é o publicado: $(soma "$INST") $(soma $D/dist/patchd-agent-windows-amd64.exe)"; "$INST" -version; powershell -NoProfile -Command "'FATO versão no arquivo: ' + (Get-Item 'C:\Program Files\patchd\patchd-agent.exe').VersionInfo.FileVersion"
sc.exe qc patchd-agent | tr -d '\r'; sc.exe qfailure patchd-agent | tr -d '\r'; sc.exe qfailureflag patchd-agent | tr -d '\r'; sc.exe qdescription patchd-agent | tr -d '\r'
diz "UILevel|CLIENTPROCESSID|PRONTO|AGENTEATUAL|LIGA|REGISTRADO|Note:|return value 3|rror [0-9]|MsiLockPermissionsEx|SDDL"; nolog "" 20; ls -la "/c/Program Files/patchd" $PD
echo "FATO arquivos com o token: $(grep -rlaF "$T" $PD "/c/Program Files/patchd" $D/i.txt 2>/dev/null | wc -l)"; ls -la --time-style=full-iso $WI | awk '{print $NF, $5}' | sort > $D/wi1; echo "FATO o que sobrou em C:\\Windows\\Installer: $(comm -13 $D/wi0 $D/wi1 | grep -v '^\.' | tr '\n' ' ')"
powershell -NoProfile -Command "'FATO produtos registrados: ' + (Get-ChildItem 'HKLM:\SOFTWARE\Microsoft\Windows\CurrentVersion\Installer\UserData\S-1-5-18\Products').Count + ' (antes: $(cat $D/pr0))'; 'FATO na lista de programas: ' + @(Get-ItemProperty 'HKLM:\SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall\*' | Where-Object DisplayName -like '*equipe de TI*').Count" | tr -d '\r'
sql "select 'FATO usos do token: ' || uses || ' de ' || max_uses from enrollment_tokens"
echo "##### 2. de novo, como a GPO a cada partida"; mi $E /qn; servico; diz "PRONTO|AGENTEATUAL|LIGA|REGISTRADO|Component: |Action start.*Services"; sql "select 'FATO usos do token: ' || uses from enrollment_tokens"
echo "##### 3. o serviço parado por alguém, e o instalador de novo"; sc.exe stop patchd-agent >/dev/null; sleep 6; servico; mi $E /qn; servico
echo "##### 4. dois cliques onde já está"; ps1 sonda/win/janela2.ps1 -Arquivo "$E" -Foto jaestava; servico
echo "##### 5. o install dos arquivos separados por cima"; echo "$T" > $D/t.txt; $D/dist/patchd-agent-windows-amd64.exe install -server $P -enroll-token-file $D/t.txt -ca-file $D/ca.crt; echo "FATO install por cima saiu $?"
echo "##### 6. máquina nova, dois cliques"; limpa; ps1 sonda/win/janela2.ps1 -Arquivo "$E" -Foto pronto; servico; maquinas
;;
b)
echo "##### 7. sem o servidor"; desliga; mi $E /qn; servico; sleep 3; ls $PD "/c/Program Files/patchd"; nolog; liga; espera 1 60; sleep 2; ls $PD; echo "FATO arquivos com o token: $(grep -rlaF "$T" $PD 2>/dev/null | wc -l)"
echo "##### 8. a versão nova por cima, e a antiga depois"; publica v0.90.1; T2=$(token 9); N=$D/patchd-agente-0.90.1.msi; baixa $T2 $N; mi $N /qn; echo "FATO a nova: $("$INST" -version)"; servico; diz "AGENTEATUAL|File: |Restart Manager|RESTART|reboot" 14; mi $E /qn; echo "FATO a antiga por cima: $("$INST" -version)"; servico; maquinas
echo "##### 9. a mesma versão, com o programa estragado"; sc.exe stop patchd-agent >/dev/null; sleep 5; printf 'estragado' | dd of="$INST" bs=1 seek=9000000 conv=notrunc 2>/dev/null; echo "FATO estragado: $(soma "$INST")"; mi $N /qn PRONTO= ; echo "FATO calado: $(soma "$INST") x $(soma $D/dist/patchd-agent-windows-amd64.exe)"; ps1 sonda/win/janela2.ps1 -Arquivo "$N" -Foto conserta; echo "FATO com dois cliques: $(soma "$INST") x $(soma $D/dist/patchd-agent-windows-amd64.exe)"
echo "##### 10. o token que acabou"; limpa; T3=$(token 1); X=$D/x.msi; baixa $T3 $X; sql "update enrollment_tokens set uses=max_uses where id=(select max(id) from enrollment_tokens)" >/dev/null; ps1 sonda/win/janela2.ps1 -Arquivo "$X" -Foto recusado; servico; nolog; echo "FATO e o instalador com o token novo"; mi $N /qn; servico; espera; nolog
echo "##### 11. o arquivo estragado"; limpa; python -c "import sys;p=sys.argv[1];b=bytearray(open(p,'rb').read());n=len(b)//2;b[n]^=255;b[n+1]^=255;open(sys.argv[2],'wb').write(b)" $X $D/ruim.msi; mi $D/ruim.msi /qn; diz "rror [0-9]|return value 3"; servico; ls -la "/c/Program Files/patchd" $PD 2>&1 | head
echo "##### 12. o programa que não abre, como o antivírus deixa"; cp $D/versoes/v0.90.1/patchd-agent-windows-amd64.exe $D/bom.exe 2>/dev/null; ls $D/versoes $D/versoes/v0.90.1 | head -20; sc.exe query patchd-agent | tr -d '\r' | head -4
echo "##### 13. a troca da CA do servidor"; mi $N /qn; espera; servico; desliga; certifica 2; liga; envia /painel/entrar --data-urlencode usuario=ti --data-urlencode "senha=$SENHA"; T4=$(token 5); baixa $T4 $D/ca2.msi; mi $D/ca2.msi /qn; echo "FATO calado, onde já está registrado, a CA nova não entra: $(cmp $D/ca.crt $PD/ca-servidor.crt && echo entrou)"; ps1 sonda/win/janela2.ps1 -Arquivo "$D/ca2.msi" -Foto canova; echo "FATO com dois cliques: $(cmp $D/ca.crt $PD/ca-servidor.crt && echo entrou)"; servico; sleep 5; nolog "" 8
echo "##### 14. o servidor com a CA do sistema"; desliga; (export PATCHD_AGENT_CA_FILE=; liga; envia /painel/entrar --data-urlencode usuario=ti --data-urlencode "senha=$SENHA"; T5=$(token 5); baixa $T5 $D/sem.msi); ps1 sonda/win/janela2.ps1 -Arquivo "$D/sem.msi" -Foto semca; servico
;;
c)
echo "##### 15. sem ser administrador"; ps1 sonda/win/comum2.ps1 -Arquivo "$E"; servico; maquinas
echo "##### 16. como o SYSTEM"; limpa; powershell -NoProfile -Command "\$a=New-ScheduledTaskAction -Execute 'msiexec.exe' -Argument '/i \"$(cygpath -w $E)\" /qn'; Register-ScheduledTask -TaskName inst -Action \$a -User SYSTEM -RunLevel Highest -Force | Out-Null; Start-ScheduledTask inst; for (\$i=0; \$i -lt 60; \$i++) { Start-Sleep 1; if ((Get-ScheduledTask inst).State -ne 'Running') { break } }; \"FATO como SYSTEM: \$((Get-ScheduledTask inst).State) saiu \$((Get-ScheduledTaskInfo inst).LastTaskResult)\""; servico; espera
echo "##### 17. de uma pasta da rede, com o /passive"; limpa; net share patchd$="$(cygpath -w "$D")" /GRANT:Everyone,READ >/dev/null 2>&1; powershell -NoProfile -Command "\$p=Start-Process msiexec '/i \"\\\\localhost\\patchd\$\\patchd-agente-0.90.0.msi\" /passive' -PassThru -Wait; \"FATO da rede saiu \$(\$p.ExitCode)\""; servico; espera
echo "##### 18. o comando da GPO, num .cmd"; printf 'if not exist "%%ProgramData%%\\patchd\\credential.json" msiexec /i "\\\\localhost\\patchd$\\patchd-agente-0.90.0.msi" /qn\r\n' > $D/gpo.cmd; cat $D/gpo.cmd; cmd /c "$(cygpath -w $D/gpo.cmd)"; servico; limpa; cmd /c "$(cygpath -w $D/gpo.cmd)"; echo "FATO gpo saiu $?"; servico; espera
echo "##### 19. a imagem padrão"; limpa; mi $E /qn IMAGEM=1; sleep 4; servico; maquinas; ls $PD; nolog; mi $E /qn IMAGEM=1; sleep 3; nolog "" 3; "$INST" activate; echo "FATO activate saiu $?"; espera 1 60; servico
echo "##### 20. a imagem num computador que já se registrou"; mi $E /qn IMAGEM=1; sleep 4; nolog "" 4; servico; maquinas
echo "##### 21. as opções que alguém deu ao serviço"; limpa; echo "$T" > $D/t.txt; $D/dist/patchd-agent-windows-amd64.exe install -server $P -enroll-token-file $D/t.txt -ca-file $D/ca.crt -no-terminal 2>&1 | tail -2; servico; publica v0.90.1; T2=$(token 5); baixa $T2 $D/n.msi; mi $D/n.msi /qn; servico; "$INST" -version; maquinas
echo "##### 22. o antivírus da Microsoft"; powershell -NoProfile -Command "Get-MpComputerStatus | Select-Object AMServiceEnabled,RealTimeProtectionEnabled,AntivirusSignatureVersion,AntivirusSignatureLastUpdated | Format-List; Set-MpPreference -SubmitSamplesConsent 2 -MAPSReporting 0; (Get-MpPreference).SubmitSamplesConsent" 2>&1 | tr -d '\r' | grep .; for f in $E $D/dist/patchd-agent-windows-amd64.exe; do "/c/Program Files/Windows Defender/MpCmdRun.exe" -Scan -ScanType 3 -File "$(cygpath -w $f)" -DisableRemediation 2>&1 | tr -d '\r' | tail -4; echo "FATO Defender em $(basename $f): saiu ${PIPESTATUS[0]}"; done
;;
esac
limpa; echo "##### o servidor"; grep "level=ERROR" $D/srv.log | cut -c1-300 | head -5; desliga; exit 0
