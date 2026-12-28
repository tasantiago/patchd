#!/bin/bash
# linux.sh <familia>: a ficha, o pen drive que o painel gera, a máquina errada, a certa, e a ficha que percebe a volta.
F=$1; . sonda/prov/vmwin.sh; prepara; sudo apt-get install -y -qq xorriso >/dev/null 2>&1; cd $GITHUB_WORKSPACE
acha() { curl -fsSL "$1" | grep -oE "$2" | sort -V | tail -1; }
case $F in
  ubuntu) KIND=ubuntu; U=https://releases.ubuntu.com/24.04/; I=$U$(acha $U 'ubuntu-24\.04[0-9.]*-live-server-amd64\.iso');;
  ubuntu26) KIND=ubuntu; U=https://releases.ubuntu.com/26.04/; I=$U$(acha $U 'ubuntu-26\.04[0-9.]*-live-server-amd64\.iso');;
  fedora) KIND=kickstart; for v in 45 44 43; do U=https://dl.fedoraproject.org/pub/fedora/linux/releases/$v/Everything/x86_64/iso/; n=$(acha $U "Fedora-Everything-netinst-x86_64-$v[0-9.-]*\.iso"); [ -n "$n" ] && break; done; I=$U$n;;
  rocky) KIND=kickstart; I=https://download.rockylinux.org/pub/rocky/10/isos/x86_64/Rocky-10-latest-x86_64-boot.iso; ED=server-product-environment;;
  alma) KIND=kickstart; I=https://repo.almalinux.org/almalinux/10/isos/x86_64/AlmaLinux-10-latest-x86_64-boot.iso; ED=server-product-environment;;
  debian) KIND=debian; U=https://cdimage.debian.org/debian-cd/current/amd64/iso-cd/; I=$U$(acha $U 'debian-[0-9.]*-amd64-netinst\.iso');;
esac
echo "FATO iso: $I"; (cd /mnt/vm; rm -f win.iso; aria2c -q -x 8 -s 8 -o win.iso "$I" || curl -fsSL --retry 3 -o win.iso "$I"; ls -la win.iso) & ISO=$!
. sonda/prov/servidor.sh
envia /painel/imagens -d "nome=Linux $F" -d sistema=linux -d instalador=$KIND -d "edicao=$ED" -d arquitetura=amd64 -d em-uso=sim -d idioma=pt-BR -d teclado=0416:00010416 -d conta=suporte
ficha 41200 ABC1200 PC-041200 1
SER=ABC1200; PASTA=/tmp/k
if [ "$2" = varios ]; then # três fichas num pen drive só; a máquina é a do meio
  ficha 41201 ABC1201 PC-041201 1; MEIO=$N; ficha 41202 ABC1202 PC-041202 1; N=$MEIO; SER=ABC1201; PASTA=/tmp/k/patchd/fichas/$N
  pg -o $D/k.zip -w "FATO pen drive de varios: %{http_code} %{size_download} %{content_type}\n" -H "Origin: $P" $P/painel/provisionamento/pendrive -F imagem=1 -F ficha=1 -F ficha=2 -F ficha=3 -F disco=apagar -F quantos=3
