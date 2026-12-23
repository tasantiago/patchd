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
jar() { a="/Applications/$1.app/Contents/Resources"; for j in browser/omni.ja omni.ja; do [ -f "$a/$j" ] && for n in update.locale res/multilocale.txt; do v=$(unzip -p "$a/$j" "$n" 2>/dev/null | head -c 80); [ -n "$v" ] && echo "   $j:$n = $v"; done; done; }
go build -o $D/lingua ./sonda/lingua || exit 1
passo "o Firefox em português, velho"; poe "$FF"; lingua Firefox 2>/dev/null; jar Firefox
passo "pelo agente, com a pessoa em inglês"; sudo -n $D/lingua $I firefoxpkg_intl; lingua Firefox 2>/dev/null; jar Firefox
passo "o Firefox em inglês, velho, com a pessoa em português"; poe "${FF/pt-BR/en-US}"; jar Firefox; defaults write -g AppleLocale pt_BR; sudo -n $D/lingua $I firefoxpkg_intl; lingua Firefox 2>/dev/null; jar Firefox
passo "sem o Firefox, com a pessoa em português"; sudo -n rm -rf /Applications/Firefox.app; sudo -n $D/lingua $I firefoxpkg_intl; lingua Firefox 2>/dev/null; jar Firefox; defaults write -g AppleLocale en_US
passo "o Thunderbird em português, velho"; curl -fsSL -m 300 -o $D/t.dmg "https://releases.mozilla.org/pub/thunderbird/releases/150.0/mac/pt-BR/Thunderbird%20150.0.dmg" && hdiutil attach -nobrowse -quiet -mountpoint $D/m $D/t.dmg && sudo -n cp -R $D/m/Thunderbird.app /Applications/ && hdiutil detach -quiet $D/m; lingua Thunderbird 2>/dev/null; jar Thunderbird
passo "pelo agente, com a pessoa em inglês"; sudo -n $D/lingua $I thunderbird_intl; lingua Thunderbird 2>/dev/null; jar Thunderbird; codesign --verify --deep --strict /Applications/Thunderbird.app && echo inteiro
