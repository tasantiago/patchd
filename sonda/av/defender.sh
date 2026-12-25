#!/bin/bash
# defender.sh: o antivírus da Microsoft, com as assinaturas de hoje e sem mandar nada para fora: olha os arquivos, e depois a instalação de verdade com a proteção ligada.
export MSYS2_ARG_CONV_EXCL='*' MSYS_NO_PATHCONV=1; B=/c/av-bin; B=$(cygpath -m $B); . sonda/av/monta.sh
powershell -NoProfile -ExecutionPolicy Bypass -File sonda/av/defender.ps1 -Pasta "$(cygpath -w "$B")"; exit 0
