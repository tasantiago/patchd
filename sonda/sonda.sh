#!/bin/bash
# Sonda temporária dos fatos do macOS sem MDM (quarta leva). Sai antes da PR. Só num executor descartável.
D=/private/tmp/sonda; mkdir -p "$D"; R=$PWD
for p in macremove quickfix tempadmin; do go test -c -o "$D/$p.test" ./internal/$p || exit 1; done
P=$R/sonda/prazo.py
sec() { local n="$1" l="$2"; shift 2; echo "::group::$n"; local s=$SECONDS; python3 "$P" "$l" "$@" > "$D/saida.txt" 2>&1 </dev/null; local c=$?; head -c 60000 "$D/saida.txt"; echo; echo "[cod=$c, $((SECONDS-s)) s]"; echo "::endgroup::"; }

cat > "$D/spot.sh" <<'X'
mdutil -s / ; mdutil -s /System/Volumes/Data
app="/Applications/Teste do indice.app"
monta() { d=$(mktemp -d); osacompile -o "$d/raiz/Teste do indice.app" -e 'return 1' 2>/dev/null || { mkdir -p "$d/raiz"; osacompile -o "$d/raiz/Teste do indice.app" -e 'return 1'; }
  plutil -replace CFBundleIdentifier -string com.exemplo.indice "$d/raiz/Teste do indice.app/Contents/Info.plist"; plutil -replace CFBundleShortVersionString -string $1 "$d/raiz/Teste do indice.app/Contents/Info.plist"
  codesign --force --deep -s - "$d/raiz/Teste do indice.app" 2>/dev/null; pkgbuild --root "$d/raiz" --install-location /Applications --identifier com.exemplo.indice.pkg --version $1 "$d/x.pkg" >/dev/null; rm -rf "$d/raiz"; installer -pkg "$d/x.pkg" -target / >/dev/null; }
ve() { system_profiler SPApplicationsDataType -json 2>/dev/null | python3 -c 'import json,sys; l=[a for a in json.load(sys.stdin)["SPApplicationsDataType"] if a["path"]==sys.argv[1]]; print(l[0].get("version") if l else "nada")' "$app"; }
espera() { t0=$SECONDS; for i in $(seq 1 12); do v=$(ve); echo "  +$((SECONDS-t0)) s: $v (mdls: $(mdls -raw -name kMDItemVersion "$app" 2>/dev/null))"; [ "$v" = "$1" ] && return; sleep 4; done; echo "  desisto"; }
echo "instala 1.0"; monta 1.0; espera 1.0
echo "atualiza por cima para 2.0"; monta 2.0; plutil -extract CFBundleShortVersionString raw -o - "$app/Contents/Info.plist"; espera 2.0
echo "apaga"; rm -rf "$app"; espera nada
X
sec "indice do spotlight" 200 sudo -n /bin/bash "$D/spot.sh"
sec "remover de verdade" 280 sudo -n PATCHD_TEST_CORRECOES=1 /bin/bash -c "cd '$R/internal/macremove' && '$D/macremove.test' -test.run 'DeVerdade$' -test.v -test.timeout 270s"
sec "admin temporario de verdade" 60 sudo -n PATCHD_TEST_CORRECOES=1 /bin/bash -c "cd '$R/internal/tempadmin' && '$D/tempadmin.test' -test.run 'DeVerdade$' -test.v"

