#!/bin/bash
# suse-img.sh <imagem> [roteiro]: os fatos do zypper num contêiner.
docker pull -q "$1" >/dev/null || { echo "FATO $1 NAO BAIXOU"; exit 1; }
docker run --rm --privileged -v $PWD/sonda/suse:/s:ro "$1" bash /s/${2:-fatos}.sh
