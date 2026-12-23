#!/bin/bash
# Sonda temporária dos fatos do macOS sem MDM. Sai antes da PR. Só num executor descartável.
D=/private/tmp/sonda; mkdir -p "$D"
t() { perl -e 'alarm shift; exec @ARGV or exit 127' "$@"; }
sec() { local n="$1"; shift; echo "::group::$n"; echo "\$ $*"; local s=$SECONDS; t "${LIM:-60}" "$@" </dev/null 2>&1 | head -c "${MAX:-9000}"; echo; echo "[$((SECONDS-s)) s]"; echo "::endgroup::"; }
manual() { echo "::group::man $1"; man "$1" 2>/dev/null | col -bx | head -c 60000; echo "::endgroup::"; }

sec "versao" sw_vers
sec "modelo" sysctl -n hw.model machdep.cpu.brand_string kern.osversion hw.optional.arm64
sec "id" id
for m in softwareupdate fdesetup sysadminctl profiles shutdown pwpolicy; do manual $m; done

LIM=240 MAX=8000 sec "lista de atualizacoes (sudo)" sudo -n softwareupdate --list
sec "historico" softwareupdate --history
sec "agenda" sudo -n softwareupdate --schedule
sec "preferencias da atualizacao" plutil -p /Library/Preferences/com.apple.SoftwareUpdate.plist
sec "preferencias da loja" plutil -p /Library/Preferences/com.apple.commerce.plist
sec "token do runner" sysadminctl -secureTokenStatus runner
sec "donos do volume" diskutil apfs listUsers /
sec "donos do volume (plist)" diskutil apfs listUsers -plist /
sec "autoridade do runner" dscl . -read /Users/runner AuthenticationAuthority GeneratedUID
sec "fdesetup" sudo -n fdesetup status -extended
sec "fdesetup list" sudo -n fdesetup list
sec "fdesetup authrestart" sudo -n fdesetup supportsauthrestart
sec "bootstrap" sudo -n profiles status -type bootstraptoken
sec "matricula MDM" profiles status -type enrollment
MAX=6000 sec "console (ioreg)" bash -c "ioreg -n Root -d1 -a | plutil -p - | grep -A25 IOConsole"
sec "quem" who
sec "energia" pmset -g batt
sec "agenda de energia" pmset -g sched
sec "pf" bash -c "sudo -n pfctl -s info; sudo -n pfctl -sr; cat /etc/pf.conf"
sec "firewall" /usr/libexec/ApplicationFirewall/socketfilterfw --getglobalstate
MAX=3000 sec "ibridge" system_profiler SPiBridgeDataType -json
MAX=3000 sec "hardware" system_profiler SPHardwareDataType -json
MAX=4000 sec "historico de instalacao" system_profiler SPInstallHistoryDataType -json
sec "softwareupdated" bash -c "sudo -n launchctl print system/com.apple.softwareupdated | head -30; sudo -n launchctl print system/com.apple.mobile.softwareupdated | head -30"
sec "aplicativos" ls /Applications
sec "aplicativo do sistema: plugins de ajustes" bash -c "ls /System/Library/ExtensionKit/Extensions | grep -i -E 'update|login|security|filevault|users|storage|battery'"
sec "bloqueio exigido (usuario)" sysadminctl -screenLock status

# Uma conta de laboratório e uma comum, só nesta máquina descartável.
sudo -n sysadminctl -addUser labadmin -fullName "Lab Admin" -password 'Sonda-1234-abcd' -admin 2>&1 | tail -5
sudo -n sysadminctl -addUser comum -fullName "Conta Comum" -password 'Sonda-5678-efgh' 2>&1 | tail -5
sec "token labadmin" sysadminctl -secureTokenStatus labadmin
sec "donos do volume depois das contas" diskutil apfs listUsers /

LABEL=$(sudo -n softwareupdate --list 2>/dev/null | sed -n 's/^\* Label: \(macOS.*\)$/\1/p' | head -1)
echo "rotulo escolhido: $LABEL"
APP=$(ls -d /Applications/Firefox.app /Applications/Google\ Chrome.app /Applications/Microsoft\ Edge.app 2>/dev/null | head -1)
echo "aplicativo escolhido: $APP"
JXA='ObjC.import("Foundation"); $.NSBundle.bundleWithPath("/System/Library/PrivateFrameworks/login.framework").load; ObjC.bindFunction("SACLockScreenImmediate", ["int", []]); $.SACLockScreenImmediate();'

