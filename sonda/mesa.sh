#!/bin/bash
# Sonda temporária (LIN4): o que acontece quando a barra ou a área de trabalho morre, em cada ambiente. Sai antes da PR.
exec 2>&1
DE=$1; export DEBIAN_FRONTEND=noninteractive
case $DE in
  xfce) P="xfce4 xfconf"; SES=xfce; PROCS="xfce4-panel xfdesktop xfwm4";;
  mate) P="mate-desktop-environment-core mate-panel marco caja"; SES=mate; PROCS="mate-panel caja marco";;
  cinnamon) P="cinnamon cinnamon-session nemo"; SES=cinnamon; PROCS="cinnamon nemo-desktop";;
  plasma) P="plasma-desktop plasma-workspace kwin-x11 breeze"; SES=plasma; PROCS="plasmashell kwin_x11";;
  gnome) P="gnome-shell gnome-session gnome-session-xsession ubuntu-session yaru-theme-gnome-shell"; SES=ubuntu-xorg; PROCS="gnome-shell";;
esac
sudo apt-get update -qq >/dev/null; sudo apt-get install -y -qq --no-install-recommends $P lightdm xserver-xorg-core xserver-xorg-video-dummy xserver-xorg-input-libinput x11-xserver-utils x11-utils xterm dbus-x11 dbus-user-session pipewire pipewire-pulse wireplumber pulseaudio-utils imagemagick >/tmp/apt.log 2>&1; tail -1 /tmp/apt.log
ls /usr/share/xsessions; sudo useradd -m -s /bin/bash ana
sudo mkdir -p /etc/X11/xorg.conf.d /etc/lightdm/lightdm.conf.d
printf 'Section "Device"\n Identifier "d"\n Driver "dummy"\n VideoRam 256000\nEndSection\nSection "Monitor"\n Identifier "m"\n HorizSync 5-1000\n VertRefresh 5-200\nEndSection\nSection "Screen"\n Identifier "s"\n Device "d"\n Monitor "m"\n DefaultDepth 24\n SubSection "Display"\n  Depth 24\n  Modes "1280x800"\n EndSubSection\nEndSection\n' | sudo tee /etc/X11/xorg.conf.d/10-dummy.conf >/dev/null
printf "[Seat:*]\nautologin-user=ana\nautologin-session=$SES\nuser-session=$SES\n" | sudo tee /etc/lightdm/lightdm.conf.d/50.conf >/dev/null
sudo groupadd -f autologin; sudo gpasswd -a ana autologin >/dev/null; sudo systemctl start lightdm; for i in $(seq 20); do loginctl list-sessions --no-legend | grep -q "ana.*seat0" && break; sleep 2; done; sleep 15
U=$(id -u ana); XA=$(sudo sh -c 'for p in /proc/[0-9]*; do [ "$(stat -c %U $p 2>/dev/null)" = ana ] && tr "\0" "\n" < $p/environ 2>/dev/null | sed -n s/^XAUTHORITY=//p; done | sort -u | head -1')
na() { sudo runuser -u ana -- env XDG_RUNTIME_DIR=/run/user/$U DBUS_SESSION_BUS_ADDRESS=unix:path=/run/user/$U/bus DISPLAY=:0 XAUTHORITY=${XA:-/home/ana/.Xauthority} "$@"; }
cat /run/systemd/sessions/$(loginctl list-sessions --no-legend | awk '$3=="ana"{print $1;exit}') | grep -E "TYPE|DESKTOP|DISPLAY"; echo "xauth=$XA"
(na xterm -T PROGRAMA-DA-PESSOA >/dev/null 2>&1 &); sleep 4
foto() { na import -window root /tmp/$DE-$1.png 2>/dev/null; sudo chmod a+r /tmp/$DE-$1.png; ls -la /tmp/$DE-$1.png | awk '{print $5,$9}'; }
vivos() { for p in $PROCS; do echo "  $p: $(pgrep -u ana -x "$(echo $p | cut -c1-15)" | tr '\n' ' ')"; done; echo "  janela da pessoa: $(na xwininfo -root -tree 2>&1 | grep -c PROGRAMA-DA-PESSOA)"; }
ps -u ana -o pid,comm --no-headers | tr '\n' ';' | cut -c1-900; echo
na systemctl --user list-units --type=service --plain --no-legend | grep -iE "plasma|gnome|cinnamon|pipewire|pulse|wireplumber" | awk '{print "  unidade:",$1,$3,$4}'
echo "== antes"; vivos; foto antes
for p in $PROCS; do echo "== matar $p"; for x in $(pgrep -u ana -x "$(echo $p | cut -c1-15)"); do sudo kill -9 $x; done; sleep 1; vivos; sleep 9; echo "  dez segundos depois:"; vivos; foto sem-$p; done
echo "== som"; na systemctl --user is-active pipewire pipewire-pulse wireplumber pulseaudio; na pactl info | grep -E "Server Name|Default Sink"; na systemctl --user restart pipewire pipewire-pulse wireplumber; echo "reiniciar=$?"; sleep 2; na systemctl --user is-active pipewire pipewire-pulse wireplumber; na pactl info | grep "Server Name"
mkdir -p /tmp/fotos; cp /tmp/$DE-*.png /tmp/fotos/ 2>/dev/null; true
