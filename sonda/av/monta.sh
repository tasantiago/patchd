# monta.sh: os executáveis pelo próprio scripts/build.sh (o do Windows leva a Central embutida), e os instaladores. Deixa em $B.
B=${B:-$PWD/av-bin}; mkdir -p "$B"
PATCHD_BUILD_SERVER=0 bash scripts/build.sh v0.90.0-dev 2>&1 | tail -12
for a in amd64 arm64; do cp dist/patchd-agent-windows-$a.exe "$B/patchd-agent-$a.exe"; cp dist/patchd-app-windows-$a.exe "$B/patchd-app-$a.exe"; go run ./sonda/gera "$B/patchd-agent-$a.exe" $a "$B/patchd-agente-$a.msi"; done
cp dist/patchd-agent-linux-amd64 "$B/"; ls -la "$B"