go build -o "$D/sonda" ./sonda || exit 1
python3 - "$D" "$LABEL" "$APP" "$JXA" <<'PY'
import json, sys
d, label, app, jxa = sys.argv[1:]
c = []
def add(nome, args, seg=60, stdin=""): c.append(dict(nome=nome, args=args, seg=seg, stdin=stdin))
su = "/usr/sbin/softwareupdate"
add("quem sou", ["/usr/bin/id"])
add("servico: lista", [su, "--list"], 300)
add("servico: login remoto", ["/usr/sbin/systemsetup", "-getremotelogin"])
for p in ["/Users/runner/Desktop", "/Users/runner/Documents", "/Users/runner/Downloads", "/Users/runner/Library/Safari", "/Users/runner/Library/Mail", "/Users/runner/.Trash", "/Users/runner/Library/Application Support/com.apple.TCC", "/Library/Application Support/com.apple.TCC", "/private/var/db/ConfigurationProfiles", "/Library/Logs/DiagnosticReports", "/var/db/receipts"]:
    add("servico: listar " + p, ["/bin/ls", "-la", p])
if app:
    add("servico: mexer dentro do aplicativo", ["/usr/bin/touch", app + "/Contents/sonda"])
    add("servico: renomear o aplicativo", ["/bin/mv", app, "/Applications/Sonda Renomeado.app"])
    add("servico: tirar o aplicativo de /Applications", ["/bin/mv", "/Applications/Sonda Renomeado.app", d + "/tirado.app"])
    add("servico: tirar o aplicativo (sem renomear)", ["/bin/mv", app, d + "/tirado2.app"])
    add("servico: apagar o aplicativo", ["/bin/rm", "-rf", d + "/tirado.app"], 120)
    add("servico: sobrou?", ["/bin/ls", "/Applications"])
add("servico: arquivos de recibos", ["/usr/sbin/pkgutil", "--pkgs"])
add("servico: administrador por um tempo (entra)", ["/usr/sbin/dseditgroup", "-o", "edit", "-a", "comum", "-t", "user", "admin"])
add("servico: grupo admin", ["/usr/bin/dscl", ".", "-read", "/Groups/admin", "GroupMembership"])
add("servico: e administrador?", ["/usr/sbin/dseditgroup", "-o", "checkmember", "-m", "comum", "admin"])
add("servico: administrador por um tempo (sai)", ["/usr/sbin/dseditgroup", "-o", "edit", "-d", "comum", "-t", "user", "admin"])
add("servico: e administrador? (depois)", ["/usr/sbin/dseditgroup", "-o", "checkmember", "-m", "comum", "admin"])
add("servico: grupo admin (depois)", ["/usr/bin/dscl", ".", "-read", "/Groups/admin", "GroupMembership"])
add("servico: trocar a senha sabendo a antiga", ["/usr/bin/dscl", ".", "-passwd", "/Users/labadmin", "Sonda-1234-abcd", "Sonda-9999-wxyz"])
add("servico: a senha nova vale?", ["/usr/bin/dscl", ".", "-authonly", "labadmin", "Sonda-9999-wxyz"])
add("servico: a senha antiga vale?", ["/usr/bin/dscl", ".", "-authonly", "labadmin", "Sonda-1234-abcd"])
add("servico: token labadmin", ["/usr/sbin/sysadminctl", "-secureTokenStatus", "labadmin"])
add("servico: fdesetup adiado", ["/usr/bin/fdesetup", "enable", "-defer", "/var/root/sonda-fv.plist", "-forceatlogin", "0", "-dontaskatlogout"])
add("servico: fdesetup estado", ["/usr/bin/fdesetup", "status", "-extended"])
add("servico: fdesetup showdeferralinfo", ["/usr/bin/fdesetup", "showdeferralinfo"])
add("servico: fdesetup desfaz", ["/usr/bin/fdesetup", "disable"])
add("servico: acordar na janela", ["/usr/bin/pmset", "schedule", "wake", "12/30/2026 03:00:00", "com.patchd.sonda"])
add("servico: agenda de energia", ["/usr/bin/pmset", "-g", "sched"])
add("servico: desfaz a agenda", ["/usr/bin/pmset", "schedule", "cancel", "wake", "12/30/2026 03:00:00", "com.patchd.sonda"])
add("servico: agenda de energia (depois)", ["/usr/bin/pmset", "-g", "sched"])
for k in ["AutomaticCheckEnabled", "AutomaticDownload", "AutomaticallyInstallMacOSUpdates", "ConfigDataInstall", "CriticalUpdateInstall"]:
    add("servico: preferencia " + k, ["/usr/bin/defaults", "write", "/Library/Preferences/com.apple.SoftwareUpdate", k, "-bool", "true"])
