#!/bin/bash
# Os fatos do Snap e do Flatpak num Ubuntu de verdade (a máquina do CI).
S="curl -s --unix-socket /run/snapd.socket"
echo "== snapd"; snap version; snap list --all; ls -l /run/snapd.socket /run/snapd-snap.socket
sudo snap install hello-world; sudo snap install gnome-calculator
echo "== /v2/snaps"; $S http://localhost/v2/snaps | python3 -c '
import json,sys
d=json.load(sys.stdin); print(d.get("type"), d.get("status-code"), sorted(d.keys()))
for s in d["result"]: print(json.dumps({k:s.get(k) for k in s if k not in ("description","media","links")}, ensure_ascii=False)[:1500])'
echo "== como nobody"; sudo -u nobody $S http://localhost/v2/snaps | head -c 300; echo
echo "== snap list texto"; snap list; ls -la /var/lib/snapd/state.json /var/lib/snapd/desktop/applications/ /var/lib/snapd/snaps | head -40
echo "== desktop"; for f in /var/lib/snapd/desktop/applications/*.desktop; do echo "-- $f"; grep -E "^(Name|Name\[pt|NoDisplay|X-Snap)" "$f" | head; done
echo "== atualizar"; time $S "http://localhost/v2/find?select=refresh" | head -c 1500; echo; snap refresh --list; echo "rc $?"
echo "== revisoes antigas"; sudo snap install hello-world --revision=27 2>&1 | tail -1; sudo snap refresh hello-world 2>&1 | tail -1; snap list --all; $S "http://localhost/v2/snaps?select=all" | python3 -c '
import json,sys
for s in json.load(sys.stdin)["result"]: print(s["name"], s["revision"], s["status"], s.get("installed-size"), s["type"], [a.get("name") for a in s.get("apps") or []][:3])'
echo "== remover revisao"; sudo snap remove hello-world --revision=27; echo "rc $?"
echo "== remover"; sudo snap remove hello-world; echo "rc $?"; sudo snap remove naotem; echo "rc $?"; sudo snap remove core22 ; echo "rc $?"
echo "== sem rede/loja: instalar o que nao ha"; sudo snap install nao-existe-esse-snap-xyz; echo "rc $?"; sudo snap install code; echo "classico rc $?"
echo "== flatpak"; sudo apt-get update -qq; sudo DEBIAN_FRONTEND=noninteractive apt-get install -y -qq flatpak >/dev/null 2>&1; flatpak --version
flatpak list --system --columns=name:f,application:f,version:f,branch:f,arch:f,origin:f; echo "vazio rc $?"
sudo flatpak remote-add --if-not-exists flathub https://dl.flathub.org/repo/flathub.flatpakrepo; echo "remote rc $?"; flatpak remotes --system --columns=name,url,options
time sudo flatpak install -y --noninteractive --system flathub org.gnome.Calculator 2>&1 | tail -5
flatpak list --system --columns=name:f,application:f,version:f,branch:f,arch:f,origin:f | cat -A | head -20
echo "== so apps"; flatpak list --system --app --columns=name:f,application:f,version:f,branch:f,arch:f,origin:f,size:f | cat -A
ls -la /var/lib/flatpak /var/lib/flatpak/app /var/lib/flatpak/app/*/current/active/ | head -60
find /var/lib/flatpak/app -name '*.metainfo.xml' -o -name '*.appdata.xml' | head; find /var/lib/flatpak/exports/share/applications -name '*.desktop' | head
echo "== do usuario"; flatpak remote-add --user --if-not-exists flathub https://dl.flathub.org/repo/flathub.flatpakrepo; flatpak install -y --noninteractive --user flathub com.github.tchx84.Flatseal 2>&1 | tail -3; ls ~/.local/share/flatpak/app/*/current/active ; find ~/.local/share/flatpak/app/*/current/active/files/share/metainfo ~/.local/share/flatpak/app/*/current/active/files/share/appdata -type f 2>/dev/null
f=$(find ~/.local/share/flatpak/app/*/current/active/files/share/ -name '*.metainfo.xml' -o -name '*.appdata.xml' | head -1); head -c 2500 "$f"; grep -n "<release " "$f" | head -3; grep -n "<name" "$f" | head -5
cat ~/.local/share/flatpak/app/*/current/active/export/share/applications/*.desktop | head -30
echo "== atualizar"; time flatpak remote-ls --system --updates --columns=application:f,version:f,branch:f,ref:f; echo "rc $?"
sudo flatpak update --system -y --noninteractive; echo "rc $?"
echo "== versao antiga"; c=$(flatpak remote-info --log flathub org.gnome.Calculator 2>/dev/null | grep -E "^ *Commit:" | sed -n 2p | awk '{print $2}'); echo "commit antigo $c"; sudo flatpak update --system -y --noninteractive --commit=$c org.gnome.Calculator; flatpak list --system --app --columns=name:f,application:f,version:f; flatpak remote-ls --system --updates --columns=application:f,version:f,ref:f; sudo flatpak update --system -y --noninteractive; echo "rc $?"
echo "== remover"; sudo flatpak uninstall --system -y --noninteractive org.gnome.Calculator; echo "rc $?"; sudo flatpak uninstall --system -y --noninteractive org.nao.Tem; echo "rc $?"
flatpak list --system --columns=application,ref,size; sudo flatpak uninstall --system --unused -y --noninteractive; echo "rc $?"; flatpak list --system
sudo flatpak install -y --noninteractive --system flathub org.nao.Existe; echo "rc $?"
echo "== donos dos .desktop"; dpkg-query -S '/usr/share/applications/*.desktop' | head -20
