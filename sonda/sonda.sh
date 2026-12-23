#!/bin/bash
# Sonda temporária dos fatos do macOS sem MDM (décima sexta leva): a identidade fixa do agente, nos dois processadores. Sai antes da PR.
uname -m; bash sonda/identidade.sh 2>&1
