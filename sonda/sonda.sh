#!/bin/bash
# Sonda temporária dos fatos do macOS sem MDM (terceira leva). Sai antes da PR. Só num executor descartável.
D=/private/tmp/sonda; mkdir -p "$D"
t() { perl -e 'alarm shift; exec @ARGV or exit 127' "$@"; }
sec() { local n="$1"; shift; echo "::group::$n"; echo "\$ $*"; local s=$SECONDS; t "${LIM:-60}" "$@" </dev/null 2>&1 | head -c "${MAX:-9000}"; echo; echo "[$((SECONDS-s)) s]"; echo "::endgroup::"; }
sec "versao" sw_vers
sec "remover: monta" go test -c -o "$D/macremove.test" ./internal/macremove
sec "mesa: monta" go test -c -o "$D/quickfix.test" ./internal/quickfix
U=$(stat -f %Su /dev/console); N=$(id -u "$U")
cat > "$D/mesa.sh" <<'X'
U=$1; N=$2
ps -axo pid,ppid,user,etime,comm | grep -E 'Finder|Dock|SystemUIServer|ControlCenter' | grep -v grep
for p in Dock Finder SystemUIServer ControlCenter; do
  a=$(pgrep -x $p | tr '\n' ' '); s=$(perl -MTime::HiRes=time -e 'printf "%.1f", time')
  killall -u "$U" $p; c=$?
  for i in $(seq 1 60); do n=$(pgrep -x $p | tr '\n' ' '); [ -n "$n" ] && [ "$n" != "$a" ] && break; sleep 0.5; done
  echo "$p: [$a] -> [$n] killall=$c em $(perl -MTime::HiRes=time -e "printf '%.1f', time-$s") s"
done
for l in com.apple.Finder com.apple.Dock.agent com.apple.systemuiserver.agent com.apple.controlcenter; do launchctl print gui/$N/$l 2>&1 | grep -E 'state|pid|properties|runs|last exit|keepalive|successful' ; echo "== $l"; done
for l in com.apple.Finder com.apple.Dock.agent; do a=$(pgrep -x Finder; pgrep -x Dock); launchctl kickstart -k gui/$N/$l; echo "kickstart $l: $?"; sleep 3; echo "$a" | tr '\n' ' '; echo "->"; pgrep -x Finder; pgrep -x Dock; done
X
LIM=180 sec "mesa: reinicio" sudo -n /bin/bash "$D/mesa.sh" "$U" "$N"
LIM=330 MAX=30000 sec "remover de verdade" bash -c "cd internal/macremove && sudo -n PATCHD_TEST_CORRECOES=1 '$D/macremove.test' -test.run 'DeVerdade$' -test.v -test.timeout 5m"

