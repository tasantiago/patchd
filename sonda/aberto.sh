#!/bin/bash
# O GIMP velho e aberto: o pedido troca o programa por baixo da pessoa? Só num executor descartável.
D=/private/tmp/aberto; mkdir -p $D; I=/private/tmp/Installomator.sh
curl -fsSL -o $I https://raw.githubusercontent.com/Installomator/Installomator/v10.10/Installomator.sh
go build -o $D/lingua ./sonda/lingua && go build -o $D/processo ./sonda/processo || exit 1
v() { echo "$1 $(defaults read "/Applications/$1.app/Contents/Info" CFBundleShortVersionString 2>/dev/null) | aberto: $(pgrep -lf "/Applications/$1.app/Contents/MacOS/" | head -3 | tr '\n' ' ')"; }
for u in https://download.gimp.org/gimp/v3.0/macos/gimp-3.0.4-x86_64.dmg https://download.gimp.org/gimp/v3.0/macos/gimp-3.0.2-x86_64.dmg; do curl -fsSL -m 300 -o $D/g.dmg "$u" && break; done
yes | hdiutil attach -nobrowse -quiet -noautoopen -mountpoint $D/g $D/g.dmg; sudo -n cp -R $D/g/GIMP.app /Applications/; hdiutil detach -quiet $D/g; v GIMP
open -g -a GIMP; sleep 25; v GIMP; date +%T
echo "pedido com o GIMP aberto:"; sudo -n $D/lingua $I gimp; date +%T; v GIMP
sudo -n $D/processo $I "$@"