else pg -o $D/k.zip -w "FATO pen drive: %{http_code} %{size_download} %{content_type}\n" -H "Origin: $P" $P/painel/provisionamento/$N/pendrive -d disco=apagar -d confirma=41200; fi
mkdir -p /tmp/k; unzip -o -q $D/k.zip -d /tmp/k; ls -laR /tmp/k; for a in user-data ks.cfg preseed.cfg; do [ -f /tmp/k/$a ] && sed 's/\$6\$[^" ]*/HASH/' /tmp/k/$a; done
wait $ISO; cd /mnt/vm
faz_usb() { # o segundo pen drive, com o rótulo; no Debian, a própria mídia em FAT32
  rm -f usb.img
  if [ $KIND = debian ]; then
    mkdir -p x; xorriso -osirrox on -indev win.iso -extract / x >/dev/null 2>&1; chmod -R u+w x; find x -type l -delete; cp -r /tmp/k/* x/; truncate -s 3G usb.img; mkfs.vfat -F 32 -n DEBIAN usb.img >/dev/null; (cd x && mcopy -i /mnt/vm/usb.img -s -Q -o ./* ./.disk ::/)
  else truncate -s 200M usb.img; mkfs.vfat -F 32 -n $([ $KIND = ubuntu ] && echo CIDATA || echo OEMDRV) usb.img >/dev/null; (cd /tmp/k && mcopy -i /mnt/vm/usb.img -s -Q ./* ::/); fi
  mdir -i usb.img :: | head -20
}
ligal() { # ligal <série>
  rm -f d.qcow2; qemu-img create -q -f qcow2 d.qcow2 40G; cp /usr/share/OVMF/OVMF_VARS_4M.ms.fd vars.fd
  CD="-drive file=win.iso,if=none,id=c,media=cdrom,readonly=on -device ide-cd,drive=c,bus=ide.1,bootindex=2"; [ $KIND = debian ] && CD=
  qemu-system-x86_64 -enable-kvm -cpu host -m 6144 -smp 4 -machine q35,smm=on -global driver=cfi.pflash01,property=secure,value=on \
    -drive if=pflash,format=raw,readonly=on,file=/usr/share/OVMF/OVMF_CODE_4M.ms.fd -drive if=pflash,format=raw,file=vars.fd \
    -smbios type=1,manufacturer=Fabricante,product=Modelo1,serial="$1",uuid=3f2504e0-4f89-41d3-9a0c-0305e82c3301 \
    -drive file=d.qcow2,if=none,id=d,cache=unsafe,discard=unmap -device ide-hd,drive=d,bus=ide.0,bootindex=1 $CD \
    -device qemu-xhci -device usb-tablet -drive file=usb.img,if=none,id=u,format=raw -device usb-storage,drive=u,removable=on,bootindex=3 \
    -netdev user,id=n -device e1000e,netdev=n -vga std -display none -monitor unix:mon,server,nowait -serial file:serie.txt -daemonize -pidfile pid || echo "FATO nao ligou"
}
usado() { du -m d.qcow2 | cut -f1; }
sim() { [ $KIND = ubuntu ] && for c in y e s ret; do mon "sendkey $c"; done; }
if [ "$2" = vencida ]; then # a certa, com o prazo passado: para, e não toca no disco
  sed -i 's/-gt [0-9]* \] 2>/-gt 1000000 ] 2>/' /tmp/k/patchd/confere.sh; grep -n "date +%s" /tmp/k/patchd/confere.sh; faz_usb; ligal ABC1200; sleep 90
  for i in 1 2 3 4 5 6 7 8 9 10; do sleep 20; sim; [ $((i%2)) = 0 ] && foto vencida$i 900; done; kill $(cat pid); sleep 2; echo "FATO disco com a autorização vencida: $(usado) MB; a ficha: $(sql "select state, stage from provision_orders")"; exit 0
fi
faz_usb
echo "##### a máquina errada"; ligal OUTRA999; sleep 90; for i in 1 2 3 4 5 6 7 8; do sleep 20; sim; [ $((i%2)) = 0 ] && foto errada$i; done; kill $(cat pid); sleep 2; echo "FATO disco da máquina errada: $(usado) MB; a ficha: $(sql "select state, stage from provision_orders")"
echo "##### a máquina certa"; ligal $SER; T0=$SECONDS; V=; sleep 70
for i in $(seq 110); do sleep 20; [ $(usado) -lt 200 ] && sim; [ $((i%9)) = 0 ] && foto certa$((i/3)); E=$(sql "select state || ' ' || stage from provision_orders where id=$N"); [ "$E" != "$V" ] && { echo "FATO $(((SECONDS-T0)/60)) min: a ficha está em $E, disco $(usado) MB"; V=$E; J=$i; }; [ "${V%% *}" = instalada ] && [ $((i-J)) -ge 9 ] && break; done
foto fim 900
sql "select 'FATO evento: ' || kind || ' | ' || by || ' | ' || detail from provision_events order by id"; sql "select 'FATO máquina: ' || id from machines"; sql "select 'FATO token: ' || uses || ' de ' || max_uses from enrollment_tokens"
pg "$P/painel/provisionamento/$N" | sed 's/<[^>]*>/ /g' | tr -s ' \n' ' ' | cut -c1-5000 | sed 's/^/FATO pagina: /'
# O que ficou no sistema novo: entra pelo console com a conta da ficha.
SN=$(tr -d '\r' < $PASTA/patchd/LEIA-ME.txt | sed -n 's/^Senha: //p')
mon "system_powerdown"; for _ in $(seq 40); do kill -0 $(cat pid) 2>/dev/null || break; sleep 3; done; kill $(cat pid) 2>/dev/null; sleep 2
sudo modprobe nbd max_part=8; sudo qemu-nbd -c /dev/nbd0 d.qcow2; sleep 3; sudo lsblk /dev/nbd0; mkdir -p alvo
for p in $(ls /dev/nbd0p* | sort -r) $(sudo vgchange -ay >/dev/null 2>&1; ls /dev/mapper/*root* /dev/*/root 2>/dev/null); do sudo mount -o ro $p alvo 2>/dev/null || continue; [ -d alvo/root/etc ] && R=alvo/root || R=alvo; if [ -f $R/etc/os-release ]; then
  echo "FATO raiz em $p: $(. $R/etc/os-release; echo $PRETTY_NAME), nome $(cat $R/etc/hostname), $(grep 127.0.1.1 $R/etc/hosts); a senha é a da ficha: $(H=$(sudo sed -n "s/^suporte:\([^:]*\):.*/\1/p" $R/etc/shadow); [ "$(openssl passwd -6 -salt "$(cut -d'$' -f3 <<<"$H")" "$SN")" = "$H" ] && echo sim || echo NAO)"; sudo ls -la $R/usr/lib/patchd-primeira-partida $R/etc/systemd/system/patchd* $R/usr/lib/patchd-instalador $R/var/lib/patchd 2>&1 | sed 's/^/sobrou: /'; sudo grep suporte $R/etc/group | sed 's/^/FATO grupo: /'; readlink $R/etc/localtime; cat $R/etc/vconsole.conf $R/etc/default/keyboard $R/etc/locale.conf $R/etc/default/locale 2>/dev/null
  sudo cat $R/var/log/patchd-instalacao.log | sed 's/^/instalacao: /'; echo "FATO arquivos com o token: $(sudo grep -rlaE 'patchd_enr_' $R/usr/lib $R/etc $R/var/lib/patchd $R/var/log $R/root $R/var/lib/cloud 2>/dev/null | head)"
  echo "FATO arquivos com o resumo da senha fora do shadow: $(sudo grep -rla "$(sed -n 's/.*\(\$6\$[^" ]*\).*/\1/p' $PASTA/user-data $PASTA/ks.cfg $PASTA/preseed.cfg 2>/dev/null | head -1 | cut -c1-40 | sed 's/[$.]/\\&/g')" $R/var/log $R/etc $R/root $R/var/lib/cloud 2>/dev/null | head)"; sudo umount alvo; break; fi; sudo umount alvo; done
sudo qemu-nbd -d /dev/nbd0 >/dev/null; grep "level=ERROR" $D/srv.log | cut -c1-300 | head -5; exit 0
