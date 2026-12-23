#!/bin/bash
# O idioma do Firefox e do Thunderbird depois de atualizados pelo Installomator, e o pacote de idioma do LibreOffice. Só num executor descartável.
D=/private/tmp/idioma; mkdir -p $D; I=/private/tmp/Installomator.sh
passo() { echo; echo "### $* [$(date +%H:%M:%S)]"; }
curl -fsSL -o $I https://raw.githubusercontent.com/Installomator/Installomator/v10.10/Installomator.sh; shasum -a 256 $I | cut -c1-16
roda() { sudo -n /bin/zsh $I "$@" DEBUG=0 NOTIFY=silent BLOCKING_PROCESS_ACTION=silent_fail REOPEN=no INTERRUPT_DND=yes LOGO=appstore IGNORE_APP_STORE_APPS=no SYSTEMOWNER=0 updateTool= > $D/saida.log 2>&1; echo "código $?"; grep -E "language|WARN|ERROR|downloadURL|Installed |lang=" $D/saida.log | cut -c1-260 | head -8; }
lingua() { a="/Applications/$1.app"; echo "$1 $(defaults read "$a/Contents/Info" CFBundleShortVersionString 2>/dev/null) | locale.ini: $(tr '\n' ' ' < "$a/Contents/Resources/locale.ini" 2>&1) | lproj: $(cd "$a/Contents/Resources" 2>/dev/null && ls -d *.lproj 2>/dev/null | tr '\n' ' ')"; }
poe() { rm -f $D/x.pkg; curl -fsSL -m 300 -o $D/x.pkg "$1" || { echo "não baixou $1"; return; }; sudo -n rm -rf /Applications/Firefox.app; sudo -n installer -pkg $D/x.pkg -target / | tail -1; }
FF="https://releases.mozilla.org/pub/firefox/releases/160.0/mac/pt-BR/Firefox%20160.0.pkg"
sw_vers -productVersion; id -un; stat -f %Su /dev/console; defaults read -g AppleLocale; defaults read -g AppleLanguages | tr '\n' ' '
passo "o endereço por idioma"
for l in pt-BR en-US pt "" xx; do curl -s -o /dev/null -r 0-0 -L -w "lang=[$l] %{http_code} %{url_effective}\n" "https://download.mozilla.org/?product=firefox-pkg-latest-ssl&os=osx&lang=$l"; done
passo "o Firefox em português, velho"; poe "$FF"; lingua Firefox; ls /Applications/Firefox.app/Contents/Resources | tr '\n' ' '; echo; cat /Applications/Firefox.app/Contents/Resources/locale.ini
passo "firefoxpkg por cima (a regra de hoje)"; roda firefoxpkg; lingua Firefox
passo "firefoxpkg_intl, com a pessoa em inglês"; poe "$FF"; roda firefoxpkg_intl; lingua Firefox
passo "firefoxpkg com o endereço no idioma instalado"; poe "$FF"; roda firefoxpkg "downloadURL='https://download.mozilla.org/?product=firefox-pkg-latest-ssl&os=osx&lang=pt-BR'"; lingua Firefox
passo "firefoxpkg_intl, com a pessoa em português"; poe "$FF"; defaults write -g AppleLocale pt_BR; roda firefoxpkg_intl; lingua Firefox; defaults write -g AppleLocale en_US
passo "o Thunderbird em português, velho"; curl -fsSL -m 300 -o $D/t.dmg "https://releases.mozilla.org/pub/thunderbird/releases/150.0/mac/pt-BR/Thunderbird%20150.0.dmg" && hdiutil attach -nobrowse -quiet -mountpoint $D/m $D/t.dmg && sudo -n cp -R $D/m/Thunderbird.app /Applications/ && hdiutil detach -quiet $D/m; lingua Thunderbird
passo "thunderbird_intl por cima, com a pessoa em inglês"; roda thunderbird_intl; lingua Thunderbird
passo "o pacote de idioma do LibreOffice"; V=$(curl -fsL https://download.documentfoundation.org/libreoffice/stable/ | grep -oE '[0-9]+\.[0-9]+\.[0-9]+/' | tr -d / | sort -t. -k1n -k2n -k3n | tail -1); echo "versão $V"; curl -fsSL -m 200 -o $D/l.dmg "https://download.documentfoundation.org/libreoffice/stable/$V/mac/x86_64/LibreOffice_${V}_MacOS_x86-64_langpack_pt-BR.dmg" && hdiutil attach -nobrowse -quiet -mountpoint $D/l $D/l.dmg && find $D/l -maxdepth 5 | head -40; T=$(find $D/l -name "*.tar.bz2" | head -1); [ -n "$T" ] && tar tjf "$T" | head -12; find $D/l -name osx_install.applescript -exec head -60 {} \;
