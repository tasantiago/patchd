#!/bin/bash
# bios.sh: o computador ligado no modo antigo (BIOS): a conferência para? E, sem ela, o instalador apagaria o disco antes de reclamar?
MODO=kms; CONTA=suporte; . sonda/prov/comum.sh; kit apagar; wait $ISO; cat /tmp/iso.txt; cd /mnt/vm
antigo() { # antigo <nome>: um disco com um sistema de arquivos e um arquivo dentro
  rm -f d.raw; truncate -s 64G d.raw; printf 'label: dos\nstart=2048, type=7, bootable\n' | sfdisk -q d.raw; L=$(sudo losetup -fP --show d.raw); sudo mkfs.ntfs -Q -q ${L}p1; mkdir -p velho; sudo mount -t ntfs-3g ${L}p1 velho; echo importante | sudo tee velho/arquivo.txt >/dev/null; sudo umount velho; sudo losetup -d $L
  rm -rf tpm; mkdir -p tpm; swtpm socket --tpm2 --tpmstate dir=/mnt/vm/tpm --ctrl type=unixio,path=/mnt/vm/tpm.sock -d; sleep 1
  qemu-system-x86_64 -enable-kvm -cpu host -m 8192 -smp 4 -machine q35,smbios-entry-point-type=32 -chardev socket,id=t,path=tpm.sock -tpmdev emulator,id=t0,chardev=t -device tpm-crb,tpmdev=t0 \
    -smbios type=1,manufacturer=Fabricante,product=Modelo1,serial=ABC1200,uuid=3f2504e0-4f89-41d3-9a0c-0305e82c3301 -smbios type=3,asset=041200 \
    -drive file=d.raw,format=raw,if=none,id=d,cache=unsafe,discard=unmap -device ide-hd,drive=d,bus=ide.0,bootindex=2 \
    -drive file=win.iso,if=none,id=c,media=cdrom,readonly=on -device ide-cd,drive=c,bus=ide.1,bootindex=1 \
    -device qemu-xhci -device usb-tablet -drive file=usb.img,if=none,id=u,format=raw -device usb-storage,drive=u,removable=on \
    -netdev user,id=n -device e1000e,netdev=n -vga std -display none -monitor unix:mon,server,nowait -daemonize -pidfile pid || { echo "FATO nao ligou"; return 1; }
  for _ in $(seq 25); do mon "sendkey ret"; sleep 1; done; foto $1-partida
  for i in 1 2 3 4 5 6 7 8; do sleep 25; [ $((i%2)) = 0 ] && foto $1$i 900; done; mon "sendkey shift-f10"; sleep 5; foto $1-fim 900; kill $(cat pid); sleep 3
  L=$(sudo losetup -fP --show d.raw); sudo sfdisk -d $L 2>&1 | sed "s/^/FATO $1 disco: /"; sudo mount -t ntfs-3g -o ro ${L}p1 velho 2>/dev/null && echo "FATO $1: o arquivo antigo: $(sudo cat velho/arquivo.txt 2>&1)"; sudo umount velho 2>/dev/null; sudo losetup -d $L; }
pendrive /tmp/k 200M >/dev/null; antigo com
sed -i 's/set MODO=bios/set MODO=/' /tmp/k/patchd/confere.cmd; grep -a MODO /tmp/k/patchd/confere.cmd; pendrive /tmp/k 200M >/dev/null; antigo sem
exit 0
