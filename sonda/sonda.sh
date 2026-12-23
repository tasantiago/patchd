#!/bin/bash
# Sonda temporária dos fatos do macOS sem MDM. O alvo vem da matriz. Sai antes da PR.
case "$1" in
pacote)
  export PATCHD_TEST_CORRECOES=1 PATCHD_TEST_AGENTE=/private/tmp/agente-teste
  go build -ldflags '-X github.com/tasantiago/patchd/internal/buildinfo.Version=v0.90.0' -o "$PATCHD_TEST_AGENTE" ./cmd/agent && go test -c -o /private/tmp/api.test ./internal/api && (cd internal/api && sudo -n --preserve-env=PATCHD_TEST_CORRECOES,PATCHD_TEST_AGENTE /private/tmp/api.test -test.run 'DeVerdade$' -test.v -test.timeout 10m) 2>&1 | cut -c1-600
  bash sonda/pacote.sh 2>&1;;
programa)
  bash sonda/programa.sh 2>&1;;
aberto1)
  bash sonda/aberto.sh gimp inkscape nextcloud visualstudiocode foxitpdfreader onlyofficedesktop opera rustdesk handbrake obs canva spotify keepassxc 2>&1;;
aberto2)
  bash sonda/aberto.sh citrixworkspace microsoftwindowsapp tailscale githubdesktop postman dbeaverce iterm2 drawio anydesk keka cyberduck theunarchiver vlc whatsapp telegram signal bitwarden figma notion slack webex dropbox googledrive zoom adobereaderdc 1password8 2>&1;;
fechar1)
  bash sonda/fechar.sh 2>&1;;
aberto3)
  bash sonda/aberto3.sh 2>&1;;
idioma)
  bash sonda/idioma.sh 2>&1;;
incluir)
  bash sonda/incluir.sh 2>&1;;
poucas)
  sudo -n defaults write /Library/Preferences/.GlobalPreferences AppleLanguages -array pt-BR en-US; sudo -n defaults write /Library/Preferences/.GlobalPreferences AppleLocale pt_BR; sudo -n -H defaults write -g AppleLanguages -array pt-BR en-US
  curl -fsSL -o /private/tmp/Installomator.sh https://raw.githubusercontent.com/Installomator/Installomator/v10.10/Installomator.sh
  go build -o /private/tmp/regras ./sonda/regras && sudo -n -H /private/tmp/regras /private/tmp/Installomator.sh 0 zoom,drawio,the-unarchiver,obs-studio 2>&1 | cut -c1-900
  sudo -n -H system_profiler SPApplicationsDataType -json | python3 -c 'import json,sys
for a in json.load(sys.stdin)["SPApplicationsDataType"]:
    f=a.get("path","").split("/")[-1].removesuffix(".app")
    if a["_name"]!=f: print("  nome diferente do arquivo:",repr(a["_name"]),"|",a.get("path"))' | sort | head -90;;
regras*)
  sudo -n defaults write /Library/Preferences/.GlobalPreferences AppleLanguages -array pt-BR en-US; sudo -n defaults write /Library/Preferences/.GlobalPreferences AppleLocale pt_BR; sudo -n -H defaults write -g AppleLanguages -array pt-BR en-US
  sw_vers -productVersion; uname -m
  curl -fsSL -o /private/tmp/Installomator.sh https://raw.githubusercontent.com/Installomator/Installomator/v10.10/Installomator.sh; shasum -a 256 /private/tmp/Installomator.sh
  go build -o /private/tmp/regras ./sonda/regras && sudo -n -H /private/tmp/regras /private/tmp/Installomator.sh "${1#regras}" 2>&1 | cut -c1-900;;
programas*)
  sw_vers -productVersion; uname -m; df -h / | tail -1
  curl -fsSL -o /private/tmp/Installomator.sh https://raw.githubusercontent.com/Installomator/Installomator/v10.10/Installomator.sh; shasum -a 256 /private/tmp/Installomator.sh
  pmset -g assertions | grep -E "Display" ; for p in $(pmset -g assertions | grep -oE "pid [0-9]+" | cut -c5- | sort -u); do ps -o comm= -p $p; done
  go test ./internal/macinstall -run "DeVerdade" -v 2>&1 | tail -30
  go build -o /private/tmp/programas ./sonda/programas && sudo -n /private/tmp/programas /private/tmp/Installomator.sh "sonda/programas/lista${1#programas}.txt" remove 2>&1 | cut -c1-900;;
esac