add("servico: preferencias depois", ["/usr/bin/plutil", "-p", "/Library/Preferences/com.apple.SoftwareUpdate.plist"])
add("servico: agenda depois", [su, "--schedule"])
add("servico: reiniciar o softwareupdated", ["/bin/launchctl", "kickstart", "-k", "system/com.apple.softwareupdated"])
add("servico: abrir a Atualizacao de Software na sessao", ["/bin/launchctl", "asuser", "501", "/usr/bin/sudo", "-u", "#501", "/usr/bin/open", "x-apple.systempreferences:com.apple.Software-Update-Settings.extension"])
add("servico: espera", ["/bin/sleep", "12"])
if label:
    add("servico: so baixar", [su, "--download", label], 1200)
    add("servico: instalar sem credencial", [su, "--install", label], 240)
    add("servico: instalar com a senha errada", [su, "--install", label, "--user", "labadmin", "--stdinpass"], 240, "senha-errada\n")
    add("servico: instalar com a senha certa de conta sem token", [su, "--install", label, "--user", "labadmin", "--stdinpass"], 240, "Sonda-9999-wxyz\n")
add("servico: lista no fim", [su, "--list"], 300)
json.dump(c, open(d + "/comandos.json", "w"))
PY
cat > "$D/com.patchd.sonda.plist" <<PL
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict><key>Label</key><string>com.patchd.sonda</string>
<key>ProgramArguments</key><array><string>/usr/local/sbin/patchd-sonda</string><string>$D</string></array>
<key>RunAtLoad</key><true/></dict></plist>
PL
sudo -n mkdir -p /usr/local/sbin; sudo -n cp "$D/sonda" /usr/local/sbin/patchd-sonda; sudo -n chown root:wheel /usr/local/sbin/patchd-sonda
sudo -n cp "$D/com.patchd.sonda.plist" /Library/LaunchDaemons/; sudo -n chown root:wheel /Library/LaunchDaemons/com.patchd.sonda.plist
sudo -n launchctl bootstrap system /Library/LaunchDaemons/com.patchd.sonda.plist; echo "servico: $?"
foto() { screencapture -x "$D/$1.png" 2>&1; sips -s format jpeg -s formatOptions 45 -Z 1100 "$D/$1.png" --out "$D/$1.jpg" >/dev/null 2>&1; echo "::group::foto $1"; echo "FOTO-INICIO $1"; base64 -i "$D/$1.jpg"; echo "FOTO-FIM $1"; echo "::endgroup::"; }
fotografou=0
for i in $(seq 1 200); do
  sleep 8
  if [ $fotografou = 0 ] && grep -q "^### servico: abrir a Atualizacao" "$D/daemon.log" 2>/dev/null; then sleep 9; foto ajustes; fotografou=1; fi
  grep -q '^FIM$' "$D/daemon.log" 2>/dev/null && break
done
echo "::group::SERVICO"; cat "$D/daemon.log"; echo "::endgroup::"
sec "btm" bash -c "sudo -n sfltool dumpbtm 2>/dev/null | grep -B4 -A14 -i patchd | head -60"
sec "install.log" bash -c "sudo -n tail -60 /var/log/install.log"

# Por último, bloquear a tela a partir da sessão da pessoa (sem Acessibilidade).
MAX=3000 sec "antes de bloquear" bash -c "ioreg -n Root -d1 -a | plutil -p - | grep -i -E 'lock|OnConsole|UserName'"
sec "bloquear" sudo -n launchctl asuser 501 sudo -u '#501' osascript -l JavaScript -e "$JXA"
sleep 4
MAX=3000 sec "depois de bloquear" bash -c "ioreg -n Root -d1 -a | plutil -p - | grep -i -E 'lock|OnConsole|UserName'"
foto bloqueada
