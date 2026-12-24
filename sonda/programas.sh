#!/bin/bash
# Instalar programas de verdade, dentro das proteções do serviço. programas.sh lojas | programas.sh <imagem>
export CGO_ENABLED=0; go build -o /tmp/programas ./sonda/programas || exit 1
P="-p ProtectSystem=full -p ProtectHome=read-only -p PrivateTmp=yes -p NoNewPrivileges=yes --setenv=PATCHD_SERVICE_MANAGER=systemd"
if [ "$1" = lojas ]; then
  sudo mkdir -p /opt/x && sudo cp /tmp/programas /opt/x/programas
  sudo DEBIAN_FRONTEND=noninteractive apt-get update -qq; sudo DEBIAN_FRONTEND=noninteractive apt-get install -y -qq flatpak >/dev/null 2>&1
  sudo flatpak remote-add --if-not-exists flathub https://dl.flathub.org/repo/flathub.flatpakrepo
  sudo systemd-run --quiet --wait --pipe --collect $P /opt/x/programas snap=nao-existe-mesmo-isto snap=code vscode drawio drawio flatpak=org.gnome.clocks flatpak=org.exemplo.NaoHa bitwarden corretor-portugues apt=exim4-daemon-light apt=postfix 2>&1
  snap list; flatpak list --system
  exit
fi
img="$1"; docker pull -q "$img" >/dev/null || exit 1
docker run -d --name cx --privileged --cgroupns=private --tmpfs /run -v /tmp/programas:/programas:ro "$img" sh -c 'if command -v apt-get >/dev/null; then test -x /usr/lib/systemd/systemd || { apt-get update -qq; DEBIAN_FRONTEND=noninteractive apt-get install -y -qq systemd systemd-sysv dbus >/dev/null 2>&1; }; else test -x /usr/lib/systemd/systemd || dnf -y -q install systemd >/dev/null 2>&1; test -x /usr/bin/systemd-run || dnf -y -q install systemd-udev util-linux >/dev/null 2>&1; fi; exec /usr/lib/systemd/systemd' >/dev/null
for i in $(seq 60); do docker exec cx systemctl is-system-running 2>/dev/null | grep -q "running\|degraded" && break; sleep 3; done
case "$img" in
  *rocky*|*alma*) docker exec cx sh -c 'dnf -y -q install epel-release >/dev/null 2>&1; dnf -y -q install dnf-plugins-core >/dev/null 2>&1; dnf config-manager --set-enabled crb 2>&1 | tail -1'; L="7zip mozilla-firefox keepassxc pastas-de-rede corretor-portugues google-chrome dnf=nao-existe-isto 7zip dnf=htop,tree";;
  *fedora*) L="7zip mozilla-firefox corretor-portugues fontes-office google-chrome java dnf=htop,tree 7zip";;
  *) L="7zip mozilla-firefox corretor-portugues fontes-office pastas-de-rede google-chrome chromium apt=postfix apt=exim4-daemon-light 7zip";;
esac
docker exec cx systemd-run --quiet --wait --pipe --collect $P /programas $L 2>&1
docker rm -f cx >/dev/null
