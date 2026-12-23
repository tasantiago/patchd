#!/bin/bash
# Sonda temporária dos fatos do macOS sem MDM (sétima leva). Sai antes da PR. Só num executor descartável.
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
echo "::group::isolate"; roda isolate; echo "::endgroup::"
echo "::group::pf cru"
cat > "$D/pf.sh" <<'X'
cat > /private/tmp/sonda/r.pf <<'Y'
pass quick on lo0 all
pass out quick inet proto tcp from any to 1.1.1.1 port = 443 flags any keep state
pass out quick inet proto { udp tcp } from any to 192.168.64.1 port = 53 keep state
block return out quick all
block drop in quick all
Y
pfctl -a com.apple/000.patchd -f - < /private/tmp/sonda/r.pf; echo "carrega=$?"
pfctl -E; echo "liga=$?"
nc -z -G 3 192.0.2.1 443; echo "nc=$?"
pfctl -a com.apple/000.patchd -vsr; echo "vsr=$?"
pfctl -a 'com.apple' -s Anchors; pfctl -s info | head -4; pfctl -s References
pfctl -a com.apple/000.patchd -F rules; echo "esvazia=$?"; pfctl -X 1; echo "ficha errada=$?"; pfctl -d; echo "desliga=$?"; pfctl -s info | head -3
X
sudo -n /bin/bash "$D/pf.sh" 2>&1 | grep -v ALTQ
echo "::endgroup::"
echo "::group::filevault"; roda filevault; sudo -n fdesetup status; echo "::endgroup::"
echo "::group::ferramentas"
which -a psql postgres initdb pg_ctl brew docker podman 2>/dev/null; ls /usr/local/opt /opt/homebrew/opt 2>/dev/null | grep -i postg; brew --version | head -1
sudo -n launchctl print system | grep -i "patchd" | head
echo "::endgroup::"
