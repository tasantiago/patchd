#!/bin/bash
# O runtime protegido contra uma biblioteca de fora: a nossa assinatura e a de fabricantes, no mesmo Mac. Só num executor descartável.
D=/private/tmp/dyld; mkdir -p "$D"; csrutil status; nvram boot-args 2>&1 | head -1
printf '#include <unistd.h>\n__attribute__((constructor)) static void e(void) { write(1, "ENTROU\\n", 7); }\n' > "$D/x.c"; clang -arch x86_64 -arch arm64 -dynamiclib -o "$D/x.dylib" "$D/x.c"; codesign -f -s - "$D/x.dylib" 2>/dev/null
go build -o "$D/assina" ./sonda/assina; printf 'package main\n\nimport "fmt"\n\nfunc main() { fmt.Println("oi") }\n' > "$D/ola.go"
CGO_ENABLED=0 go build -ldflags "-s -w" -o "$D/ola" "$D/ola.go"; "$D/assina" chave "$D/ola" "$D/nossa" patchd-agent > /dev/null
testa() { # nome programa argumentos...
  local n=$1 p=$2; shift 2; [ -x "$p" ] || return; local f=$(codesign -d --verbose=2 "$p" 2>&1 | grep -oE 'flags=[^ ]*'); local e=$(codesign -d --entitlements - "$p" 2>/dev/null | grep -cE 'allow-dyld|disable-library-validation')
  local r=$(DYLD_INSERT_LIBRARIES="$D/x.dylib" perl -e 'alarm 15; exec @ARGV' "$p" "$@" 2>&1 | grep -c ENTROU); printf '%-34s %-28s exceções=%s  a biblioteca %s\n' "$n" "$f" "$e" "$([ "$r" -gt 0 ] && echo ENTROU || echo 'não entrou')"; }
testa "Go, sem assinatura nossa" "$D/ola"; testa "Go, com a nossa" "$D/nossa"
cp "$D/ola" "$D/adhoc"; codesign -f -s - -o runtime "$D/adhoc" 2>/dev/null; testa "Go, codesign com runtime" "$D/adhoc"
testa "Firefox" /Applications/Firefox.app/Contents/MacOS/firefox --version; testa "Chrome" "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome" --version; testa "Edge" "/Applications/Microsoft Edge.app/Contents/MacOS/Microsoft Edge" --version
testa "GitHub CLI" "$(command -v gh)" --version; testa "Node" "$(command -v node)" --version; testa "Docker" "$(command -v docker)" --version; testa "Azure azcopy" "$(command -v azcopy)" --version; testa "AWS CLI" /usr/local/aws-cli/aws --version; testa "Python.org" /Library/Frameworks/Python.framework/Versions/3.13/bin/python3.13 --version
testa "do próprio macOS (ls)" /bin/ls /; testa "do próprio macOS (sw_vers)" /usr/bin/sw_vers
