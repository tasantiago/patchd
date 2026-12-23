#!/bin/bash
# O GIMP e o Inkscape velhos e abertos, com o agente novo: adia, e atualiza depois de fechado. Só num executor descartável.
D=/private/tmp/aberto; mkdir -p $D; I=/private/tmp/Installomator.sh
curl -fsSL -o $I https://raw.githubusercontent.com/Installomator/Installomator/v10.10/Installomator.sh
go build -o $D/lingua ./sonda/lingua || exit 1
v() { echo "   $1 $(defaults read "/Applications/$1.app/Contents/Info" CFBundleShortVersionString 2>/dev/null) | aberto: $(pgrep -lf "/Applications/$1.app/Contents/MacOS/" | head -3 | tr '\n' ' ')"; }
poe() { for u in "${@:2}"; do curl -fsSL -m 300 -o $D/g.dmg "$u" && break; done; yes | hdiutil attach -nobrowse -quiet -noautoopen -mountpoint $D/g $D/g.dmg; sudo -n rm -rf "/Applications/$1.app"; sudo -n cp -R "$D/g/$1.app" /Applications/; hdiutil detach -quiet $D/g; }
um() { echo; echo "### $1 [$(date +%T)]"; v "$1"; open -g "/Applications/$1.app"; sleep 25; v "$1"
  echo "pedido com ele aberto:"; sudo -n $D/lingua $I "$2"; v "$1"
  pkill -f "/Applications/$1.app/Contents/MacOS/"; sleep 4
  echo "pedido depois de fechado:"; sudo -n $D/lingua $I "$2"; v "$1"; }
poe GIMP https://download.gimp.org/gimp/v3.0/macos/gimp-3.0.4-x86_64.dmg https://download.gimp.org/gimp/v3.0/macos/gimp-3.0.2-x86_64.dmg; um GIMP gimp
poe Inkscape https://media.inkscape.org/dl/resources/file/Inkscape-1.3.2_x86_64.dmg https://media.inkscape.org/dl/resources/file/Inkscape-1.4_x86_64.dmg; um Inkscape inkscape
