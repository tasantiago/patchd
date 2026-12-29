#!/bin/bash
# vm.sh <alvo>: uma máquina virtual de verdade (KVM), com o núcleo e o systemd da distribuição: programa que cai, falta de memória, corte de energia.
alvo=$1; R=$PWD
sudo chmod 666 /dev/kvm; sudo apt-get update -qq; sudo apt-get install -y -qq qemu-system-x86 qemu-utils genisoimage socat netpbm >/dev/null 2>&1
CGO_ENABLED=0 go build -o /tmp/facil ./sonda/facil && CGO_ENABLED=0 go build -o /tmp/mao ./sonda/mao && CGO_ENABLED=0 go build -o /tmp/ag ./cmd/agent || exit 1
mkdir -p /tmp/vm && cd /tmp/vm || exit 1
acha() { echo "$1$(curl -fsSL "$1" | grep -oE "$2" | sort -u | tail -1)"; }
[ "$2" = parar -o "$2" = ordem ] && { sudo apt-get install -y -qq ovmf >/dev/null 2>&1; cp /usr/share/OVMF/OVMF_VARS_4M.fd /tmp/vm/vars.fd; FW="-machine q35 -drive if=pflash,format=raw,readonly=on,file=/usr/share/OVMF/OVMF_CODE_4M.fd -drive if=pflash,format=raw,file=/tmp/vm/vars.fd"; }
case $2 in mesa|gnomex11) RAM=6144; CPU=4 ;; esac
case $alvo in
ubuntu22) url=https://cloud-images.ubuntu.com/jammy/current/jammy-server-cloudimg-amd64.img ;;
ubuntu24) url=https://cloud-images.ubuntu.com/noble/current/noble-server-cloudimg-amd64.img ;;
ubuntu26) url=https://cloud-images.ubuntu.com/resolute/current/resolute-server-cloudimg-amd64.img ;;
debian12) url=https://cloud.debian.org/images/cloud/bookworm/latest/debian-12-generic-amd64.qcow2 ;;
debian13) url=https://cloud.debian.org/images/cloud/trixie/latest/debian-13-generic-amd64.qcow2 ;;
fedora4*) n=${alvo#fedora}; url=$(acha https://dl.fedoraproject.org/pub/fedora/linux/releases/$n/Cloud/x86_64/images/ "Fedora-Cloud-Base-Generic-$n[^\"<>]*x86_64\\.qcow2") ;;
rocky8) url=https://dl.rockylinux.org/pub/rocky/8/images/x86_64/Rocky-8-GenericCloud-Base.latest.x86_64.qcow2 ;;
rocky9) url=https://dl.rockylinux.org/pub/rocky/9/images/x86_64/Rocky-9-GenericCloud-Base.latest.x86_64.qcow2 ;;
rocky10) url=https://dl.rockylinux.org/pub/rocky/10/images/x86_64/Rocky-10-GenericCloud-Base.latest.x86_64.qcow2 ;;
leap156) url=https://download.opensuse.org/distribution/leap/15.6/appliances/openSUSE-Leap-15.6-Minimal-VM.x86_64-Cloud.qcow2 ;;
tumble) url=https://download.opensuse.org/tumbleweed/appliances/openSUSE-Tumbleweed-Minimal-VM.x86_64-Cloud.qcow2 ;;
leap160) for b in https://download.opensuse.org/distribution/leap/16.0/appliances/ https://ftp.gwdg.de/pub/opensuse/distribution/leap/16.0/appliances/ https://ftp.fau.de/opensuse/distribution/leap/16.0/appliances/ https://mirrors.kernel.org/opensuse/distribution/leap/16.0/appliances/; do curl -fsSL "$b" | grep -oE "[A-Za-z0-9._-]*\.qcow2" | sort -u > /tmp/lista; echo "FATO $b $(tr '\n' ' ' < /tmp/lista | cut -c1-600)"; n=$(grep -E "Minimal-VM.*Cloud.*\.qcow2$" /tmp/lista | grep -E "x86_64" | tail -1); [ -n "$n" ] && { url=$b$n; break; }; done ;;
esac
echo "FATO imagem $url"; curl -fsSL --retry 3 -o base.img "$url" || { echo "FATO imagem NAO BAIXOU"; exit 1; }
qemu-img create -q -f qcow2 -b base.img -F qcow2 d.qcow2 20G
ssh-keygen -q -t ed25519 -N '' -f k
printf '#cloud-config\nusers:\n  - name: ana\n    gecos: Ana Souza\n    shell: /bin/bash\n    sudo: "ALL=(ALL) NOPASSWD:ALL"\n    ssh_authorized_keys: ["%s"]\nssh_pwauth: false\n' "$(cat k.pub)" > user-data
printf 'instance-id: patchd-1\nlocal-hostname: pc-42\n' > meta-data
genisoimage -quiet -output seed.iso -volid cidata -joliet -rock user-data meta-data
v() { ssh -q -o StrictHostKeyChecking=no -o UserKnownHostsFile=/dev/null -o ConnectTimeout=5 -i k -p 2222 ana@127.0.0.1 "$@"; }
pega() { scp -q -o StrictHostKeyChecking=no -o UserKnownHostsFile=/dev/null -i k -P 2222 "$1" "ana@127.0.0.1:$2"; }
liga() {
  qemu-system-x86_64 $FW -enable-kvm -cpu host -m ${RAM:-2048} -smp ${CPU:-2} -vga virtio -monitor unix:mon,server,nowait -drive file=d.qcow2,if=virtio -cdrom seed.iso -netdev user,id=n,hostfwd=tcp::2222-:22 -device virtio-net,netdev=n -display none -serial file:serial.log -daemonize -pidfile pid
  for _ in $(seq 100); do v true && { echo "FATO ligou em ${SECONDS}s"; return 0; }; sleep 2; done
  echo "FATO NAO LIGOU"; tail -30 serial.log; return 1
}
foto() { mkdir -p /tmp/fotos; echo "screendump /tmp/fotos/$1.ppm" | socat - unix-connect:mon >/dev/null 2>&1; sleep 1; pnmtojpeg -quality 80 /tmp/fotos/$1.ppm > /tmp/fotos/$1.jpg 2>/dev/null; rm -f /tmp/fotos/$1.ppm; echo "FATO foto $1 $(stat -c %s /tmp/fotos/$1.jpg)"; echo "FOTO $1 $(base64 -w 0 /tmp/fotos/$1.jpg)"; }
corta() { kill -9 "$(cat pid)"; sleep 2; echo "FATO energia cortada"; }
liga || exit 1
pega /tmp/facil /tmp/facil; v 'sudo install -m 755 /tmp/facil /usr/local/bin/facil'
. "$R/sonda/vm/${2:-quedas}.sh"
