#!/bin/bash
# ciclo.sh <kms|msdm>: a máquina certa, do pen drive à ficha instalada, e o que ficou no disco. msdm: a chave está gravada na placa, como nos de fábrica.
MODO=$1; CONTA=suporte; . sonda/prov/comum.sh; SER=ABC1200; PASTA=/tmp/k
if [ "$2" = varios ]; then ficha 41201 ABC1201 PC-041201 1; MEIO=$N; ficha 41202 ABC1202 PC-041202 1; N=$MEIO; SER=ABC1201; PASTA=/tmp/k/patchd/fichas/$N
  pg -o $D/k.zip -w "FATO pen drive de varios: %{http_code} %{size_download} %{content_type}\n" -H "Origin: $P" $P/painel/provisionamento/pendrive -F imagem=1 -F ficha=1 -F ficha=2 -F ficha=3 -F disco=apagar -F quantos=3; mkdir -p /tmp/k; unzip -o -q $D/k.zip -d /tmp/k
  [ -n "$3" ] && python3 sonda/prov/muda.py $3
else kit apagar; fi; find /tmp/k -type f | xargs ls -la; cat /tmp/k/patchd/agente.cmd /tmp/k/patchd/no-fim.cmd; wait $ISO; cat /tmp/iso.txt; cd /mnt/vm; pendrive /tmp/k 200M
[ $MODO = msdm ] && { python3 -c "import struct,sys; k=b'VK7JG-NPHTM-C97JM-9MPGT-3V66T'; open('msdm.bin','wb').write(struct.pack('<IIIII',1,0,1,0,len(k))+k)"; MAIS="-acpitable sig=MSDM,rev=3,oem_id=PATCHD,oem_table_id=TESTE,oem_rev=1,asl_compiler_id=TEST,asl_compiler_rev=1,data=msdm.bin"; }
liga $SER 041200; T0=$SECONDS; V=
for i in $(seq 130); do sleep 20; [ $((i%6)) = 0 ] && foto certa$((i/3)); E=$(etapa); [ "$E" != "$V" ] && { echo "FATO $(((SECONDS-T0)/60)) min: a ficha está em $E"; foto muda-${E// /-}; V=$E; F=$i; }; [ "${V%% *}" = instalada ] && [ $((i-F)) -ge 45 ] && break; done
sql "select 'FATO evento: ' || at || ' ' || kind || ' | ' || by || ' | ' || detail from provision_events order by id"; sql "select 'FATO máquina: ' || id from machines"; sql "select 'FATO token: ' || uses || ' de ' || max_uses from enrollment_tokens"
foto antes-de-entrar 1000
SN=$(tr -d '\r' < $PASTA/patchd/LEIA-ME.txt | sed -n 's/^Senha: //p'); mon "sendkey spc"; sleep 8; for c in $(grep -o . <<<"$SN"); do case $c in [A-Z]) k=shift-${c,,};; -) k=minus;; *) k=$c;; esac; mon "sendkey $k"; sleep 0.2; done; sleep 1; mon "sendkey ret"; sleep 60; foto dentro1 1000; sleep 90; foto dentro2 1000
echo "FATO depois de entrar: $(etapa)"; sql "select 'FATO máquina: ' || id from machines"; sql "select 'FATO inventário: ' || (document->'os')::text from inventories" 2>&1 | head -3
mon "system_powerdown"; for _ in $(seq 40); do kill -0 $(cat pid) 2>/dev/null || break; sleep 3; done; kill $(cat pid) 2>/dev/null; sleep 2; le patchd/instalacao.txt; le ${PASTA#/tmp/k/}/patchd/instalacao.txt
sudo modprobe nbd max_part=8; sudo qemu-nbd -c /dev/nbd0 d.qcow2; sleep 3; mkdir -p alvo; sudo mount -t ntfs-3g -o ro,remove_hiberfile /dev/nbd0p3 alvo || sudo mount -t ntfs-3g -o ro /dev/nbd0p3 alvo
sudo ls -la alvo/Windows/Setup/Scripts "alvo/Program Files/patchd" alvo/ProgramData/patchd alvo/ProgramData/patchd/logs 2>&1 | sed 's/^/sobrou: /'; sudo cat alvo/Windows/Setup/Scripts/SetupComplete.cmd | sed 's/^/setupcomplete: /'
sudo cat alvo/ProgramData/patchd/logs/*.log 2>/dev/null | tr -d '\0\r' | tail -15 | cut -c1-250 | sed 's/^/log: /'
sudo find alvo/Windows/Panther alvo/Windows/System32/Sysprep -iname '*unattend*' 2>/dev/null | while read f; do echo "FATO $f: senha $(sudo grep -ac "$SN" "$f"), apagada $(sudo grep -ac SENSITIVE "$f")"; done; echo "FATO arquivos com o token: $(sudo grep -rlaE 'patchd_enr_[A-Za-z0-9_-]{20}' alvo/Windows/Setup alvo/Windows/Panther alvo/Windows/Temp alvo/ProgramData/patchd 2>/dev/null | head)"
sudo find alvo -xdev -path alvo/Windows/WinSxS -prune -o -type f -size -30M \( -iname '*.xml' -o -iname '*.log' -o -iname '*.txt' -o -iname '*.cmd' -o -iname '*.etl' -o -iname '*.dat' -o -iname '*.ini' -o -iname '*.json' \) -print0 2>/dev/null | sudo xargs -0 grep -laF "$SN" 2>/dev/null | sed 's/^/FATO senha em claro em: /'
mtype -i usb.img ::/patchd/diario.txt | tr -d "\r" | sed "s/^/FATO diario: /"; for f in alvo/Windows/Panther/setupact.log alvo/Windows/Panther/UnattendGC/setupact.log; do echo "FATO $f"; sudo cat $f | tr -d "\0\r" | grep -ai "unattend\|answer file\|ComputerName" | cut -c1-260 | head -70 | sed "s/^/resposta: /"; done
sudo umount alvo; sudo qemu-nbd -d /dev/nbd0 >/dev/null; grep "level=ERROR" $D/srv.log | cut -c1-300 | head -5
sudo sh -c 'true'; [ "$2" = varios ] && { echo "##### de novo, com o pen drive no lugar"; liga $SER 041200 0; for i in 1 2 3 4; do sleep 40; foto denovo$i 900; done; kill $(cat pid); }
exit 0
