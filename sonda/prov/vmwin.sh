#!/bin/bash
# vmwin.sh: funções para instalar o Windows numa máquina virtual, com o pen drive do patchd ligado. Usa /mnt/vm.
ISO_PRO="https://software-static.download.prss.microsoft.com/dbazure/888969d5-f34g-4e03-ac9d-1f9786c66749/26200.6584.250915-1905.25h2_ge_release_svc_refresh_CLIENT_CONSUMER_x64FRE_en-us.iso"
prepara() {
  sudo chmod 666 /dev/kvm; sudo apt-get update -qq; sudo apt-get install -y -qq qemu-system-x86 qemu-utils ovmf swtpm aria2 unzip mtools socat ntfs-3g netpbm libjpeg-turbo-progs dosfstools >/dev/null 2>&1
  sudo apparmor_parser -R /etc/apparmor.d/usr.bin.swtpm 2>/dev/null; sudo mkdir -p /mnt/vm; sudo chown $USER /mnt/vm; df -h / /mnt | sed 's/^/FATO disco /'; cd /mnt/vm
}
baixa_iso() { [ -f win.iso ] || { time aria2c -q -x 8 -s 8 -k 8M -o win.iso "$1" || curl -fsSL --retry 5 -o win.iso "$1"; }; ls -la win.iso | sed 's/^/FATO iso /'; }
pendrive() { rm -f usb.img; truncate -s ${2:-600M} usb.img; mkfs.vfat -F 32 -n PATCHD usb.img >/dev/null; (cd "$1" && mcopy -i /mnt/vm/usb.img -s -Q ./* ::/); mdir -i usb.img -/ :: | head -30; }
mon() { echo "$1" | socat - unix-connect:/mnt/vm/mon >/dev/null 2>&1; }
foto() { mon "screendump /mnt/vm/f.ppm"; sleep 1; echo "FOTO $1 $(pnmscale -xsize ${2:-640} f.ppm 2>/dev/null | pnmtojpeg -quality 45 | base64 -w 0)"; }
CD="-drive file=win.iso,if=none,id=c,media=cdrom,readonly=on -device ide-cd,drive=c,bus=ide.1,bootindex=1"; USBOOT=
liga() { # liga <série> <tombo> <disco novo? 1/0>
  [ "${3:-1}" = 1 ] && { rm -f d.qcow2; qemu-img create -q -f qcow2 d.qcow2 64G; cp /usr/share/OVMF/OVMF_VARS_4M.ms.fd vars.fd; }
  rm -rf tpm; mkdir -p tpm; swtpm socket --tpm2 --tpmstate dir=/mnt/vm/tpm --ctrl type=unixio,path=/mnt/vm/tpm.sock -d; sleep 1
  qemu-system-x86_64 -enable-kvm -cpu host -m 8192 -smp 4 -machine q35,smm=on -global driver=cfi.pflash01,property=secure,value=on \
    -drive if=pflash,format=raw,readonly=on,file=/usr/share/OVMF/OVMF_CODE_4M.ms.fd -drive if=pflash,format=raw,file=vars.fd \
    -chardev socket,id=t,path=tpm.sock -tpmdev emulator,id=t0,chardev=t -device tpm-crb,tpmdev=t0 \
    -smbios type=1,manufacturer=Fabricante,product=Modelo1,serial="$1",uuid=3f2504e0-4f89-41d3-9a0c-0305e82c3301 -smbios type=3,asset="$2" \
    -drive file=d.qcow2,if=none,id=d,cache=unsafe,discard=unmap -device ${DISCO:-ide-hd,drive=d,bus=ide.0,bootindex=2} $MAIS \
    $CD \
    -device qemu-xhci -device usb-tablet -drive file=usb.img,if=none,id=u,format=raw -device usb-storage,drive=u,removable=on$USBOOT \
    -netdev user,id=n -device e1000e,netdev=n -vga std -display none -monitor unix:mon,server,nowait -daemonize -pidfile pid || { echo "FATO nao ligou"; return 1; }
  [ -z "$USBOOT" ] && for _ in $(seq 50); do mon "sendkey ret"; sleep 0.7; done; foto partida
}
espera() { # espera <minutos> <arquivo no pen drive que diz que acabou>: uma foto a cada 2 minutos
  local t0=$SECONDS n=0
  while [ $((SECONDS-t0)) -lt $(($1*60)) ]; do sleep 20; n=$((n+1)); [ $((n%6)) = 0 ] && foto "$(((SECONDS-t0)/60))min"; kill -0 $(cat pid) 2>/dev/null || { echo "FATO desligou aos $(((SECONDS-t0)/60)) min"; return 0; }; done
  foto fim 900; echo "FATO passou do tempo"; kill $(cat pid); sleep 3; return 1
}
le() { mtype -i usb.img "::/$1" 2>/dev/null | tr -d '\r' | sed "s|^|$1: |"; }
