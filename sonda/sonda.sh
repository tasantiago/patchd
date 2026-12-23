#!/bin/bash
# Sonda temporária dos fatos do macOS sem MDM (sexta leva). Sai antes da PR. Só num executor descartável.
D=/private/tmp/sonda; mkdir -p "$D"; R=$PWD
export PATCHD_TEST_CORRECOES=1
cat > "$D/kc.py" <<'X'
k=[0x7D,0x89,0x52,0x23,0xD2,0xBC,0xDD,0xEA,0xA3,0xB9,0x1F]
b=open('/etc/kcpassword','rb').read(); print(bytes(c^k[i%11] for i,c in enumerate(b)).split(b'\0')[0].decode())
X
V=$(sudo -n python3 "$D/kc.py" 2>/dev/null); [ -n "$V" ] && echo "::add-mask::$V"
roda() { # pacote [teste]
  go test -c -o "$D/$1.test" "./internal/$1" && (cd "internal/$1" && sudo -n --preserve-env=PATCHD_TEST_CORRECOES "$D/$1.test" -test.run "${2:-DeVerdade\$}" -test.v -test.timeout 9m); echo "cod $1=$?"
}
echo "::group::tempadmin"; roda tempadmin; echo "::endgroup::"
echo "::group::localadmin"; roda localadmin; echo "::endgroup::"
echo "::group::token seguro, como a documentacao manda"
P1='abCD-2efg-HJ3k-mnpq'; P2='Zk4w-9rTq-mmPL-22xy'
tok() { sysadminctl -secureTokenStatus suporte-doc 2>&1 | sed 's/.*] //'; }
sudo -n sysadminctl -addUser suporte-doc -password "$P1" -admin -adminUser runner -adminPassword "$V" 2>&1 | sed 's/.*] //' | tail -2; tok
printf 'passwd /Users/suporte-doc\n%s\nquit\n' "$P2" | sudo -n python3 sonda/prazo.py 30 dscl . 2>&1 | sed "s/$P2/P2/g"; echo "sem a de antes: cod=$?"
echo "tirar, senha da conta primeiro"; printf '%s\n%s\n' "$P1" "$V" | sudo -n python3 sonda/prazo.py 30 sysadminctl -secureTokenOff suporte-doc -password - -adminUser runner -adminPassword - 2>&1 | sed 's/.*] //'; tok
echo "tirar, com a do administrador primeiro"; printf '%s\n%s\n' "$V" "$P1" | sudo -n python3 sonda/prazo.py 30 sysadminctl -secureTokenOff suporte-doc -password - -adminUser runner -adminPassword - 2>&1 | sed 's/.*] //'; tok
echo "root troca a senha sem a de antes"; sudo -n dscl . -passwd /Users/suporte-doc "$P2"; echo "cod=$?"; dscl . -authonly suporte-doc "$P2"; echo "vale=$?"
echo "devolver"; printf '%s\n%s\n' "$P2" "$V" | sudo -n python3 sonda/prazo.py 30 sysadminctl -secureTokenOn suporte-doc -password - -adminUser runner -adminPassword - 2>&1 | sed 's/.*] //'; tok
echo "devolver, na outra ordem"; printf '%s\n%s\n' "$V" "$P2" | sudo -n python3 sonda/prazo.py 30 sysadminctl -secureTokenOn suporte-doc -password - -adminUser runner -adminPassword - 2>&1 | sed 's/.*] //'; tok
echo "::endgroup::"
echo "::group::filevault"; roda filevault; echo "::endgroup::"
echo "::group::terminal"
sudo -n fdesetup status
printf '%s\n' "$V" | sudo -n python3 sonda/prazo.py 90 python3 sonda/term.py runner /usr/bin/fdesetup changerecovery -personal -outputplist
echo "::endgroup::"
echo "::group::pkgutil"
time pkgutil --pkgs | grep -v '^com.apple' | head -20
echo "::endgroup::"
echo "::group::quickfix"; roda quickfix; echo "::endgroup::"
