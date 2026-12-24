#!/bin/bash
# Sonda temporária: o recado na tela (X11) de dentro das proteções do serviço, em cada distribuição. Sai antes da PR.
export CGO_ENABLED=0; go build -o /tmp/tela ./sonda/tela || exit 1
cat > /tmp/dentro.sh <<'X'
id ana >/dev/null 2>&1 || useradd -m -s /bin/bash ana
U=$(id -u ana); mkdir -p /run/user/$U /run/systemd/sessions; chown ana /run/user/$U
(runuser -u ana -- Xvfb :0 -screen 0 1024x768x24 -auth /home/ana/.Xauthority >/tmp/xvfb.log 2>&1 &)
runuser -u ana -- sh -c 'touch ~/.Xauthority; xauth -f ~/.Xauthority add :0 . 0123456789abcdef0123456789abcdef' ; sleep 3
printf 'UID=%s\nUSER=ana\nACTIVE=1\nSTATE=active\nREMOTE=0\nTYPE=x11\nCLASS=user\nDISPLAY=:0\n' $U > /run/systemd/sessions/77
ss -xl 2>/dev/null | grep -c "@/tmp/.X11-unix/X0"; ls /tmp/.X11-unix
for modo in solto preso; do
  P=""; [ $modo = preso ] && P="-p NoNewPrivileges=yes -p ProtectSystem=full -p ProtectHome=read-only -p PrivateTmp=yes"
  systemd-run --quiet --unit=t-$modo --collect $P -p StandardOutput=file:/var/log/t-$modo /tela $modo; sleep 5.5
  echo "$modo: $(runuser -u ana -- env DISPLAY=:0 XAUTHORITY=/home/ana/.Xauthority xwininfo -root -tree 2>&1 | grep -c 'Aviso da TI') janela(s)"; sleep 3; cat /var/log/t-$modo; pkill zenity; sleep 1
done
X
sed -i 's#time.Sleep(3 \* time.Second)#time.Sleep(4 * time.Second)#' /dev/null
um() { nome="$1"; img="$2"; pre="$3"; docker pull -q "$img" >/dev/null 2>&1 || { echo "### $nome: não baixou $img" > /tmp/jn-$nome; return; }
  { echo "### $nome ($img)"
    docker run -d --name j-$nome --privileged --cgroupns=private --tmpfs /run -v /tmp/tela:/tela:ro -v /tmp/dentro.sh:/dentro.sh:ro "$img" sh -c "$pre; exec /lib/systemd/systemd" >/dev/null
    for i in $(seq 80); do docker exec j-$nome systemctl is-system-running 2>/dev/null | grep -q "running\|degraded" && break; sleep 3; done
    docker exec j-$nome bash /dentro.sh; docker rm -f j-$nome >/dev/null; } > /tmp/jn-$nome 2>&1; }
deb='export DEBIAN_FRONTEND=noninteractive; apt-get update -qq >/dev/null 2>&1; apt-get install -y -qq --no-install-recommends systemd systemd-sysv dbus zenity xvfb xauth x11-utils iproute2 procps fonts-dejavu-core >/dev/null 2>&1'
rpm='dnf -y -q install systemd dbus zenity xorg-x11-server-Xvfb xorg-x11-xauth xorg-x11-utils iproute procps-ng util-linux dejavu-sans-fonts >/dev/null 2>&1'
fed='dnf -y -q install systemd dbus zenity xorg-x11-server-Xvfb xorg-x11-xauth xwininfo iproute procps-ng util-linux dejavu-sans-fonts >/dev/null 2>&1'
um ubuntu22 ubuntu:22.04 "$deb" & um debian12 debian:12 "$deb" & um debian13 debian:13 "$deb" & um fedora43 fedora:43 "$fed" & um rocky9 rockylinux:9 "$rpm" & um ubuntu2404 ubuntu:24.04 "$deb" & wait
cat /tmp/jn-*
