#!/bin/bash
# suse-img.sh <imagem>: os fatos do zypper num contêiner.
docker pull -q "$1" >/dev/null || { echo "FATO $1 NAO BAIXOU"; exit 1; }
CGO_ENABLED=0 go build -o /tmp/ag ./cmd/agent || exit 1
docker run --rm --privileged -v $PWD/sonda/suse:/s:ro -v /tmp/ag:/ag:ro "$1" bash -c 'command -v gzip >/dev/null || zypper -n -q in gzip >/dev/null 2>&1; echo "FATO agente:"; /ag -inventory 2>&1 | head -c 1500; echo; /ag -scan 2>&1 | head -c 1500; echo; bash /s/fatos.sh'
