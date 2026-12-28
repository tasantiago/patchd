#!/bin/bash
# wim.sh <outra|mesma>: a imagem da casa. Instala um Windows de referência, generaliza, captura num .wim, divide, monta o pen drive de verdade (FAT32, sem o CD) com
# o pacote da ficha e instala outra máquina. mesma: a conta local da referência tem o nome da que a ficha cria.
VAR=$1; MODO=kms; CONTA=suporte; . sonda/prov/comum.sh; REF=modelo; [ "$1" = mesma ] && REF=suporte
sudo apt-get install -y -qq wimtools rsync >/dev/null 2>&1; wimlib-imagex --version | head -1
kit apagar; wait $ISO; cat /tmp/iso.txt
# ---- a referência
mkdir -p /tmp/ref; REF=$REF python3 - <<'P'
import re,os
x=open('/tmp/k/autounattend.xml',encoding='utf-8').read().replace('\r\n','\n')
r=os.environ['REF']; senha='Prova-da-casa-2026'
i=x.index('<RunSynchronous>'); j=x.index('</RunSynchronous>')+17; x=x[:i]+x[j:]   # sem a conferência
x=re.sub(r'<ComputerName>.*?</ComputerName>','<ComputerName>REFERENCIA</ComputerName>',x)
i=x.index('<RunSynchronous>'); a=x.index('<Path>',i); b=x.index('</Path>',a); x=x[:a]+'<Path>cmd /c for %d in (D E F G H) do if exist %d:\\antes.cmd call %d:\\antes.cmd'+x[b:]
a=x.index('<CommandLine>'); b=x.index('</CommandLine>'); x=x[:a]+'<CommandLine>cmd /c for %d in (D E F G H) do if exist %d:\\casa.cmd call %d:\\casa.cmd %d:'+x[b:]
i=x.index('<LocalAccount '); a=x.index('<Name>',i); b=x.index('</Name>',a); x=x[:a]+'<Name>'+r+x[b:]
a=x.index('<Value>',i); b=x.index('</Value>',a); x=x[:a]+'<Value>'+senha+x[b:]
x=x.replace('<UserAccounts>','<AutoLogon><Enabled>true</Enabled><LogonCount>1</LogonCount><Username>'+r+'</Username><Password><Value>'+senha+'</Value><PlainText>true</PlainText></Password></AutoLogon>\n<UserAccounts>',1)
open('/tmp/ref/autounattend.xml','w',encoding='utf-8').write(x.replace('\n','\r\n'))
open('/tmp/ref/antes.cmd','w').write('\r\n'.join(['@echo off','reg add HKLM\\SYSTEM\\CurrentControlSet\\Control\\BitLocker /v PreventDeviceEncryption /t REG_DWORD /d 1 /f','reg add HKLM\\SOFTWARE\\Policies\\Microsoft\\WindowsStore /v AutoDownload /t REG_DWORD /d 2 /f','reg add HKLM\\SOFTWARE\\Policies\\Microsoft\\EdgeUpdate /v UpdateDefault /t REG_DWORD /d 0 /f','reg add HKLM\\SOFTWARE\\Policies\\Microsoft\\EdgeUpdate /v AutoUpdateCheckPeriodMinutes /t REG_DWORD /d 0 /f','reg add HKLM\\SOFTWARE\\Policies\\Microsoft\\Windows\\CloudContent /v DisableWindowsConsumerFeatures /t REG_DWORD /d 1 /f','']))
U='reg add "HKLM\\SOFTWARE\\Microsoft\\Windows\\CurrentVersion\\Uninstall\\ProgramaDaCasa" '
open('/tmp/ref/casa.cmd','w').write('\r\n'.join(['@echo off','md C:\\Casa','echo programa da casa > C:\\Casa\\programa.txt',U+'/v DisplayName /d "Programa da casa" /f',U+'/v DisplayVersion /d 1.2.3 /f',U+'/v Publisher /d Casa /f','manage-bde -status C: > %1\\bitlocker.txt','timeout /t 90 /nobreak','if exist %1\\agente.msi msiexec /i %1\\agente.msi /qn /norestart','if exist %1\\agente.msi timeout /t 90 /nobreak','reagentc /info > %1\\re-antes.txt','if not exist %1\\semtira.txt reagentc /disable > %1\\re-tira.txt 2>&1','dir /a C:\\Windows\\System32\\Recovery > %1\\re-depois.txt','echo vai generalizar >> %1\\diario.txt','C:\\Windows\\System32\\Sysprep\\sysprep.exe /generalize /oobe /shutdown /quiet','echo sysprep terminou com %errorlevel% >> %1\\diario.txt','copy C:\\Windows\\System32\\Sysprep\\Panther\\setuperr.log %1\\','']))
P
grep -A3 -i 'autologon\|<Path>\|CommandLine' /tmp/ref/autounattend.xml | cut -c1-220
[ "$1" = semtira ] && echo x > /tmp/ref/semtira.txt
[ "$1" = agente ] && cp /tmp/k/patchd/patchd-agente.msi /tmp/ref/agente.msi
cd /mnt/vm; pendrive /tmp/ref 200M; sudo groupadd vmref; for t in iptables ip6tables; do sudo $t -I OUTPUT -m owner --gid-owner vmref ! -o lo -j REJECT; done
qemu-system-x86_64() { sudo setpriv --reuid $(id -u) --regid vmref --init-groups /usr/bin/qemu-system-x86_64 "$@"; }; liga REF0001 1; unset -f qemu-system-x86_64; T0=$SECONDS; ps -o user,group,comm -p $(cat pid)
for i in $(seq 180); do sleep 20; [ $((i%9)) = 0 ] && foto ref$((i/3)); kill -0 $(cat pid) 2>/dev/null || { echo "FATO a referência desligou aos $(((SECONDS-T0)/60)) min"; break; }; done
kill $(cat pid) 2>/dev/null && { foto ref-fim 1000; echo "FATO a referência não desligou"; }; sleep 3; le bitlocker.txt; le diario.txt; le re-antes.txt; le re-tira.txt; le re-depois.txt; echo "FATO máquinas depois da referência: $(sql 'select id from machines' 2>&1 | paste -sd';')"; le setuperr.log | head -20; sudo iptables -vnL OUTPUT | grep -i "gid match" | head -2 | sed "s/^/FATO internet barrada na referencia: /"; sudo iptables -vnL OUTPUT | sed -n 1,4p
# ---- a captura, com o DISM do próprio instalador do Windows, num disco à parte: como a pessoa faz
cat > /tmp/captura.py <<'P'
x=open('/tmp/k/autounattend.xml',encoding='utf-8').read().replace('\r\n','\n')
a=x.index('<Path>',x.index('<RunSynchronous>')); b=x.index('</Path>',a)
x=x[:a]+'<Path>cmd /c for %d in (C D E F G H I) do if exist %d:\\captura.cmd call %d:\\captura.cmd %d:'+x[b:]
import os; os.makedirs('/tmp/cap',exist_ok=True); open('/tmp/cap/autounattend.xml','w',encoding='utf-8').write(x.replace('\n','\r\n'))
l=['@echo off','set W=','set I=','for %%d in (C D E F G H I) do if exist %%d:\\Casa\\programa.txt set W=%%d:','for %%d in (C D E F G H I) do if exist %%d:\\imagens.txt set I=%%d:',
'echo windows em %W% imagens em %I% > %1\\cap.txt','format %I% /FS:NTFS /Q /Y /V:IMAGENS >> %1\\cap.txt 2>&1','md %I%\\tmp',
'set COMO=scratch','dism /Capture-Image /ImageFile:%I%\\install.wim /CaptureDir:%W%\\ /ScratchDir:%I%\\tmp /Name:"Padrao da casa" >> %1\\cap.txt 2>&1','if not errorlevel 1 goto foi',
'copy X:\\windows\\Logs\\DISM\\dism.log %1\\dism1.log','del %I%\\install.wim','set COMO=sem-comprimir','dism /Capture-Image /ImageFile:%I%\\install.wim /CaptureDir:%W%\\ /ScratchDir:%I%\\tmp /Compress:none /Name:"Padrao da casa" >> %1\\cap.txt 2>&1','if not errorlevel 1 goto foi',
'copy X:\\windows\\Logs\\DISM\\dism.log %1\\dism2.log','del %I%\\install.wim','set COMO=maxima','dism /Capture-Image /ImageFile:%I%\\install.wim /CaptureDir:%W%\\ /ScratchDir:%I%\\tmp /Compress:max /CheckIntegrity /Verify /Name:"Padrao da casa" >> %1\\cap.txt 2>&1',
':foi','echo capturou do jeito %COMO% erro %errorlevel% >> %1\\cap.txt','copy X:\\windows\\Logs\\DISM\\dism.log %1\\dism3.log','dism /Get-ImageInfo /ImageFile:%I%\\install.wim /Index:1 >> %1\\cap.txt 2>&1','md %I%\\partes','dism /Split-Image /ImageFile:%I%\\install.wim /SWMFile:%I%\\partes\\install.swm /FileSize:3800 >> %1\\cap.txt 2>&1','dir %I%\\ %I%\\partes >> %1\\cap.txt','wpeutil shutdown','ping -n 60 127.0.0.1 >nul','']
open('/tmp/cap/captura.cmd','w').write('\r\n'.join(l))
P
python3 /tmp/captura.py; pendrive /tmp/cap 200M; truncate -s 45G img.raw; printf 'label: gpt\ntype=EBD0A0A2-B9E5-4433-87C0-68B6B72699C7\n' | sudo sfdisk -q img.raw; L=$(sudo losetup -fP --show img.raw); sudo mkfs.ntfs -q -F ${L}p1; mkdir -p imgs; sudo mount -t ntfs-3g ${L}p1 imgs; echo x | sudo tee imgs/imagens.txt >/dev/null; sudo umount imgs; sudo losetup -d $L
GUARDA="$MAIS"; MAIS="$MAIS -drive file=img.raw,if=none,id=im,format=raw,cache=unsafe -device ide-hd,drive=im,bus=ide.2"; liga REF0001 1 0; MAIS="$GUARDA"; T0=$SECONDS
for i in $(seq 150); do sleep 20; [ $((i%9)) = 0 ] && foto cap$((i/3)); kill -0 $(cat pid) 2>/dev/null || { echo "FATO capturou e desligou aos $(((SECONDS-T0)/60)) min"; break; }; done; kill $(cat pid) 2>/dev/null; sleep 3
for f in dism1 dism2 dism3; do echo "## $f"; le $f.log | grep -i 'error\|0x8\|warn' | tail -25 | cut -c1-300; done
le cap.txt | grep -v '%\]\|\[=' | sed 's/^/FATO /' | head -90
L=$(sudo losetup -fP --show img.raw); sudo mount -t ntfs-3g -o ro ${L}p1 imgs; sudo chmod -R a+r imgs 2>/dev/null; sudo wimlib-imagex info imgs/install.wim --extract-xml x.xml; sudo iconv -f utf-16 -t utf-8 x.xml | cut -c1-2500 | sed 's/^/FATO xml do DISM: /'; echo
mkdir -p dism wl; sudo cp imgs/partes/*.swm dism/; sudo chown -R $USER dism; sudo umount imgs; sudo losetup -d $L; rm -f img.raw
sudo modprobe nbd max_part=8; sudo qemu-nbd -r -c /dev/nbd0 d.qcow2; sleep 3; sudo wimlib-imagex capture /dev/nbd0p3 w.wim "Padrao da casa" --compress=XPRESS 2>&1 | tail -1; sudo chown $USER w.wim; sudo qemu-nbd -d /dev/nbd0 >/dev/null; rm -f d.qcow2
wimlib-imagex info w.wim --extract-xml x.xml; iconv -f utf-16 -t utf-8 x.xml | cut -c1-2500 | sed 's/^/FATO xml do wimlib: /'; echo
mkdir -p iso; sudo mount -o loop,ro win.iso iso; wimlib-imagex info iso/sources/install.wim --extract-xml x.xml; iconv -f utf-16 -t utf-8 x.xml | grep -o '<IMAGE INDEX="6">.*</IMAGE>' | sed 's#</IMAGE>.*##' | cut -c1-2200 | sed 's/^/FATO xml da Microsoft: /'; sudo umount iso
W=WINDOWS; wimlib-imagex info w.wim 1 --image-property $W/ARCH=9 --image-property $W/EDITIONID=Professional --image-property $W/INSTALLATIONTYPE=Client --image-property $W/PRODUCTTYPE=WinNT --image-property "$W/PRODUCTSUITE=Terminal Server" --image-property $W/SYSTEMROOT=WINDOWS --image-property $W/LANGUAGES/LANGUAGE=en-US --image-property $W/LANGUAGES/DEFAULT=en-US --image-property FLAGS=Professional --image-property "DISPLAYNAME=Windows 11 Pro" --image-property "DISPLAYDESCRIPTION=Windows 11 Pro" 2>&1 | tail -2
wimlib-imagex info w.wim --extract-xml x.xml; iconv -f utf-16 -t utf-8 x.xml | cut -c1-2500 | sed 's/^/FATO xml corrigido: /'; echo
wimlib-imagex split w.wim wl/install.swm 3800 2>&1 | tail -1; rm -f w.wim; SHA=$(echo x | sha256sum | cut -c1-64); ls -la dism wl | sed 's/^/FATO partes: /'
# ---- a ficha com a imagem da casa, e o pen drive de verdade
cd $GITHUB_WORKSPACE; envia /painel/entrar --data-urlencode usuario=ti --data-urlencode "senha=$SENHA"; envia /painel/imagens -d "nome=Windows 11 da casa" -d instalador=windows -d versao=25H2 -d "edicao=Windows 11 Pro" -d arquitetura=amd64 -d em-uso=sim -d idioma=en-US -d teclado=0416:00010416 -d conta=$CONTA -d kms=sim -d midia=propria -d indice=1 -d "sha256=$SHA" --data-urlencode 'origem=\\servidor.exemplo.local\imagens\casa.wim'
sql "select 'FATO imagem: ' || id || ' ' || name from provision_images"; ficha 41210 ABC1210 PC-041210 $(sql "select max(id) from provision_images")
rm -rf /tmp/k; mkdir -p /tmp/k; pg -o $D/k.zip -w "FATO pen drive da casa: %{http_code} %{size_download}\n" -H "Origin: $P" $P/painel/provisionamento/$N/pendrive -d disco=apagar -d confirma=41210; unzip -o -q $D/k.zip -d /tmp/k; tr -d '\r' < /tmp/k/patchd/LEIA-ME.txt | grep -v '^Senha' | head -24 | sed 's/^/leia-me: /'; [ $VAR = nome ] && sed -i 's#<Key>/IMAGE/INDEX</Key>#<Key>/IMAGE/NAME</Key>#; s#<Value>1</Value>#<Value>Padrao da casa</Value>#' /tmp/k/autounattend.xml; grep -A4 'InstallFrom' /tmp/k/autounattend.xml; printf 'for %%%%d in (C D E F G H) do if exist %%%%d:\\logs.cmd (md %%%%d:\\diag\r\nxcopy /y /s X:\\Windows\\Panther\\*.* %%%%d:\\diag\\\r\nxcopy /y /s /h X:\\$WINDOWS.~BT\\Sources\\Panther\\*.* %%%%d:\\diag\\bt\\\r\ndir /s /b /a X:\\*.log > %%%%d:\\diag\\onde.txt)\r\n' > /tmp/k/logs.cmd; cat /tmp/k/logs.cmd
tenta() { cd /mnt/vm; echo "######## instalar com a captura do $1"; [ -n "$(ls $1/*.swm 2>/dev/null)" ] || { echo "FATO $1: sem captura"; return 1; }
cd /mnt/vm; rm -f usb.img; truncate -s 15G usb.img; mkfs.vfat -F 32 -n WINUSB usb.img >/dev/null; mkdir -p iso stick; sudo mount -o loop,ro win.iso iso; sudo mount -o loop,uid=$(id -u) usb.img stick
rsync -r --exclude sources/install.wim --exclude sources/install.esd iso/ stick/; cp $1/*.swm stick/sources/ 2>/dev/null; cp -r /tmp/k/* stick/; ls -la stick stick/sources/install* | sed 's/^/pen drive: /'; df -h stick | tail -1; sync; sudo umount stick iso;  df -h /mnt | tail -1
CD=; USBOOT=,bootindex=3; liga ABC1210 041210; T0=$SECONDS; V=
for i in $(seq 120); do sleep 20; [ $((i%3)) = 0 ] && foto $1$((i/3)); E=$(etapa); [ "$E" != "$V" ] && { echo "FATO $(((SECONDS-T0)/60)) min: a ficha está em $E"; foto muda-${E// /-}; V=$E; F=$i; }; T=$(du -m d.qcow2 | cut -f1); [ $((i%6)) = 0 ] && echo "FATO $(((SECONDS-T0)/60)) min: $T MB no disco"; [ $i -ge 15 ] && [ $T -lt 600 ] && { echo "FATO parou no começo"; break; }; [ "${V%% *}" = instalada ] && [ $((i-F)) -ge 6 ] && break; done
if [ $(du -m d.qcow2 | cut -f1) -lt 600 ]; then mon "sendkey shift-f10"; sleep 6; for l in c d; do for k in $l shift-semicolon backslash l o g s dot c m d ret; do mon "sendkey $k"; sleep 0.25; done; sleep 12; done; foto prompt-$1 1000; mon quit; sleep 3; sudo mount -o loop,ro usb.img stick; find stick/diag -type f | head -40 | xargs ls -la; tr -d '\r' < stick/diag/onde.txt | head -20 | sed 's/^/onde: /'; for f in $(find stick/diag -name 'setuperr.log' -o -name 'setupact.log'); do echo "##### $f"; tr -d '\0\r' < $f | grep -ai 'error\|fail\|wim\|swm\|image' | tail -${LINHAS:-70} | cut -c1-330 | sed 's/^/registro: /'; done; sudo umount stick; return 1; fi; [ "${V%% *}" = instalada ]
}
tenta dism && echo "FATO INSTALOU com a captura do dism" || { kill $(cat pid) 2>/dev/null; sleep 3; tenta wl && echo "FATO INSTALOU com a captura do wimlib corrigida"; } || exit 0
foto antes-de-entrar 1000; SN=$(tr -d '\r' < /tmp/k/patchd/LEIA-ME.txt | sed -n 's/^Senha: //p'); mon "sendkey spc"; sleep 8; for c in $(grep -o . <<<"$SN"); do case $c in [A-Z]) k=shift-${c,,};; -) k=minus;; *) k=$c;; esac; mon "sendkey $k"; sleep 0.2; done; sleep 1; mon "sendkey ret"; sleep 75; foto dentro1 1000; sleep 60; foto dentro2 1000
sql "select 'FATO evento: ' || at || ' ' || kind || ' | ' || by || ' | ' || detail from provision_events where order_id=$N order by id" 2>&1; sql "select 'FATO máquina: ' || id from machines"; sql "select 'FATO inventário: ' || (document->'os')::text from inventories" 2>&1 | head -3; sql "select 'FATO programa da casa no inventário: ' || (document::text like '%Programa da casa%') from inventories" 2>&1 | head
mon "system_powerdown"; for _ in $(seq 40); do kill -0 $(cat pid) 2>/dev/null || break; sleep 3; done; kill $(cat pid) 2>/dev/null; sleep 2
sudo mount -o loop,ro usb.img stick; cat stick/patchd/instalacao.txt | sed 's/^/FATO instalacao.txt: /'; sudo umount stick
sudo qemu-nbd -c /dev/nbd0 d.qcow2; sleep 3; mkdir -p alvo; sudo mount -t ntfs-3g -o ro,remove_hiberfile /dev/nbd0p3 alvo || sudo mount -t ntfs-3g -o ro /dev/nbd0p3 alvo
echo "FATO o arquivo da casa: $(sudo cat alvo/Casa/programa.txt)"; sudo ls alvo/Users | sed 's/^/FATO conta: /'; sudo ls -la alvo/Windows/Setup/Scripts "alvo/Program Files/patchd" 2>&1 | sed 's/^/sobrou: /'
sudo find alvo/Windows/Panther alvo/Windows/System32/Sysprep -iname '*unattend*' 2>/dev/null | while read f; do echo "FATO $f: senha da ficha $(sudo grep -ac "$SN" "$f"), senha da referência $(sudo grep -ac Prova-da-casa "$f")"; done
sudo umount alvo; sudo qemu-nbd -d /dev/nbd0 >/dev/null; grep "level=ERROR" $D/srv.log | cut -c1-300 | head -5; exit 0
