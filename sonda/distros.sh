#!/bin/bash
# Sonda temporária: o agente de hoje em várias distribuições (contêineres). Sai antes da PR.
set -u
go build -o /tmp/agente ./cmd/agent || exit 1
um() {
  img="$1"; n=$(echo "$img" | tr '/:' '__')
  docker pull -q "$img" >/dev/null 2>&1 || { echo "### $img: não baixou" > /tmp/saida-$n; return; }
  { echo "### $img"
    docker run --rm -v /tmp/agente:/agente:ro "$img" sh -c '
      . /etc/os-release; echo "ID=$ID ID_LIKE=${ID_LIKE:-} VERSION_ID=${VERSION_ID:-} CODENAME=${VERSION_CODENAME:-} UBUNTU=${UBUNTU_CODENAME:-} SUPPORT_END=${SUPPORT_END:-}"
      for x in apt-get dnf dnf5 dnf-3 yum microdnf zypper pacman apk; do command -v $x >/dev/null 2>&1 && echo "tem $x"; done
      (command -v dnf >/dev/null && dnf --version | head -1) 2>&1
      /agente -inventory > /tmp/i.json 2>/tmp/i.err; echo "inventario saida=$? tamanho=$(wc -c < /tmp/i.json) pacotes=$(grep -c "\"source\"" /tmp/i.json)"; grep -v "dentro de container" /tmp/i.err | head -3
      (apt-get update -qq || zypper -q ref) >/dev/null 2>&1
      /agente -scan > /tmp/s.json 2>/tmp/s.err; echo "busca saida=$?"; head -c 1500 /tmp/s.json; grep -v "dentro de container" /tmp/s.err | head -3' 2>&1 | cut -c1-600
  } > /tmp/saida-$n
}
for i in ubuntu:22.04 ubuntu:24.04 debian:12 debian:13 linuxmintd/mint22-amd64 fedora:43 rockylinux/rockylinux:8 rockylinux/rockylinux:9 rockylinux/rockylinux:10 almalinux:9 opensuse/leap:15.6 opensuse/tumbleweed archlinux:latest; do um "$i" & done; wait
cat /tmp/saida-*
