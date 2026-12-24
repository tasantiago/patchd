#!/bin/bash
# Sonda temporária (LIN2): o que o serviço do agente alcança na sessão gráfica, de dentro das proteções da unidade. Sai antes da PR.
exec 2>&1
uname -r; ls -l /dev/dri /dev/tty7 /dev/fb0; lsmod | grep -iE "drm|vkms|hyperv_fb" | head; sudo modprobe vkms && ls /dev/dri
export DEBIAN_FRONTEND=noninteractive
sudo apt-get update -qq >/dev/null; time sudo apt-get install -y -qq --no-install-recommends lightdm xfce4-session xfwm4 xfce4-panel xfdesktop4 xserver-xorg-core xserver-xorg-video-dummy xserver-xorg-input-libinput x11-xserver-utils x11-apps x11-utils zenity dbus-x11 dbus-user-session imagemagick xdotool >/tmp/apt.log; tail -2 /tmp/apt.log
sudo useradd -m -s /bin/bash ana; echo ana:Teste-123 | sudo chpasswd
sudo mkdir -p /etc/X11/xorg.conf.d /etc/lightdm/lightdm.conf.d
printf 'Section "Device"\n Identifier "d"\n Driver "dummy"\n VideoRam 256000\nEndSection\nSection "Monitor"\n Identifier "m"\n HorizSync 5-1000\n VertRefresh 5-200\nEndSection\nSection "Screen"\n Identifier "s"\n Device "d"\n Monitor "m"\n DefaultDepth 24\n SubSection "Display"\n  Depth 24\n  Modes "1280x800"\n EndSubSection\nEndSection\n' | sudo tee /etc/X11/xorg.conf.d/10-dummy.conf >/dev/null
printf '[Seat:*]\nautologin-user=ana\nautologin-session=xfce\nuser-session=xfce\ngreeter-session=lightdm-gtk-greeter\n' | sudo tee /etc/lightdm/lightdm.conf.d/50.conf >/dev/null
sudo groupadd -f autologin; sudo gpasswd -a ana autologin >/dev/null; sudo systemctl start lightdm; for i in $(seq 20); do loginctl list-sessions --no-legend | grep -q "ana.*seat0" && break; sleep 2; done; sleep 6
loginctl list-sessions; for s in $(loginctl list-sessions --no-legend | awk '$3=="ana"{print $1}'); do cat /run/systemd/sessions/$s; done; ls -la /tmp/.X11-unix; ss -xl | grep X11; ps -u ana -o pid,cmd | head -20
sudo systemctl status lightdm --no-pager | tail -5; sudo tail -5 /var/log/lightdm/lightdm.log /var/log/Xorg.0.log
export CGO_ENABLED=0; go build -o /tmp/tela ./sonda/tela || exit 1; sudo cp /tmp/tela /usr/local/bin/tela
prot="-p NoNewPrivileges=yes -p ProtectSystem=full -p ProtectHome=read-only -p PrivateTmp=yes"
RW='-p ReadWritePaths=-/usr -p ReadWritePaths=-/opt -p ReadWritePaths=-/etc'
xa=/home/ana/.Xauthority
janelas() { sudo -u ana env DISPLAY=:0 XAUTHORITY=$(sudo sh -c 'for p in /proc/[0-9]*; do [ "$(stat -c %U $p)" = ana ] && tr "\0" "\n" < $p/environ 2>/dev/null | sed -n s/^XAUTHORITY=//p; done | head -1') xwininfo -root -tree 2>&1 | grep -iE "patchd|aviso|pergunta|error|unable" | head -5; }
echo "=== recado SEM as proteções"; sudo systemd-run --quiet --wait --pipe --collect /usr/local/bin/tela recado-solto; sleep 1; janelas; sudo pkill zenity
echo "=== recado COM as proteções do serviço"; sudo systemd-run --quiet --wait --pipe --collect $prot $RW /usr/local/bin/tela recado-preso; sleep 1; janelas; sudo pkill zenity
echo "=== o /tmp visto de dentro"; sudo touch -d '40 days ago' /tmp/velho /var/tmp/velho; sudo systemd-run --quiet --wait --pipe --collect $prot $RW sh -c 'ls -la /tmp /var/tmp | head; id -u; touch /home/ana/x; ls -la /run/user/$(id -u ana)/bus; systemd-tmpfiles --clean; echo tmpfiles=$?'; ls -la /tmp/velho /var/tmp/velho
echo "=== tmpfiles por fora"; sudo systemd-run --quiet --wait --pipe --collect $prot $RW systemd-run --quiet --wait --pipe --collect systemd-tmpfiles --clean; echo "saida=$?"; ls -la /tmp/velho /var/tmp/velho
echo "=== o terminal de dentro: sudo, su, ping, /boot"; sudo systemd-run --quiet --wait --pipe --collect $prot $RW sh -c 'sudo -n true; echo sudo=$?; su ana -c "id -un"; echo su=$?; ping -c1 -W1 127.0.0.1 >/dev/null; echo ping=$?; touch /boot/x; echo boot=$?; sysctl -w kernel.sysrq=1; echo sysctl=$?; rm -f /home/ana/x; echo "home=$?"'
