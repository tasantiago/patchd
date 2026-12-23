#!/bin/bash
# O fechar com aviso, no agente de verdade: o teste do repositório, e um VLC velho e aberto. Só num executor descartável.
export PATCHD_TEST_CORRECOES=1
D=/private/tmp/fechar; mkdir -p $D; I=/private/tmp/Installomator.sh
curl -fsSL -o $I https://raw.githubusercontent.com/Installomator/Installomator/v10.10/Installomator.sh
go test -c -o $D/mi.test ./internal/macinstall && (cd internal/macinstall && sudo -n --preserve-env=PATCHD_TEST_CORRECOES $D/mi.test -test.run 'DeVerdade$' -test.v -test.timeout 10m) 2>&1 | cut -c1-500
go build -o $D/lingua ./sonda/lingua || exit 1
v() { echo "   $1 $(defaults read "/Applications/$1.app/Contents/Info" CFBundleShortVersionString 2>/dev/null) | aberto: $(pgrep -lf "/Applications/$1.app/Contents/MacOS/" | head -3 | tr '\n' ' ')"; }
curl -fsSL -m 300 -o $D/v.dmg https://download.videolan.org/pub/videolan/vlc/3.0.21/macosx/vlc-3.0.21-intel64.dmg
yes | hdiutil attach -nobrowse -quiet -noautoopen -mountpoint $D/v $D/v.dmg; sudo -n rm -rf /Applications/VLC.app; sudo -n cp -R $D/v/VLC.app /Applications/; hdiutil detach -quiet $D/v
echo "### VLC [$(date +%T)]"; v VLC; open -g -a VLC; sleep 20; v VLC
(sleep 40; screencapture -x $D/aviso.png; sips -Z 900 $D/aviso.png --out $D/a.jpg -s format jpeg -s formatOptions 45 >/dev/null 2>&1; echo "TELA $(base64 < $D/a.jpg | tr -d '\n')") &
date +%T; sudo -n FECHAR=2 $D/lingua $I vlc; date +%T; v VLC; wait
