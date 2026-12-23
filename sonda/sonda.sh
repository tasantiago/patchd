#!/bin/bash
# Sonda temporária dos fatos do macOS sem MDM (segunda leva). Sai antes da PR. Só num executor descartável.
D=/private/tmp/sonda; mkdir -p "$D"
t() { perl -e 'alarm shift; exec @ARGV or exit 127' "$@"; }
sec() { local n="$1"; shift; echo "::group::$n"; echo "\$ $*"; local s=$SECONDS; t "${LIM:-60}" "$@" </dev/null 2>&1 | head -c "${MAX:-9000}"; echo; echo "[$((SECONDS-s)) s]"; echo "::endgroup::"; }
sec "versao" sw_vers
MAX=60000 LIM=400 sec "textos em portugues" python3 sonda/textos.py
sec "sip" csrutil status
sec "recibos: chrome" pkgutil --file-info "/Applications/Google Chrome.app"
sec "recibos: edge" pkgutil --file-info "/Applications/Microsoft Edge.app"
sec "recibos: pacotes" bash -c "pkgutil --pkgs | grep -v '^com.apple' | head -40"
sec "recibo: arquivos do edge" bash -c "pkgutil --files com.microsoft.edgemac 2>/dev/null | head -20; pkgutil --pkg-info com.microsoft.edgemac"
sec "servicos de terceiros" bash -c "ls -la /Library/LaunchDaemons /Library/LaunchAgents; for f in /Library/LaunchDaemons/*.plist /Library/LaunchAgents/*.plist; do echo \"== \$f\"; plutil -p \"\$f\" | grep -E 'Label|Program|=> \"/' | head -6; done"
sec "lsappinfo" bash -c "lsappinfo list | head -40"
sec "ps com caminho" bash -c "ps -axo pid=,user=,comm= | grep -i '/Applications/' | head"

sudo -n sysadminctl -addUser labadmin -fullName "Lab Admin" -password 'Sonda-1234-abcd' -admin 2>&1 | tail -3
printf 'Sonda-7777-aaaa\n' | sudo -n sysadminctl -addUser labstdin -fullName "Lab Stdin" -password - 2>&1 | tail -5
echo "autentica pela entrada: "; dscl . -authonly labstdin 'Sonda-7777-aaaa'; echo "codigo $?"
open -a TextEdit; open -a Calculator; sleep 6

go build -o "$D/sonda" ./sonda || exit 1
DNSS=$(scutil --dns | awk '/nameserver/{print $3}' | sort -u | tr '\n' ' '); echo "dns: $DNSS"
python3 - "$D" "$DNSS" <<'PY'
import json, sys
d, dns = sys.argv[1], sys.argv[2].split()
c = []
def add(nome, args, seg=60, stdin=""): c.append(dict(nome=nome, args=args, seg=seg, stdin=stdin))
def sh(nome, s, seg=60, stdin=""): add(nome, ["/bin/bash", "-c", s], seg, stdin)
od = open("sonda/od.js").read()
def troca(conta, antiga, nova): return "const CONTA=%s, ANTIGA=%s, NOVA=%s;\n" % (json.dumps(conta), json.dumps(antiga), json.dumps(nova)) + od
add("senha: OpenDirectory com a antiga", ["/usr/bin/osascript", "-l", "JavaScript", "-"], 60, troca("labadmin", "Sonda-1234-abcd", "Sonda-2222-bbbb"))
add("senha: OpenDirectory com a antiga errada", ["/usr/bin/osascript", "-l", "JavaScript", "-"], 60, troca("labadmin", "errada", "Sonda-3333-cccc"))
add("senha: OpenDirectory sem a antiga", ["/usr/bin/osascript", "-l", "JavaScript", "-"], 60, troca("labadmin", None, "Sonda-4444-dddd"))
add("senha: a de agora", ["/usr/bin/dscl", ".", "-authonly", "labadmin", "Sonda-4444-dddd"])
add("senha: dscl pela entrada", ["/usr/bin/dscl", "."], 30, "passwd /Users/labadmin Sonda-4444-dddd Sonda-5555-eeee\nquit\n")
add("senha: vale a do dscl pela entrada?", ["/usr/bin/dscl", ".", "-authonly", "labadmin", "Sonda-5555-eeee"])
sh("senha: chaveiro e politica", "pwpolicy -u labadmin -authentication-allowed; sysadminctl -secureTokenStatus labadmin 2>&1; dscl . -read /Users/labadmin AuthenticationAuthority accountPolicyData 2>&1 | head -30")
sh("contas: escondida", "dscl . -create /Users/labadmin IsHidden 1; dscl . -read /Users/labadmin IsHidden UniqueID GeneratedUID")
sh("contas: lista com uid", "dscl . -list /Users UniqueID | awk '$2>=500'; dscl . -read /Groups/admin GroupMembership GroupMembers")
# FileVault adiado: liga, mostra, desfaz e mostra de novo.
sh("fv: adiado", "mkdir -p /var/root/fv; fdesetup enable -defer /var/root/fv/chave.plist -forceatlogin 3 -dontaskatlogout; echo cod=$?; fdesetup status -extended; fdesetup showdeferralinfo; echo cod=$?; ls -la /var/root/fv")
sh("fv: de novo por cima", "fdesetup enable -defer /var/root/fv/chave.plist -forceatlogin 0 -dontaskatlogout; echo cod=$?; fdesetup showdeferralinfo")
sh("fv: desfaz", "fdesetup disable; echo cod=$?; fdesetup status -extended; fdesetup showdeferralinfo; echo cod=$?; ls -la /Library/Preferences/com.apple.fdesetup.plist /var/db/ 2>/dev/null | grep -i -E 'fde|filevault'")
sh("fv: chave", "fdesetup haspersonalrecoverykey; fdesetup hasinstitutionalrecoverykey; fdesetup isactive; echo cod=$?")
# Reinicio marcado e cancelado.
sh("reinicio: marca", "/sbin/shutdown -r +40 'patchd: teste' </dev/null >/tmp/shut.log 2>&1; echo cod=$?; cat /tmp/shut.log; sleep 1; ps -axo pid,ppid,user,command | grep '[s]hutdown'")
sh("reinicio: cancela", "/usr/bin/pkill -x shutdown; echo cod=$?; sleep 1; ps -axo pid,command | grep -c '[s]hutdown -r'; ls -la /etc/nologin /var/run/nologin 2>&1")
# Fechar um programa com educacao, da sessao da pessoa.
fe = open("sonda/fechar.js").read()
for i in ["com.apple.calculator", "com.apple.TextEdit"]:
    add("fechar: " + i, ["/bin/launchctl", "asuser", "501", "/usr/bin/sudo", "-u", "#501", "/usr/bin/osascript", "-l", "JavaScript", "-"], 60, "const ID=%s;\n" % json.dumps(i) + fe)
