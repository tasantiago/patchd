#!/bin/bash
# rede.sh: a estação pelo WinRM, crua, e depois o teste de verdade, que instala por ele.
go build -o "$RUNNER_TEMP/w.exe" ./sonda/winrm && "$RUNNER_TEMP/w.exe" 2>&1 | cut -c1-700
exec bash sonda/win/deverdade.sh
