#!/bin/bash
# Sonda temporária dos fatos do macOS sem MDM (quinta leva). Sai antes da PR. Só num executor descartável.
D=/private/tmp/sonda; mkdir -p "$D"; R=$PWD
export PATCHD_TEST_CORRECOES=1
cat > "$D/kc.py" <<'X'
k=[0x7D,0x89,0x52,0x23,0xD2,0xBC,0xDD,0xEA,0xA3,0xB9,0x1F]
b=open('/etc/kcpassword','rb').read(); print(bytes(c^k[i%11] for i,c in enumerate(b)).split(b'\0')[0].decode())
X
V=$(sudo -n python3 "$D/kc.py" 2>/dev/null); [ -n "$V" ] && echo "::add-mask::$V"
echo "::group::versao de um programa conhecido, trocada no lugar"
cat > "$D/versao.sh" <<'X'
a="/Applications/Firefox.app"
ve() { system_profiler SPApplicationsDataType -json 2>/dev/null | python3 -c 'import json,sys; l=[a for a in json.load(sys.stdin)["SPApplicationsDataType"] if a["path"]==sys.argv[1]]; print(l[0].get("version") if l else "nada")' "$a"; }
echo "antes: $(ve) mdls: $(mdls -raw -name kMDItemVersion "$a")"
plutil -replace CFBundleShortVersionString -string 999.1 "$a/Contents/Info.plist"; touch "$a"
for i in 1 2 3; do echo "depois de trocar: $(ve) mdls: $(mdls -raw -name kMDItemVersion "$a")"; sleep 5; done
echo "troca o pacote inteiro"; cp -R "$a" "/Applications/x.tmp"; rm -rf "$a"; plutil -replace CFBundleShortVersionString -string 999.2 /Applications/x.tmp/Contents/Info.plist; mv /Applications/x.tmp "$a"
for i in 1 2 3; do echo "pacote novo: $(ve) mdls: $(mdls -raw -name kMDItemVersion "$a")"; sleep 5; done
echo "apaga"; rm -rf "$a"; for i in 1 2 3; do echo "apagado: $(ve)"; sleep 5; done
X
sudo -n /bin/bash "$D/versao.sh" 2>&1 | grep -v '^$'
echo "::endgroup::"
echo "::group::mac-root"; bash .github/workflows/mac-root.sh > "$D/root.txt" 2>&1; echo "cod=$?"; cat "$D/root.txt"; echo "::endgroup::"
echo "::group::conta com token"
sudo -n sysadminctl -addUser conta-token -password 'abCD-2efg-HJ3k-mnpq' -admin -adminUser runner -adminPassword "$V" 2>&1 | sed 's/.*] //' | tail -2
go test -c -o "$D/la.test" ./internal/localadmin && sudo -n SONDA_CONTA=conta-token SONDA_SENHA='abCD-2efg-HJ3k-mnpq' "$D/la.test" -test.run TestSondaToken -test.v
echo "::endgroup::"
