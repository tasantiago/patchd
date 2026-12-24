#!/bin/bash
# vmiso.sh <derivado> <prova>: o derivado do ISO dele, posto num disco e ligado numa máquina virtual, com o núcleo, a tela de entrada e a área de trabalho dele.
set -u; R=$PWD; alvo=$1; prova=$2
sudo chmod 666 /dev/kvm; sudo apt-get update -qq; sudo apt-get install -y -qq qemu-system-x86 qemu-utils socat netpbm libjpeg-turbo-progs >/dev/null 2>&1
CGO_ENABLED=0 go build -o /tmp/facil ./sonda/facil || exit 1
sed '/^cat > dentro.sh/,$d' sonda/derivado.sh > /tmp/abre.sh; . /tmp/abre.sh "$1"; C=$PWD
mkdir -p /tmp/vm; ssh-keygen -q -t ed25519 -N '' -f /tmp/vm/k
sudo rm -f r/etc/resolv.conf; sudo cp -L /etc/resolv.conf r/etc/resolv.conf
cat > prepara.sh <<X
export DEBIAN_FRONTEND=noninteractive LC_ALL=C.UTF-8
apt-get update -qq 2>&1 | tail -2; apt-get install -y -qq openssh-server initramfs-tools python3-gi gir1.2-gtk-3.0 > /tmp/p.log 2>&1; echo "FATO preparo \$?"; tail -2 /tmp/p.log
useradd -m -s /bin/bash -c "Ana Souza" ana; echo 'ana ALL=(ALL) NOPASSWD:ALL' > /etc/sudoers.d/ana; chmod 440 /etc/sudoers.d/ana
install -d -m 700 -o ana -g ana /home/ana/.ssh /home/ana/.config; echo '$(cat /tmp/vm/k.pub)' > /home/ana/.ssh/authorized_keys; chown ana:ana /home/ana/.ssh/authorized_keys; chmod 600 /home/ana/.ssh/authorized_keys
echo yes > /home/ana/.config/gnome-initial-setup-done; chown ana:ana /home/ana/.config/gnome-initial-setup-done
echo pc-42 > /etc/hostname; echo '127.0.1.1 pc-42' >> /etc/hosts; echo '/dev/vda / ext4 defaults 0 1' > /etc/fstab; : > /etc/machine-id
systemctl enable ssh ssh.socket 2>/dev/null; ssh-keygen -A >/dev/null; for u in casper casper-md5check ubiquity; do ln -sf /dev/null /etc/systemd/system/\$u.service; done
[ -d /etc/lightdm ] && { mkdir -p /etc/lightdm/lightdm.conf.d; printf '[Seat:*]\nautologin-user=ana\nautologin-user-timeout=0\n' > /etc/lightdm/lightdm.conf.d/90-ana.conf; }
[ -d /etc/gdm3 ] && printf '[daemon]\nAutomaticLoginEnable=true\nAutomaticLogin=ana\n' > /etc/gdm3/custom.conf
ls /etc/lightdm /etc/gdm3 2>/dev/null | tr '\n' ' '; ls /usr/share/xsessions /usr/share/wayland-sessions; cat /etc/lightdm/lightdm.conf.d/*.conf /usr/share/lightdm/lightdm.conf.d/*.conf 2>/dev/null | grep -v '^#' | head -20
for k in /lib/modules/*; do update-initramfs -c -k \${k##*/} 2>&1 | tail -1; done; ls -la /boot
X
sudo cp prepara.sh r/usr/local/bin/prepara.sh; sudo systemd-nspawn -q -D r --resolv-conf=off --timezone=off /bin/bash /usr/local/bin/prepara.sh 2>&1 | cut -c1-300
sudo ln -sf ../run/systemd/resolve/stub-resolv.conf r/etc/resolv.conf
truncate -s 28G d.raw; mkfs.ext4 -q -F d.raw; mkdir -p m; sudo mount -o loop d.raw m; time sudo cp -a r/. m/; K=$(sudo ls m/boot | grep '^vmlinuz-' | sort -V | tail -1); [ -n "$K" ] || { KV=$(ls m/lib/modules | tail -1); sudo cp iso/casper/vmlinuz* m/boot/vmlinuz-$KV; K=vmlinuz-$KV; }
sudo cp m/boot/$K /tmp/vm/vmlinuz; sudo cp m/boot/initrd.img-${K#vmlinuz-} /tmp/vm/initrd || { echo "FATO sem initrd"; exit 1; }; sudo chown $USER /tmp/vm/*; sudo umount m; df -h . | tail -1; ls -la /tmp/vm
cd /tmp/vm || exit 1
v() { ssh -q -o StrictHostKeyChecking=no -o UserKnownHostsFile=/dev/null -o ConnectTimeout=5 -i k -p 2222 ana@127.0.0.1 "$@"; }
pega() { scp -q -o StrictHostKeyChecking=no -o UserKnownHostsFile=/dev/null -i k -P 2222 "$1" "ana@127.0.0.1:$2"; }
liga() {
  qemu-system-x86_64 -enable-kvm -cpu host -m 8192 -smp 4 -vga virtio -monitor unix:mon,server,nowait -drive file=$C/d.raw,if=virtio,format=raw,cache=unsafe -kernel vmlinuz -initrd initrd -append "root=/dev/vda rw console=ttyS0 console=tty0" \
    -netdev user,id=n,hostfwd=tcp::2222-:22 -device virtio-net,netdev=n -audiodev none,id=a -device intel-hda -device hda-duplex,audiodev=a -display none -serial file:serial.log -daemonize -pidfile pid
  for _ in $(seq 120); do v true && { echo "FATO ligou em ${SECONDS}s"; return 0; }; sleep 2; done
  echo "FATO NAO LIGOU"; tail -40 serial.log; mkdir -p /tmp/fotos; echo "screendump /tmp/fotos/0.ppm" | socat - unix-connect:mon >/dev/null 2>&1; sleep 1; pnmtojpeg -quality 55 <(pnmscale -xsize 960 /tmp/fotos/0.ppm) | base64 -w 3000 | sed 's/^/FOTO 0-nao-ligou /'; return 1
}
liga || exit 1
. "$R/sonda/vm/$prova.sh"
