#!/bin/bash
# As funções do agente com o Snap e o Flatpak de verdade, dentro das proteções do serviço (a máquina do CI).
CGO_ENABLED=0 go build -o /tmp/lojas ./sonda/lojas || exit 1
sudo mkdir -p /opt/lojas && sudo cp /tmp/lojas /opt/lojas/lojas
a() { echo "--- $*"; sudo systemd-run --quiet --wait --pipe --collect -p ProtectSystem=full -p ProtectHome=read-only -p PrivateTmp=yes -p NoNewPrivileges=yes --setenv=PATCHD_SERVICE_MANAGER=systemd /opt/lojas/lojas "$@" 2>&1; }
a inventario
sudo snap install hello-world >/dev/null; sudo snap install gnome-calculator --channel=latest/stable >/dev/null 2>&1; sudo snap install htop --revision=4000 2>&1 | tail -1; sudo snap install jq --revision=6 2>&1 | tail -1; snap list --all
sudo apt-get update -qq; sudo DEBIAN_FRONTEND=noninteractive apt-get install -y -qq flatpak >/dev/null 2>&1
sudo flatpak remote-add --if-not-exists flathub https://dl.flathub.org/repo/flathub.flatpakrepo
sudo flatpak install -y --noninteractive --system flathub org.gnome.Calculator >/dev/null 2>&1; sudo flatpak install -y --noninteractive --system flathub com.github.tchx84.Flatseal 2>&1 | tail -1
flatpak remote-add --user --if-not-exists flathub https://dl.flathub.org/repo/flathub.flatpakrepo; flatpak install -y --noninteractive --user flathub org.gnome.clocks 2>&1 | tail -1
# uma versão anterior do Flatseal, para ter o que atualizar
sudo flatpak remote-info --system --log flathub com.github.tchx84.Flatseal | head -30
c=$(sudo flatpak remote-info --system --log flathub com.github.tchx84.Flatseal | awk '/Commit:/{n++; if (n==3) print $2}'); echo "commit antigo $c"
sudo flatpak update --system -y --noninteractive --commit=$c com.github.tchx84.Flatseal 2>&1 | tail -2
a inventario
a atualizar
a atualizar
snap list --all
a limpar
a limpar
snap list --all; flatpak list --system
a remover jq snap:
a remover gnome-calculator snap:
a remover Calculator flatpak:
a remover core24 snap:
a remover Clocks flatpak:
a limpar
a inventario
snap saved
