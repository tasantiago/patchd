#!/bin/bash
# O DNS com o Mac isolado pelo pf: por onde o mDNSResponder pergunta. Só num executor descartável.
D=/private/tmp/dns; mkdir -p "$D"
passo() { echo; echo "### $* [$(date +%H:%M:%S)]"; }
passo "os servidores"; scutil --dns | head -40; networksetup -listallnetworkservices | head; ifconfig -l; netstat -rn -f inet | head -8
cat > "$D/lista.go" <<'Y'
package main
import ("fmt"; "github.com/tasantiago/patchd/internal/diag")
func main() { for _, d := range diag.DNSServers() { fmt.Println(d) } }
Y
mkdir -p sonda/listadns && cp "$D/lista.go" sonda/listadns/main.go && go build -o "$D/lista" ./sonda/listadns; "$D/lista" | tee "$D/servidores"
cat > "$D/res.go" <<'Y'
package main
import ("context"; "fmt"; "net"; "os"; "time")
func main() { for _, n := range os.Args[1:] { t := time.Now(); c, f := context.WithTimeout(context.Background(), 12*time.Second); a, err := net.DefaultResolver.LookupNetIP(c, "ip", n); f(); fmt.Println("  resolver:", n, a, err, time.Since(t).Round(time.Millisecond)) } }
Y
mkdir -p sonda/resolve && cp "$D/res.go" sonda/resolve/main.go && go build -o "$D/res" ./sonda/resolve
passo "solto"; "$D/res" github.com www.apple.com pypi.org; for s in $(cat "$D/servidores"); do dig +time=3 +tries=1 +short @"$s" crates.io | head -2 | sed "s/^/  dig @$s: /"; done
A=com.apple/000.patchd
regras() { # extra
  echo "pass quick on lo0 all"
  for s in $(cat "$D/servidores"); do f=inet; case $s in *:*) f=inet6;; esac; echo "pass out quick $f proto { udp tcp } from any to $s port = 53 keep state"; done
  [ -n "$1" ] && echo "$1"
  printf '%s\n' 'pass out quick proto udp from any port = 68 to any port = 67 keep state' 'pass in quick proto udp from any port = 67 to any port = 68 keep state' 'pass quick inet proto icmp all' 'pass quick inet6 proto ipv6-icmp all' 'block return out log quick all' 'block drop in log quick all'
}
isola() { regras "$1" | sudo -n pfctl -a $A -f - 2>&1 | grep -v "^No ALTQ\|^ALTQ" | head -3; T=$(sudo -n pfctl -E 2>&1 | sed -n 's/.*Token : //p'); sudo -n pfctl -F states > /dev/null 2>&1; }
solta() { sudo -n pfctl -a $A -F rules > /dev/null 2>&1; sudo -n pfctl -X "$T" > /dev/null 2>&1; }
limpa() { sudo -n dscacheutil -flushcache; sudo -n killall -HUP mDNSResponder; sleep 1; }
sudo -n ifconfig pflog0 create 2>/dev/null
for modo in "" ; do
  passo "isolado, sem o cache"
  limpa; sudo -n tcpdump -l -n -e -tttt -i pflog0 > "$D/barrado.txt" 2> /dev/null & sleep 1
  isola "$modo"
  "$D/res" github.com crates.io rubygems.org
  for s in $(cat "$D/servidores"); do dig +time=3 +tries=1 +short @"$s" hex.pm | head -2 | sed "s/^/  dig @$s: /"; done
  sudo -n pfctl -a $A -vsr 2>/dev/null | grep -A1 "port = \(53\|domain\)\|^block" | cut -c1-200
  solta; sudo -n killall tcpdump 2>/dev/null; sleep 1
done
passo "o que foi barrado"; sed -E 's/^[0-9-]+ //' "$D/barrado.txt" | awk '{$1=""; print}' | sed -E 's/\.[0-9]+ > / > /' | sort | uniq -c | sort -rn | cut -c1-220 | head -40
passo "solto de novo"; limpa; "$D/res" github.com npmjs.com; sudo -n pfctl -s info 2>/dev/null | head -1
passo "o registro do mDNSResponder"; sudo -n log show --last 3m --predicate 'process == "mDNSResponder"' --style compact 2>/dev/null | grep -i "ddr\|dot\|doh\|encrypt\|unresponsive\|server\|github" | cut -c1-260 | tail -40
