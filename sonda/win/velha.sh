#!/bin/bash
# velha.sh: a instalação automática como está no main. O script dela, sem o servidor, sai com erro logo depois de receber o agente: o que se mede é se ele recebe.
go build -ldflags "-s -w" -o "$RUNNER_TEMP/agente.exe" ./cmd/agent; go build -o "$RUNNER_TEMP/v.exe" ./sonda/velha
"$RUNNER_TEMP/v.exe" "$RUNNER_TEMP/agente.exe"; ls -la /c/ProgramData | grep patchd-deploy; ls -la /c/ProgramData/patchd-deploy-*/ 2>/dev/null