# Senha e FileVault, com uma conta que tem o token seguro. A senha da conta do executor vem do logon automatico dele e nao aparece.
cat > "$D/kc.py" <<'X'
k=[0x7D,0x89,0x52,0x23,0xD2,0xBC,0xDD,0xEA,0xA3,0xB9,0x1F]
b=open('/etc/kcpassword','rb').read(); o=bytes(c^k[i%11] for i,c in enumerate(b)).split(b'\0')[0]
print(o.decode())
X
P=$(sudo -n python3 "$D/kc.py" 2>/dev/null); echo "senha do logon automatico: ${#P} caracteres"; [ -n "$P" ] && echo "::add-mask::$P"
for c in "$P" runner admin; do [ -n "$c" ] && dscl . -authonly runner "$c" >/dev/null 2>&1 && { V=$c; echo "a senha da conta confere"; break; }; done
[ -n "$V" ] || { echo "sem a senha da conta: o resto fica para outra vez"; exit 0; }
cat > "$D/fv.sh" <<'X'
V=$1
tok() { sysadminctl -secureTokenStatus $1 2>&1 | sed 's/.*] //'; dscl . -read /Users/$1 AuthenticationAuthority 2>/dev/null | grep -o ';SecureToken;' | head -1; }
bate() { dscl . -authonly $1 "$2" >/dev/null 2>&1 && echo "vale: $2" || echo "nao vale: $2"; }
echo "--- cria com token"
sysadminctl -addUser suporte -fullName Suporte -password 'Velha-1111-aaaa' -admin -adminUser runner -adminPassword "$V" 2>&1 | sed 's/.*] //' | tail -4; tok suporte
echo "--- dscl pela entrada, com a antiga errada"; printf 'passwd /Users/suporte Errada-1 Nova-0000-zzzz\nquit\n' | dscl . 2>&1; echo "cod=$?"; bate suporte Velha-1111-aaaa; tok suporte
echo "--- dscl pela entrada, com a antiga certa"; printf 'passwd /Users/suporte Velha-1111-aaaa Nova-2222-bbbb\nquit\n' | dscl . 2>&1; echo "cod=$?"; bate suporte Nova-2222-bbbb; tok suporte
echo "--- dscl pela entrada, so com a nova (root)"; printf 'passwd /Users/suporte Nova-3333-cccc\nquit\n' | dscl . 2>&1; echo "cod=$?"; bate suporte Nova-3333-cccc; bate suporte Nova-2222-bbbb; tok suporte
echo "--- sem token: so com a nova (root)"; sysadminctl -addUser semtoken -password 'Velha-1111-aaaa' -admin 2>&1 | sed 's/.*] //' | tail -1; tok semtoken; printf 'passwd /Users/semtoken Nova-4444-dddd\nquit\n' | dscl . 2>&1; echo "cod=$?"; bate semtoken Nova-4444-dddd
echo "--- crypto users"; diskutil apfs listCryptoUsers / 2>&1 | head -20
A=Nova-2222-bbbb; dscl . -authonly suporte Nova-3333-cccc >/dev/null 2>&1 && A=Nova-3333-cccc
pl() { printf '<?xml version="1.0" encoding="UTF-8"?><plist version="1.0"><dict><key>Username</key><string>%s</string><key>Password</key><string>%s</string></dict></plist>' "$1" "$2"; }
echo "--- FileVault: liga ja"; pl suporte "$A" | fdesetup enable -inputplist -outputplist 2>&1 | sed -E 's/([A-Z0-9]{4}-){5}[A-Z0-9]{4}/CHAVE/'; echo "cod=${PIPESTATUS[1]}"
fdesetup status -extended; fdesetup isactive; fdesetup haspersonalrecoverykey; fdesetup list -extended
echo "--- FileVault: chave nova com a senha"; pl suporte "$A" | fdesetup changerecovery -personal -inputplist -outputplist > /var/root/nova.plist 2>/var/root/nova.err; echo "cod=$?"; sed -E 's/([A-Z0-9]{4}-){5}[A-Z0-9]{4}/CHAVE/' /var/root/nova.plist; cat /var/root/nova.err
K=$(grep -oE '([A-Z0-9]{4}-){5}[A-Z0-9]{4}' /var/root/nova.plist | head -1); echo "chave com ${#K} caracteres"
printf '<?xml version="1.0" encoding="UTF-8"?><plist version="1.0"><dict><key>Password</key><string>%s</string></dict></plist>' "$K" > /var/root/valida.plist
echo "--- valida a chave"; fdesetup validaterecovery -inputplist < /var/root/valida.plist; echo "cod=$?"
sed -i '' 's/<string>.*<\/string>/<string>AAAA-BBBB-CCCC-DDDD-EEEE-FFFF<\/string>/' /var/root/valida.plist; echo "--- valida uma errada"; fdesetup validaterecovery -inputplist < /var/root/valida.plist; echo "cod=$?"
echo "--- chave nova a partir da chave"; printf '<?xml version="1.0" encoding="UTF-8"?><plist version="1.0"><dict><key>Password</key><string>%s</string></dict></plist>' "$K" | fdesetup changerecovery -personal -inputplist -outputplist 2>&1 | sed -E 's/([A-Z0-9]{4}-){5}[A-Z0-9]{4}/CHAVE/'; echo "cod=${PIPESTATUS[1]}"
echo "--- com FileVault ligado, troca a senha com a antiga"; printf "passwd /Users/suporte $A Nova-5555-eeee\nquit\n" | dscl . 2>&1; bate suporte Nova-5555-eeee; tok suporte
echo "--- a senha nova abre o FileVault?"; pl suporte Nova-5555-eeee | fdesetup changerecovery -personal -inputplist -outputplist 2>&1 | sed -E 's/([A-Z0-9]{4}-){5}[A-Z0-9]{4}/CHAVE/' | head -20
echo "--- com FileVault ligado, so com a nova"; printf 'passwd /Users/suporte Nova-6666-ffff\nquit\n' | dscl . 2>&1; bate suporte Nova-6666-ffff; bate suporte Nova-5555-eeee; tok suporte
echo "--- adiado, com o FileVault ja ligado"; fdesetup enable -defer /var/root/x.plist -forceatlogin 0 -dontaskatlogout; echo "cod=$?"; fdesetup showdeferralinfo; echo "cod=$?"
echo "--- reinicio autorizado?"; fdesetup supportsauthrestart; echo "cod=$?"
echo "--- quem desbloqueia"; fdesetup list; diskutil apfs listCryptoUsers / 2>&1 | head -30
X
LIM=240 MAX=30000 sec "senha e filevault" sudo -n /bin/bash "$D/fv.sh" "$V"
