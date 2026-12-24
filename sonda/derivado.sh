#!/bin/bash
# derivado.sh <nome>: um derivado do Debian ou do Ubuntu, da imagem oficial ou do próprio ISO: quem ele diz ser, de onde vêm os pacotes e o que o agente vê.
set -u; alvo=$1; R=$PWD
CGO_ENABLED=0 go build -o /tmp/agente ./cmd/agent && CGO_ENABLED=0 go build -o /tmp/avalia ./sonda/avalia && CGO_ENABLED=0 go build -o /tmp/ofertas ./sonda/ofertas || exit 1
sudo apt-get update -qq; sudo apt-get install -y -qq systemd-container squashfs-tools jq >/dev/null 2>&1
G=/mnt; [ "$(df --output=avail -k /mnt | tail -1)" -gt "$(df --output=avail -k / | tail -1)" ] || G=/var/tmp; sudo mkdir -p $G/d && sudo chown $USER $G/d && cd $G/d || exit 1; df -h . | tail -1
acha() { echo "$1$(curl -fsSL -m 60 "$1" | grep -oE "$2" | sort -Vu | tail -1)"; }
docker_() { for i in "$@"; do docker pull -q "$i" 2>/dev/null && { echo "FATO imagem $i"; mkdir r; docker export "$(docker create "$i" /bin/true)" | sudo tar -x -C r; return; }; done; echo "FATO nenhuma imagem: $*"; exit 1; }
iso() {
  echo "FATO imagem $1"; curl -fsSL --retry 3 -o x.iso "$1" || { echo "FATO imagem NAO BAIXOU"; exit 1; }
  mkdir -p iso r u w; sudo mount -o loop,ro x.iso iso; find iso -size +100M | head; local l=
  for s in $(find iso -name 'filesystem.squashfs' -o -name linuxfs -o -name 'tuxedo.amd64' | head -1); do mkdir -p s0; sudo mount -t squashfs -o loop,ro "$s" s0; l=$PWD/s0; done
  [ -n "$l" ] || for s in $(find iso -name '*.squashfs' ! -name '*live*' ! -name '*.??.squashfs' ! -name '*secureboot*' ! -name '*enhanced*' | awk '{print length, $0}' | sort -n | cut -d' ' -f2-); do n=s$(basename "$s" .squashfs); mkdir -p "$n"; sudo mount -t squashfs -o loop,ro "$s" "$n"; l=$PWD/$n${l:+:$l}; echo "camada $s"; done
  sudo mount -t overlay -o "lowerdir=$l,upperdir=$PWD/u,workdir=$PWD/w" overlay r
}
case $alvo in
mint) b=https://mirrors.edge.kernel.org/linuxmint/stable/; v=$(curl -fsSL $b | grep -oE 'href="[0-9.]+/' | grep -oE '[0-9.]+' | sort -V | tail -1); iso "$(acha $b$v/ 'linuxmint-[0-9.]+-cinnamon-64bit\.iso')" ;;
lmde) docker_ linuxmintd/lmde7-amd64 linuxmintd/lmde6-amd64 ;;
kali) docker_ kalilinux/kali-rolling ;;
debian) docker_ debian:13 ;;
parrot) docker_ parrotsec/core parrotsec/security ;;
devuan) docker_ devuan/devuan:latest devuan/devuan:excalibur ;;
elementary) docker_ ghcr.io/elementary/docker:stable elementary/docker:stable ;;
neon) docker_ invent-registry.kde.org/neon/docker-images/plasma:user kdeneon/plasma:user ;;
deepin) docker_ linuxdeepin/deepin:latest linuxdeepin/deepin:25 linuxdeepin/deepin:beige || true; [ -d r ] || iso "$(acha https://cdimage.deepin.com/releases/25/ 'deepin-desktop-community-25[^"<>]*amd64\.iso')" ;;
zorin) b=https://mirrors.edge.kernel.org/zorinos-isos/; v=$(curl -fsSL $b | grep -oE 'href="[0-9]+/' | grep -oE '[0-9]+' | sort -n | tail -1); iso "$(acha $b$v/ 'Zorin-OS-[0-9.]+-Core-64-bit[^"<>]*\.iso')" ;;
pop) for v in 26.04 24.04; do u=$(curl -fsSL "https://api.pop-os.org/builds/$v/generic?arch=amd64" | jq -r '.url // empty'); [ -n "$u" ] && break; done; iso "$u" ;;
tuxedo) iso "$(acha https://os.tuxedocomputers.com/ 'TUXEDO-OS[^"<>]*\.iso')" ;;
mx) iso "https://downloads.sourceforge.net/project/mx-linux/Final/Xfce/$(curl -fsSL https://sourceforge.net/projects/mx-linux/files/Final/Xfce/ | grep -oE 'MX-[0-9.]+_Xfce_x64\.iso' | sort -Vu | tail -1)" ;;
lite) v=$(curl -fsSL https://sourceforge.net/projects/linux-lite/files/ | grep -oE 'files/[0-9]+\.[0-9]+/' | grep -oE '[0-9]+\.[0-9]+' | sort -Vu | tail -1); iso "https://downloads.sourceforge.net/project/linux-lite/$v/linux-lite-$v-64bit.iso" ;;
raspios) curl -fsSL -o x.img.xz https://downloads.raspberrypi.com/raspios_arm64_latest && xz -d x.img.xz; echo "FATO imagem raspios_arm64_latest"; mkdir r; sudo losetup -fP x.img; sudo mount "$(losetup -j x.img -O NAME -n)p2" r ;;
esac
df -h . | tail -1; sudo cp /tmp/agente /tmp/avalia /tmp/ofertas r/usr/local/bin/ || exit 1
cat > dentro.sh <<'X'
export DEBIAN_FRONTEND=noninteractive LC_ALL=C.UTF-8
echo "##### quem é"; cat /etc/os-release; for f in /etc/upstream-release/lsb-release /etc/lsb-release /etc/debian_version /etc/mx-version /etc/os-version; do [ -f $f ] && { echo "-- $f"; cat $f; }; done
echo "##### o init"; ls -l /sbin/init 2>&1; dpkg -l systemd systemd-sysv sysvinit-core runit 2>/dev/null | grep '^ii' | cut -c1-80; ls /etc/ostree /ostree /etc/abroot 2>/dev/null | head -5
echo "##### de onde vêm os pacotes"; grep -rhvE '^\s*(#|$)' /etc/apt/sources.list /etc/apt/sources.list.d/ 2>/dev/null | cut -c1-220; apt-get update 2>&1 | tail -4
apt-cache policy | grep -E '^ +release' | sed 's/^ *//' | sort -u | cut -c1-200
echo "##### o que falta"; apt-get -s dist-upgrade 2>/dev/null | grep '^Inst' > /tmp/p; echo "FATO $(wc -l < /tmp/p) pendentes"; sed -E 's/^Inst \S+ (\[[^]]*\] )?\(\S+ (.*) \[[^]]*\]\).*/\2/' /tmp/p | tr ',' '\n' | sed 's/^ *//' | sort | uniq -c | sort -rn | head -12; grep '^Remv' -c <(apt-get -s dist-upgrade 2>/dev/null)
echo "##### a área de trabalho"; ls /usr/share/wayland-sessions /usr/share/xsessions 2>/dev/null; for c in zenity notify-send snap flatpak gst-launch-1.0 kdialog; do command -v $c; done; ls /usr/share/distro-info 2>/dev/null; grep -rh "^Name=\|^DesktopNames=" /usr/share/wayland-sessions /usr/share/xsessions 2>/dev/null | head
echo "##### o agente"; agente -inventory > /tmp/i.json 2>/tmp/i.err; echo "FATO inventário saiu $?: $(grep -c '"source"' /tmp/i.json) programas"; grep -A12 '"os"' /tmp/i.json | head -14; grep -v "de container" /tmp/i.err | head -3
agente -state 2>&1 | grep -A14 '"linux"' | head -20; for f in /usr/share/distro-info/*.csv; do case $f in */ubuntu.csv|*/debian.csv|*/elxr.csv) ;; *) echo "-- $f"; head -1 $f; tail -2 $f ;; esac; done; avalia 2>&1 | grep -v "^  [a-z]" | head -4
echo "##### programas"; ofertas
X
sudo cp dentro.sh r/usr/local/bin/dentro.sh; sudo systemd-nspawn -q -D r --resolv-conf=replace-host --timezone=off /bin/bash /usr/local/bin/dentro.sh 2>&1 | cut -c1-600
