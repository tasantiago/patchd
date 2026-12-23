#!/bin/bash
# A identidade fixa do agente, conferida pelo macOS: o codesign, o tccd (quem guarda o Acesso Total ao Disco) e o runtime protegido.
# Só num executor descartável.
D=/private/tmp/ident; mkdir -p "$D"; sw_vers; csrutil status
echo "### o teste do pacote"; go test -count=1 -v -run 'DeVerdade|Identidade' ./internal/macsign 2>&1 | tail -20
go build -o "$D/assina" ./sonda/assina
cat > "$D/quem.c" <<'C'
#include <stdio.h>
#include <dlfcn.h>
#include <CoreFoundation/CoreFoundation.h>
#include <ApplicationServices/ApplicationServices.h>
typedef int (*preflight)(CFStringRef, CFDictionaryRef);
int main(int argc, char **argv) {
  FILE *f = argc > 1 ? fopen(argv[1], "a") : stdout;
  void *h = dlopen("/System/Library/PrivateFrameworks/TCC.framework/TCC", RTLD_NOW);
  preflight p = h ? (preflight)dlsym(h, "TCCAccessPreflight") : NULL;
  fprintf(f, "   %s: Acesso Total ao Disco=%s  Gerenciamento de Apps=%d  Acessibilidade=%d\n", VERSAO,
    !p ? "?" : p(CFSTR("kTCCServiceSystemPolicyAllFiles"), NULL) == 0 ? "SIM" : "nao", p ? p(CFSTR("kTCCServiceSystemPolicyAppBundles"), NULL) : -1, AXIsProcessTrusted());
  fclose(f);
  return 0;
}
C
for v in v1 v2; do clang -O1 -DVERSAO="\"$v\"" -Wl,-headerpad,0x400 -framework CoreFoundation -framework ApplicationServices -o "$D/$v" "$D/quem.c" || exit 1; done
R=$("$D/assina" chave-um "$D/v1" "$D/a1" patchd-agent); echo "requisito: $R"
"$D/assina" chave-um "$D/v2" "$D/a2" patchd-agent >/dev/null; "$D/assina" chave-dois "$D/v2" "$D/b2" patchd-agent
for v in v1 v2; do cp "$D/$v" "$D/s$v"; codesign -f -s - -i patchd-agent "$D/s$v" 2>&1; done
for x in a1 a2 b2 sv1 sv2; do codesign --verify --strict "$D/$x" && echo "$x: assinatura boa"; codesign -d -r- "$D/$x" 2>&1 | grep designated; done
P=/usr/local/sbin/patchd-quem; T="/Library/Application Support/com.apple.TCC/TCC.db"; sudo -n mkdir -p /usr/local/sbin
cat > "$D/q.plist" <<Y
<?xml version="1.0" encoding="UTF-8"?><plist version="1.0"><dict><key>Label</key><string>com.exemplo.quem</string><key>ProgramArguments</key><array><string>$P</string><string>$D/saida.txt</string></array><key>RunAtLoad</key><true/></dict></plist>
Y
sudo -n cp "$D/q.plist" /Library/LaunchDaemons/com.exemplo.quem.plist
roda() { # o programa, no lugar de sempre, como serviço do root
  sudo -n rm -f "$P" "$D/saida.txt"; sudo -n cp "$D/$1" "$P"; sudo -n chmod 755 "$P"
  sudo -n launchctl bootstrap system /Library/LaunchDaemons/com.exemplo.quem.plist; for i in $(seq 20); do [ -s "$D/saida.txt" ] && break; sleep 0.5; done
  echo " $2"; cat "$D/saida.txt" 2>/dev/null || echo "   (não rodou)"; sudo -n launchctl bootout system/com.exemplo.quem 2>/dev/null; sleep 1; }
da() { # a permissão, como os Ajustes a gravam: o caminho e o requisito do programa que está lá
  codesign -d -r- "$D/$1" 2>/dev/null | sed 's/^.*designated => //' | csreq -r- -b "$D/req.bin"; H=$(xxd -p "$D/req.bin" | tr -d '\n')
  for s in kTCCServiceSystemPolicyAllFiles kTCCServiceAccessibility; do sudo -n sqlite3 "$T" "INSERT OR REPLACE INTO access (service, client, client_type, auth_value, auth_reason, auth_version, csreq, indirect_object_identifier, flags) VALUES ('$s', '$P', 1, 2, 4, 1, X'$H', 'UNUSED', 0);" || echo "não gravou"; done; sudo -n killall tccd 2>/dev/null; sleep 1; }
tira() { sudo -n sqlite3 "$T" "DELETE FROM access WHERE client='$P';"; sudo -n killall tccd 2>/dev/null; sleep 1; }
echo "### sem permissão nenhuma"; tira; roda a1 "a v1"
echo "### com a identidade fixa: a permissão dada para a v1"; da a1
roda a1 "a v1"; roda a2 "a v2, assinada por nós"; roda b2 "a v2, assinada por outra chave"; roda sv2 "a v2, com a assinatura sem dono"; roda a2 "a v2 de novo"
echo "### como é hoje: a permissão dada para a v1 com a assinatura sem dono"; tira; da sv1; roda sv1 "a v1"; roda sv2 "a v2"
echo "### um executável do Go"; tira
cat > "$D/ola.go" <<'G'
package main

import "fmt"

func main() { fmt.Println("   oi") }
G
CGO_ENABLED=0 go build -ldflags "-s -w" -o "$D/ola" "$D/ola.go"; "$D/assina" chave-um "$D/ola" "$D/olaassinado" patchd-agent > /dev/null
printf '#include <unistd.h>\n__attribute__((constructor)) static void e(void) { write(1, "   >> biblioteca de fora entrou\\n", 32); }\n' > "$D/x.c"; cat "$D/x.c"; clang -dynamiclib -o "$D/x.dylib" "$D/x.c"
echo " sem a nossa assinatura"; DYLD_INSERT_LIBRARIES="$D/x.dylib" "$D/ola"; echo " com a nossa assinatura (runtime protegido)"; DYLD_INSERT_LIBRARIES="$D/x.dylib" "$D/olaassinado"
codesign -d --verbose=4 "$D/olaassinado" 2>&1 | head -20; spctl -a -vv "$D/olaassinado" 2>&1 | head -3
sudo -n rm -f /Library/LaunchDaemons/com.exemplo.quem.plist "$P"
