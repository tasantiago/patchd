#!/bin/bash
# A Tela remota no Wayland do GNOME, com o auxiliar de verdade. gtela.sh <imagem>
img="$1"; CGO_ENABLED=0 go build -o sonda/gtela/ag ./cmd/agent && CGO_ENABLED=0 go build -o sonda/gtela/mao ./sonda/mao || exit 1
docker pull -q "$img" >/dev/null || exit 1
sudo apparmor_parser -R /etc/apparmor.d/unix-chkpwd 2>/dev/null
docker run -d --name cx --privileged --cgroupns=private --tmpfs /run -v $PWD/sonda/gtela:/sonda "$img" sh -c 'if command -v apt-get >/dev/null; then apt-get update -qq; DEBIAN_FRONTEND=noninteractive apt-get install -y -qq --no-install-recommends systemd systemd-sysv dbus dbus-user-session gnome-shell pipewire wireplumber gstreamer1.0-tools gstreamer1.0-pipewire gstreamer1.0-plugins-base gstreamer1.0-plugins-good libgl1-mesa-dri libegl1 xwayland zenity ibus python3 python3-gi gir1.2-gtk-3.0 gir1.2-gtk-4.0 procps libglib2.0-bin >/inst.log 2>&1; else dnf -y -q install systemd dbus-daemon gnome-shell pipewire wireplumber gstreamer1 pipewire-gstreamer gstreamer1-plugins-base gstreamer1-plugins-good mesa-dri-drivers xorg-x11-server-Xwayland zenity ibus python3 python3-gobject gtk3 gtk4 procps-ng util-linux >/inst.log 2>&1; C=$?; dnf -y -q install xorg-x11-server-Xvfb >/dev/null 2>&1; (exit $C); fi; echo $? > /inst.cod; exec /usr/lib/systemd/systemd' >/dev/null
for i in $(seq 200); do docker exec cx systemctl is-system-running 2>/dev/null | grep -q "running\|degraded" && break; sleep 3; done
docker exec cx sh -c '. /etc/os-release; echo "== $PRETTY_NAME"; cat /inst.cod; tail -3 /inst.log; gnome-shell --version; gst-launch-1.0 --version | head -1; ibus version; id ana >/dev/null 2>&1 || useradd -m ana; loginctl enable-linger ana; U=$(id -u ana); for i in $(seq 30); do [ -S /run/user/$U/bus ] && break; sleep 1; done; chmod -R a+rX /sonda; runuser -u ana -- env HOME=/home/ana XDG_RUNTIME_DIR=/run/user/$U DBUS_SESSION_BUS_ADDRESS=unix:path=/run/user/$U/bus XDG_SESSION_TYPE=wayland XDG_CURRENT_DESKTOP=GNOME LIBGL_ALWAYS_SOFTWARE=1 LANG=C.UTF-8 bash /sonda/dentro.sh'
mkdir -p /tmp/fotos; for f in 1 2 3; do docker cp -q cx:/tmp/f$f.jpg /tmp/fotos/$f.jpg 2>/dev/null; done
docker rm -f cx >/dev/null
# 0611
# 0624
