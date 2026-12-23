#!/bin/bash
# O fechar com aviso, no agente de verdade: o teste do repositório, e programas velhos e abertos. Só num executor descartável.
export PATCHD_TEST_CORRECOES=1
D=/private/tmp/fechar; mkdir -p $D; I=/private/tmp/Installomator.sh
curl -fsSL -m 120 -o $I https://raw.githubusercontent.com/Installomator/Installomator/v10.10/Installomator.sh
go test -c -o $D/mi.test ./internal/macinstall && (cd internal/macinstall && sudo -n --preserve-env=PATCHD_TEST_CORRECOES $D/mi.test -test.run 'DeVerdade$' -test.v -test.timeout 10m) 2>&1 | cut -c1-500
go build -o $D/lingua ./sonda/lingua || exit 1
v() { echo "   $1 $(defaults read "/Applications/$1.app/Contents/Info" CFBundleShortVersionString 2>/dev/null) | aberto: $(pgrep -lf "/Applications/$1.app/Contents/MacOS/" | head -2 | tr '\n' ' ')"; }
baixa() { [ -s "$D/$1.dmg" ] || curl -fsSL -m 400 -o "$D/$1.dmg" "$2" || echo "nao baixei $1"; }
poe() { yes 2>/dev/null | hdiutil attach -nobrowse -quiet -noautoopen -mountpoint $D/m "$D/$1.dmg"; sudo -n rm -rf "/Applications/$1.app"; sudo -n cp -R "$D/m/$1.app" /Applications/; hdiutil detach -quiet $D/m; }
abre() { open -g "/Applications/$1.app"; sleep 25; v "$1"; }
um() { echo; echo "### $1 [$(date +%T)]"; poe "$1"; abre "$1"
  echo "sem a opção:"; sudo -n $D/lingua $I "$2"; v "$1"
  (sleep 45; screencapture -x $D/$2.png; sips -Z 1100 $D/$2.png --out $D/$2.jpg -s format jpeg -s formatOptions 50 >/dev/null 2>&1; echo "TELA-$2 $(base64 < $D/$2.jpg | tr -d '\n')") &
  echo "com a opção [$(date +%T)]:"; sudo -n FECHAR=2 $D/lingua $I "$2"; date +%T; sleep 15; v "$1"; wait; }
baixa GIMP https://download.gimp.org/gimp/v3.0/macos/gimp-3.0.4-x86_64.dmg; um GIMP gimp
baixa Firefox "https://ftp.mozilla.org/pub/firefox/releases/160.0/mac/pt-BR/Firefox%20160.0.dmg"; um Firefox firefoxpkg_intl
