#!/bin/bash
# Sonda temporária dos fatos do macOS sem MDM. O alvo vem da matriz. Sai antes da PR.
case "$1" in
pacote)
  export PATCHD_TEST_CORRECOES=1 PATCHD_TEST_AGENTE=/private/tmp/agente-teste
  go build -ldflags '-X github.com/tasantiago/patchd/internal/buildinfo.Version=v0.90.0' -o "$PATCHD_TEST_AGENTE" ./cmd/agent && go test -c -o /private/tmp/api.test ./internal/api && (cd internal/api && sudo -n --preserve-env=PATCHD_TEST_CORRECOES,PATCHD_TEST_AGENTE /private/tmp/api.test -test.run 'DeVerdade$' -test.v -test.timeout 10m) 2>&1 | cut -c1-600
  bash sonda/pacote.sh 2>&1;;
programa)
  bash sonda/programa.sh 2>&1;;
incluir)
  bash sonda/incluir.sh 2>&1;;
regras*)
  sw_vers -productVersion; uname -m
  curl -fsSL -o /private/tmp/Installomator.sh https://raw.githubusercontent.com/Installomator/Installomator/v10.10/Installomator.sh; shasum -a 256 /private/tmp/Installomator.sh
  go build -o /private/tmp/regras ./sonda/regras && sudo -n /private/tmp/regras /private/tmp/Installomator.sh "${1#regras}" 2>&1 | cut -c1-900;;
programas*)
  sw_vers -productVersion; uname -m; df -h / | tail -1
  curl -fsSL -o /private/tmp/Installomator.sh https://raw.githubusercontent.com/Installomator/Installomator/v10.10/Installomator.sh; shasum -a 256 /private/tmp/Installomator.sh
  pmset -g assertions | grep -E "Display" ; for p in $(pmset -g assertions | grep -oE "pid [0-9]+" | cut -c5- | sort -u); do ps -o comm= -p $p; done
  go test ./internal/macinstall -run "DeVerdade" -v 2>&1 | tail -30
  go build -o /private/tmp/programas ./sonda/programas && sudo -n /private/tmp/programas /private/tmp/Installomator.sh "sonda/programas/lista${1#programas}.txt" remove 2>&1 | cut -c1-900;;
esac
