#!/bin/bash
# Fatos para a TI cuidar de um Mac de longe: o MDM em que ele está, os nomes em português e o certificado da instituição. Só num
# executor descartável.
D=/private/tmp/preparo; mkdir -p "$D"
echo "### o .pkg, como root"; go test -c -o "$D/t" ./internal/macpkg && sudo -n env PATCHD_TEST_CORRECOES=1 "$D/t" -test.v -test.run DeVerdade 2>&1 | grep -v "^    macpkg.*installer: \|^        installer: Pack"
echo "### o MDM"; profiles status -type enrollment; echo "saida $?"; sudo -n profiles status -type enrollment; echo "saida $?"; sudo -n profiles list 2>&1 | head -5
echo "### os nomes em português"
python3 - <<'Y'
import plistlib, pathlib, re
quer = re.compile(r'^(Open Anyway|Remote Login|Users & Groups|Users and Groups|Standard|Login Items & Extensions|Full Disk Access|Allow full disk access.*|Set up as New.*|Not Now|Turn On FileVault.*|App Management|Allow in the Background)$')
raizes = ['/System/Library/ExtensionKit/Extensions', '/System/Library/PreferencePanes', '/System/Applications/System Settings.app', '/System/Library/CoreServices/Setup Assistant.app', '/System/Library/PrivateFrameworks/SystemSettings.framework']
visto = set()
for r in raizes:
    for f in pathlib.Path(r).rglob('*.loctable'):
        try: t = plistlib.loads(f.read_bytes())
        except Exception: continue
        en, pt = t.get('en') or {}, t.get('pt_BR') or t.get('pt') or {}
        for k, v in en.items():
            if isinstance(v, str) and quer.match(v.strip()) and isinstance(pt.get(k), str) and (v, pt[k]) not in visto:
                visto.add((v, pt[k])); print(' ', v, '=>', pt[k], '|', f.parts[-4] if len(f.parts) > 4 else f.name)
Y
echo "### o certificado da instituição, por um serviço do root"
openssl req -x509 -newkey rsa:2048 -nodes -keyout "$D/k.pem" -out "$D/ca.pem" -days 30 -subj "/CN=CA de teste do patchd" -addext "basicConstraints=critical,CA:TRUE" 2>/dev/null
openssl req -newkey rsa:2048 -nodes -keyout "$D/sk.pem" -out "$D/s.csr" -subj "/CN=teste.exemplo.local" 2>/dev/null
printf 'subjectAltName=DNS:teste.exemplo.local\nextendedKeyUsage=serverAuth\nbasicConstraints=CA:FALSE\n' > "$D/ext"; openssl x509 -req -in "$D/s.csr" -CA "$D/ca.pem" -CAkey "$D/k.pem" -CAcreateserial -days 20 -extfile "$D/ext" -out "$D/s.pem" 2>/dev/null
cat > "$D/cert.sh" <<'Y'
#!/bin/bash
D=/private/tmp/preparo
confia() { security verify-cert -c $D/s.pem -p ssl -n teste.exemplo.local 2>&1 | tail -1; }
{ echo "antes: $(confia)"
echo "-- direto"; security add-trusted-cert -d -r trustRoot -k /Library/Keychains/System.keychain $D/ca.pem 2>&1; echo "saida $?"; echo "depois: $(confia)"
echo "-- o direito, como está"; security authorizationdb read com.apple.trust-settings.admin 2>&1 | head -40
security authorizationdb read com.apple.trust-settings.admin > $D/antes.plist 2>/dev/null
echo "-- com o direito aberto por um instante"; security authorizationdb write com.apple.trust-settings.admin allow 2>&1; security add-trusted-cert -d -r trustRoot -k /Library/Keychains/System.keychain $D/ca.pem 2>&1; echo "saida $?"; echo "depois: $(confia)"
security authorizationdb write com.apple.trust-settings.admin < $D/antes.plist 2>&1; security authorizationdb read com.apple.trust-settings.admin 2>/dev/null | diff - $D/antes.plist > /dev/null && echo "o direito voltou como era"
security dump-trust-settings -d 2>&1 | head -12
echo "-- tirar"; security remove-trusted-cert -d $D/ca.pem 2>&1; echo "saida $?"; security delete-certificate -c "CA de teste do patchd" /Library/Keychains/System.keychain 2>&1; echo "no fim: $(confia)"
echo FIM; } > $D/cert.txt 2>&1
Y
chmod +x "$D/cert.sh"; cat > "$D/c.plist" <<Y
<?xml version="1.0" encoding="UTF-8"?><plist version="1.0"><dict><key>Label</key><string>com.exemplo.cert</string><key>ProgramArguments</key><array><string>$D/cert.sh</string></array><key>RunAtLoad</key><true/></dict></plist>
Y
sudo -n cp "$D/c.plist" /Library/LaunchDaemons/com.exemplo.cert.plist; sudo -n launchctl bootstrap system /Library/LaunchDaemons/com.exemplo.cert.plist
for i in $(seq 90); do grep -q FIM "$D/cert.txt" 2>/dev/null && break; sleep 1; done; cat "$D/cert.txt"
echo "### quem usa o Mac, sem administrador, vê o mesmo"; security verify-cert -c "$D/s.pem" -p ssl -n teste.exemplo.local 2>&1 | tail -1
