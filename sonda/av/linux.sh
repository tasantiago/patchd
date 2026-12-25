#!/bin/bash
# linux.sh <clam|yara|capa>: o que os motores e as regras públicas dizem dos nossos executáveis.
(sudo apt-get update -qq; sudo apt-get install -y -qq clamav yara unzip) > /tmp/apt.log 2>&1 & . sonda/av/monta.sh; wait; tail -2 /tmp/apt.log; cd /tmp || exit 1
case $1 in
clam) sudo systemctl stop clamav-freshclam 2>/dev/null; sudo freshclam 2>&1 | tail -4; clamscan --version; clamscan --heuristic-alerts=yes --alert-macros=yes --detect-pua=yes --max-filesize=200M --max-scansize=400M -r "$B" ;;
yara)
  mkdir regras && cd regras
  for p in core extended full; do curl -fsSL -o $p.zip https://github.com/YARAHQ/yara-forge/releases/latest/download/yara-forge-rules-$p.zip && unzip -qo $p.zip; done; find . -name "*.yar" -exec sh -c 'echo "FATO $1: $(grep -c "^rule \|^private rule" $1) regras"' _ {} \;
  for p in core extended full; do f=$(find . -name "yara-rules-$p.yar" | head -1); [ -n "$f" ] || continue; echo "== $p"; for x in "$B"/*; do yara -w -m "$f" "$x" 2>/dev/null | sed -E 's/^([A-Za-z0-9_]+) \[(.*)\] .*\/([^\/]+)$/\3: \1 \2/' | cut -c1-600; done; done
  git clone -q --depth 1 https://github.com/Neo23x0/signature-base sb; n=0; for f in sb/yara/*.yar; do yara -w -d filename=patchd-agent.exe -d filepath='C:\Program Files\patchd' -d extension=.exe -d filetype=EXE -d owner=SYSTEM -r "$f" "$B" 2>/dev/null | sed "s#^#signature-base $(basename $f): #" && n=$((n+1)); done; echo "FATO $n arquivos do signature-base"
  f=$(find . -name "yara-rules-full.yar" | head -1); echo "== que textos casaram"; for x in "$B/patchd-agent-amd64.exe" "$B/patchd-app-amd64.exe" "$B/patchd-agente-amd64.msi"; do echo "-- $(basename $x)"; yara -w -s "$f" "$x" 2>/dev/null | cut -c1-200 | head -60; done ;;
capa) v=$(curl -fsSLI -o /dev/null -w '%{url_effective}' https://github.com/mandiant/capa/releases/latest | sed 's#.*/##'); echo "FATO capa $v"; curl -fsSL -o capa.zip "https://github.com/mandiant/capa/releases/download/$v/capa-$v-linux.zip" && unzip -qo capa.zip && ls -la capa; for x in patchd-agent-amd64.exe patchd-app-amd64.exe; do echo "== $x"; timeout 1500 ./capa -q "$B/$x" 2>&1 | cut -c1-200 | head -150; done ;;
esac
exit 0