cat > "$D/kc.py" <<'X'
k=[0x7D,0x89,0x52,0x23,0xD2,0xBC,0xDD,0xEA,0xA3,0xB9,0x1F]
b=open('/etc/kcpassword','rb').read(); print(bytes(c^k[i%11] for i,c in enumerate(b)).split(b'\0')[0].decode())
X
V=$(sudo -n python3 "$D/kc.py" 2>/dev/null); [ -n "$V" ] && echo "::add-mask::$V"
dscl . -authonly runner "$V" >/dev/null 2>&1 || { echo "sem a senha da conta"; exit 0; }
cat > "$D/fv.sh" <<'X'
V=$1; P=$2
r() { python3 "$P" "$@"; }
esconde() { sed -E 's/([A-Z0-9]{4}-){5}[A-Z0-9]{4}/CHAVE/g'; }
tok() { r 10 sysadminctl -secureTokenStatus $1 2>&1 | sed 's/.*] //'; dscl . -read /Users/$1 AuthenticationAuthority 2>/dev/null | grep -o ';SecureToken;' | head -1; }
bate() { r 10 dscl . -authonly $1 "$2" >/dev/null 2>&1 && echo "vale: $2" || echo "nao vale: $2"; }
ds() { printf "$1" | r 15 dscl . 2>&1; echo "cod=${PIPESTATUS[1]}"; }
echo "--- cria com token"
r 30 sysadminctl -addUser suporte -fullName Suporte -password 'Velha-1111-aaaa' -admin -adminUser runner -adminPassword "$V" 2>&1 | sed 's/.*] //' | tail -4; tok suporte; bate suporte Velha-1111-aaaa
echo "--- dscl pela entrada, com a antiga errada"; ds 'passwd /Users/suporte Errada-1 Nova-0000-zzzz\nquit\n'; bate suporte Velha-1111-aaaa; tok suporte
echo "--- dscl pela entrada, com a antiga certa"; ds 'passwd /Users/suporte Velha-1111-aaaa Nova-2222-bbbb\nquit\n'; bate suporte Nova-2222-bbbb; tok suporte
echo "--- dscl pela entrada, so com a nova (root)"; ds 'passwd /Users/suporte Nova-3333-cccc\nquit\n'; bate suporte Nova-3333-cccc; bate suporte Nova-2222-bbbb; tok suporte
echo "--- sem token: so com a nova (root)"; r 30 sysadminctl -addUser semtoken -password 'Velha-1111-aaaa' -admin 2>&1 | sed 's/.*] //' | tail -1; tok semtoken; ds 'passwd /Users/semtoken Nova-4444-dddd\nquit\n'; bate semtoken Nova-4444-dddd
echo "--- sem token: com a antiga"; ds 'passwd /Users/semtoken Nova-4444-dddd Nova-4545-dddd\nquit\n'; bate semtoken Nova-4545-dddd
A=Nova-2222-bbbb; dscl . -authonly suporte Nova-3333-cccc >/dev/null 2>&1 && A=Nova-3333-cccc
pl() { printf '<?xml version="1.0" encoding="UTF-8"?><plist version="1.0"><dict><key>Username</key><string>%s</string><key>Password</key><string>%s</string></dict></plist>' "$1" "$2"; }
echo "--- FileVault: liga ja"; pl suporte "$A" | r 60 fdesetup enable -inputplist -outputplist 2>&1 | esconde; echo "cod=${PIPESTATUS[1]}"
r 10 fdesetup status -extended; r 10 fdesetup isactive; r 10 fdesetup haspersonalrecoverykey; r 10 fdesetup list -extended
echo "--- FileVault: chave nova com a senha"; pl suporte "$A" | r 60 fdesetup changerecovery -personal -inputplist -outputplist > /var/root/nova.plist 2>/var/root/nova.err; echo "cod=${PIPESTATUS[1]}"; esconde < /var/root/nova.plist; cat /var/root/nova.err
K=$(grep -oE '([A-Z0-9]{4}-){5}[A-Z0-9]{4}' /var/root/nova.plist | head -1); echo "chave com ${#K} caracteres"
so() { printf '<?xml version="1.0" encoding="UTF-8"?><plist version="1.0"><dict><key>Password</key><string>%s</string></dict></plist>' "$1"; }
echo "--- valida a chave"; so "$K" | r 30 fdesetup validaterecovery -inputplist; echo "cod=${PIPESTATUS[1]}"
echo "--- valida uma errada"; so AAAA-BBBB-CCCC-DDDD-EEEE-FFFF | r 30 fdesetup validaterecovery -inputplist; echo "cod=${PIPESTATUS[1]}"
echo "--- chave nova a partir da chave"; so "$K" | r 60 fdesetup changerecovery -personal -inputplist -outputplist 2>&1 | esconde; echo "cod=${PIPESTATUS[1]}"
echo "--- com FileVault ligado, troca a senha com a antiga"; ds "passwd /Users/suporte $A Nova-5555-eeee\nquit\n"; bate suporte Nova-5555-eeee; tok suporte
echo "--- a senha nova abre o FileVault?"; pl suporte Nova-5555-eeee | r 60 fdesetup changerecovery -personal -inputplist -outputplist 2>&1 | esconde | head -20
echo "--- com FileVault ligado, so com a nova"; ds 'passwd /Users/suporte Nova-6666-ffff\nquit\n'; bate suporte Nova-6666-ffff; bate suporte Nova-5555-eeee; tok suporte
echo "--- adiado, com o FileVault ja ligado"; r 20 fdesetup enable -defer /var/root/x.plist -forceatlogin 0 -dontaskatlogout </dev/null; echo "cod=$?"; r 10 fdesetup showdeferralinfo; echo "cod=$?"
echo "--- reinicio autorizado?"; r 10 fdesetup supportsauthrestart; echo "cod=$?"
echo "--- quem desbloqueia"; r 10 fdesetup list; r 20 diskutil apfs listCryptoUsers / 2>&1 | head -30
X
sec "senha e filevault" 560 sudo -n /bin/bash "$D/fv.sh" "$V" "$P"
sec "mesa pelo teste de verdade" 120 sudo -n PATCHD_TEST_CORRECOES=1 /bin/bash -c "cd '$R/internal/quickfix' && '$D/quickfix.test' -test.run 'DeVerdade$' -test.v -test.timeout 110s"
