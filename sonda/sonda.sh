#!/bin/bash
# Sonda temporária dos fatos do macOS sem MDM (décima quinta leva): os nomes e o Bloqueio de Ativação. Sai antes da PR.
system_profiler SPHardwareDataType -json | grep -i activation; echo "saida ${PIPESTATUS[*]}"; time system_profiler SPHardwareDataType -json > /dev/null
python3 sonda/nomes.py
