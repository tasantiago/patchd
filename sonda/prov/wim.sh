#!/bin/bash
# wim.sh <outra|mesma>: a imagem da casa. Instala um Windows de referência, generaliza, captura num .wim, divide, monta o pen drive de verdade (FAT32, sem o CD) com
# o pacote da ficha e instala outra máquina. mesma: a conta local da referência tem o nome da que a ficha cria.
MODO=kms; CONTA=suporte; . sonda/prov/comum.sh; REF=modelo; [ "$1" = mesma ] && REF=suporte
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
open('/tmp/ref/antes.cmd','w').write('\r\n'.join(['@echo off','reg add HKLM\\SYSTEM\\CurrentControlSet\\Control\\BitLocker /v PreventDeviceEncryption /t REG_DWORD /d 1 /f','reg add HKLM\\SOFTWARE\\Policies\\Microsoft\\WindowsStore /v AutoDownload /t REG_DWORD /d 2 /f','reg add HKLM\\SOFTWARE\\Policies\\Microsoft\\Windows\\CloudContent /v DisableWindowsConsumerFeatures /t REG_DWORD /d 1 /f','']))
U='reg add "HKLM\\SOFTWARE\\Microsoft\\Windows\\CurrentVersion\\Uninstall\\ProgramaDaCasa" '
open('/tmp/ref/casa.cmd','w').write('\r\n'.join(['@echo off','md C:\\Casa','echo programa da casa > C:\\Casa\\programa.txt',U+'/v DisplayName /d "Programa da casa" /f',U+'/v DisplayVersion /d 1.2.3 /f',U+'/v Publisher /d Casa /f','manage-bde -status C: > %1\\bitlocker.txt','timeout /t 90 /nobreak','echo vai generalizar >> %1\\diario.txt','C:\\Windows\\System32\\Sysprep\\sysprep.exe /generalize /oobe /shutdown /quiet','echo sysprep terminou com %errorlevel% >> %1\\diario.txt','copy C:\\Windows\\System32\\Sysprep\\Panther\\setuperr.log %1\\','']))
P
grep -A3 -i 'autologon\|<Path>\|CommandLine' /tmp/ref/autounattend.xml | cut -c1-220
cd /mnt/vm; pendrive /tmp/ref 200M; liga REF0001 1; T0=$SECONDS
for i in $(seq 180); do sleep 20; [ $((i%9)) = 0 ] && foto ref$((i/3)); kill -0 $(cat pid) 2>/dev/null || { echo "FATO a referência desligou aos $(((SECONDS-T0)/60)) min"; break; }; done
kill $(cat pid) 2>/dev/null && { foto ref-fim 1000; echo "FATO a referência não desligou"; }; sleep 3; le bitlocker.txt; le diario.txt; le setuperr.log | head -20
# ---- a captura
sudo modprobe nbd max_part=8; sudo qemu-nbd -r -c /dev/nbd0 d.qcow2; sleep 3; lsblk /dev/nbd0
T0=$SECONDS; sudo wimlib-imagex capture /dev/nbd0p3 install.wim "Padrao da casa" --compress=XPRESS 2>&1 | tail -3; sudo chown $USER install.wim; ls -la install.wim | sed "s/^/FATO capturada em $((SECONDS-T0)) s: /"
wimlib-imagex info install.wim 2>/dev/null | grep -a 'Name\|Index\|Edition\|Generalized\|Build\|Total Bytes\|System State\|Description' | sed 's/^/FATO wim: /'
sudo qemu-nbd -d /dev/nbd0 >/dev/null; rm -f d.qcow2; mkdir -p swm; wimlib-imagex split install.wim swm/install.swm 3800 2>&1 | tail -1; ls -la swm | sed 's/^/FATO partes: /'
SHA=$(sha256sum install.wim | cut -c1-64); rm -f install.wim
# ---- a ficha com a imagem da casa, e o pen drive de verdade
cd $GITHUB_WORKSPACE; envia /painel/imagens -d "nome=Windows 11 da casa" -d instalador=windows -d versao=25H2 -d "edicao=Windows 11 Pro" -d arquitetura=amd64 -d em-uso=sim -d idioma=en-US -d teclado=0416:00010416 -d conta=$CONTA -d kms=sim -d midia=propria -d indice=1 -d "sha256=$SHA" --data-urlencode 'origem=\\servidor.exemplo.local\imagens\casa.wim'
sql "select 'FATO imagem: ' || id || ' ' || name from provision_images"; ficha 41210 ABC1210 PC-041210 $(sql "select max(id) from provision_images")
rm -rf /tmp/k; mkdir -p /tmp/k; pg -o $D/k.zip -w "FATO pen drive da casa: %{http_code} %{size_download}\n" -H "Origin: $P" $P/painel/provisionamento/$N/pendrive -d disco=apagar -d confirma=41210; unzip -o -q $D/k.zip -d /tmp/k; tr -d '\r' < /tmp/k/patchd/LEIA-ME.txt | grep -v '^Senha' | head -24 | sed 's/^/leia-me: /'; grep -A4 'InstallFrom' /tmp/k/autounattend.xml
cd /mnt/vm; rm -f usb.img; truncate -s 15G usb.img; mkfs.vfat -F 32 -n WINUSB usb.img >/dev/null; mkdir -p iso stick; sudo mount -o loop,ro win.iso iso; sudo mount -o loop,uid=$(id -u) usb.img stick
rsync -r --exclude sources/install.wim --exclude sources/install.esd iso/ stick/; cp swm/*.swm stick/sources/; cp -r /tmp/k/* stick/; ls -la stick stick/sources/install* | sed 's/^/pen drive: /'; df -h stick | tail -1; sync; sudo umount stick iso; rm -rf swm win.iso; df -h /mnt | tail -1
CD=; USBOOT=,bootindex=1; liga ABC1210 041210; T0=$SECONDS; V=
for i in $(seq 120); do sleep 20; [ $((i%6)) = 0 ] && foto casa$((i/3)); E=$(etapa); [ "$E" != "$V" ] && { echo "FATO $(((SECONDS-T0)/60)) min: a ficha está em $E"; foto muda-${E// /-}; V=$E; F=$i; }; [ "${V%% *}" = instalada ] && [ $((i-F)) -ge 12 ] && break; done
foto antes-de-entrar 1000; SN=$(tr -d '\r' < /tmp/k/patchd/LEIA-ME.txt | sed -n 's/^Senha: //p'); mon "sendkey spc"; sleep 8; for c in $(grep -o . <<<"$SN"); do case $c in [A-Z]) k=shift-${c,,};; -) k=minus;; *) k=$c;; esac; mon "sendkey $k"; sleep 0.2; done; sleep 1; mon "sendkey ret"; sleep 75; foto dentro1 1000; sleep 60; foto dentro2 1000
sql "select 'FATO evento: ' || at || ' ' || kind || ' | ' || by || ' | ' || detail from provision_events where order_id=$N order by id" 2>&1; sql "select 'FATO máquina: ' || id from machines"; sql "select 'FATO inventário: ' || (document->'os')::text from inventories" 2>&1 | head -3; sql "select 'FATO programa da casa no inventário: ' || (document::text like '%Programa da casa%') from inventories" 2>&1 | head
mon "system_powerdown"; for _ in $(seq 40); do kill -0 $(cat pid) 2>/dev/null || break; sleep 3; done; kill $(cat pid) 2>/dev/null; sleep 2
sudo mount -o loop,ro usb.img stick; cat stick/patchd/instalacao.txt | sed 's/^/FATO instalacao.txt: /'; sudo umount stick
sudo qemu-nbd -c /dev/nbd0 d.qcow2; sleep 3; mkdir -p alvo; sudo mount -t ntfs-3g -o ro,remove_hiberfile /dev/nbd0p3 alvo || sudo mount -t ntfs-3g -o ro /dev/nbd0p3 alvo
echo "FATO o arquivo da casa: $(sudo cat alvo/Casa/programa.txt)"; sudo ls alvo/Users | sed 's/^/FATO conta: /'; sudo ls -la alvo/Windows/Setup/Scripts "alvo/Program Files/patchd" 2>&1 | sed 's/^/sobrou: /'
sudo find alvo/Windows/Panther alvo/Windows/System32/Sysprep -iname '*unattend*' 2>/dev/null | while read f; do echo "FATO $f: senha da ficha $(sudo grep -ac "$SN" "$f"), senha da referência $(sudo grep -ac Prova-da-casa "$f")"; done
sudo umount alvo; sudo qemu-nbd -d /dev/nbd0 >/dev/null; grep "level=ERROR" $D/srv.log | cut -c1-300 | head -5; exit 0
