#!/bin/bash
# ekoms.sh: a assinatura do ClamAV que casa com o agente do Linux, e em que lugares.
(sudo apt-get update -qq; sudo apt-get install -y -qq clamav clamav-base clamav-freshclam) > /tmp/apt.log 2>&1; sudo systemctl stop clamav-freshclam 2>/dev/null; sudo freshclam 2>&1 | tail -2
echo "== a assinatura"; sigtool --find-sigs 'Unix.Trojan.Ekoms-1' | tee /tmp/sig; sed 's/^\[[^]]*\] //' /tmp/sig | sigtool --decode-sigs
export CGO_ENABLED=0; mkdir -p /tmp/b; for a in amd64 arm64; do GOOS=linux GOARCH=$a go build -trimpath -ldflags "-s -w" -o /tmp/b/agent-linux-$a ./cmd/agent; GOOS=darwin GOARCH=$a go build -trimpath -ldflags "-s -w" -o /tmp/b/agent-darwin-$a ./cmd/agent; GOOS=linux GOARCH=$a go build -trimpath -ldflags "-s -w" -o /tmp/b/server-linux-$a ./cmd/server; done
clamscan --max-filesize=400M --max-scansize=800M -r /tmp/b
# as outras assinaturas próximas: PUA ligado e os alertas de heurística
clamscan --detect-pua=yes --heuristic-alerts=yes --max-filesize=400M --max-scansize=800M -r /tmp/b | head -8
exit 0