sh("fechar: sobrou?", "sleep 3; ps -axo pid=,comm= | grep -E 'Calculator|TextEdit'; echo fim")
# pf: a ancora com.apple/* ja esta na configuracao da Apple; a nossa entra embaixo dela, sem mexer em arquivo.
serv = "8.8.8.8"
r = ["pass quick on lo0 all"]
r += ["pass out quick proto tcp from any to %s port 443 flags any" % serv, "pass in quick proto tcp from %s port 443 to any flags any" % serv]
for x in dns:
    fam = "inet6" if ":" in x else "inet"
    r.append("pass quick %s proto { tcp udp } from any to %s port 53" % (fam, x))
r += ["pass quick proto udp from any port 68 to any port 67", "pass quick proto udp from any port 67 to any port 68", "pass quick proto udp from any port 546 to any port 547", "pass quick proto udp from any port 547 to any port 546",
      "pass quick inet proto icmp all", "pass quick inet6 proto icmp6 all", "block return out quick all", "block drop in quick all"]
open(d + "/pf.rules", "w").write("\n".join(r) + "\n")
sh("pf: antes", "pfctl -s info 2>&1 | head -5; pfctl -sr 2>&1; pfctl -s References 2>&1 | head")
sh("pf: confere a sintaxe", "pfctl -a com.apple/patchd -n -f %s/pf.rules; echo cod=$?" % d)
sh("pf: isola, prova e solta", r"""
exec 9<>/dev/tcp/1.1.1.1/80 && echo "conexao aberta antes"
nc -z -G 4 1.1.1.1 443; echo "antes 1.1.1.1 cod=$?"; nc -z -G 4 8.8.8.8 443; echo "antes 8.8.8.8 cod=$?"
pfctl -a com.apple/patchd -f %s/pf.rules; echo "carrega cod=$?"
pfctl -E > /tmp/pf.tok 2>&1; echo "liga cod=$?"; cat /tmp/pf.tok
pfctl -F states 2>&1
s=$(date +%%s); nc -z -G 4 1.1.1.1 443; echo "isolado 1.1.1.1 cod=$? em $(( $(date +%%s)-s )) s"
s=$(date +%%s); nc -z -G 4 8.8.8.8 443; echo "isolado 8.8.8.8 cod=$? em $(( $(date +%%s)-s )) s"
printf 'HEAD / HTTP/1.0\r\n\r\n' >&9; read -t 4 -u 9 l; echo "conexao antiga: cod=$? '$l'"
python3 - <<'X'
import socket
for h, p in (("1.1.1.1", 443), ("8.8.8.8", 443), ("8.8.8.8", 53)):
    s = socket.socket(); s.settimeout(4)
    try: s.connect((h, p)); print(h, p, "passa")
    except OSError as e: print(h, p, "nao passa", type(e).__name__, e.errno, e)
u = socket.socket(socket.AF_INET, socket.SOCK_DGRAM)
try: u.sendto(b"x", ("1.1.1.1", 9)); print("udp enviado sem erro")
except OSError as e: print("udp", type(e).__name__, e.errno, e)
X
dscacheutil -q host -a name github.com | head -3; echo "dns cod=$?"
nc -z -G 3 127.0.0.1 22; echo "laco cod=$?"
pfctl -a com.apple/patchd -sr | head -40
pfctl -s info 2>&1 | head -3; pfctl -s References 2>&1 | head
pfctl -a com.apple/patchd -F rules 2>&1; tok=$(sed -n 's/^Token : *//p' /tmp/pf.tok); pfctl -X "$tok"; echo "solta cod=$?"
pfctl -s info 2>&1 | head -2
nc -z -G 4 1.1.1.1 443; echo "depois 1.1.1.1 cod=$?"
""" % d, 90)
sh("pf: o servico da Apple", "plutil -p /System/Library/LaunchDaemons/com.apple.pfctl.plist; ls -la /etc/pf.anchors")
# Desinstalar: o que o macOS deixa o servico fazer.
sh("remover: programa e recibo", "du -sh '/Applications/Microsoft Edge.app'; rm -rf '/Applications/Microsoft Edge.app'; echo cod=$?; ls -d '/Applications/Microsoft Edge.app'; pkgutil --forget com.microsoft.edgemac; echo cod=$?")
sh("remover: servicos do programa", "ls /Library/LaunchDaemons | grep -i edge; launchctl print system/com.microsoft.EdgeUpdater.system 2>&1 | head -5")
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
for i in $(seq 1 90); do sleep 4; grep -q '^FIM$' "$D/daemon.log" 2>/dev/null && break; done
echo "::group::SERVICO"; cat "$D/daemon.log"; echo "::endgroup::"
