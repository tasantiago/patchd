#!/bin/bash
# Sonda temporária: o que cada dnf responde de verdade. Sai antes da PR.
um() { img="$1"; n=$(echo "$img" | tr '/:' '__'); docker pull -q "$img" >/dev/null 2>&1 || { echo "### $img: não baixou" > /tmp/dnf-$n; return; }
  { echo "### $img"; docker run --rm "$img" sh -c '
    rpm -q dnf dnf5 dnf-data libdnf 2>&1 | tr "\n" " "; echo; ls -la /usr/bin/dnf
    if command -v dnf5 >/dev/null; then
      dnf advisory list --security --json > /tmp/a.json 2>/tmp/a.err; echo "json saida=$? bytes=$(wc -c < /tmp/a.json)"; head -c 1600 /tmp/a.json; echo; head -3 /tmp/a.err
      dnf -q advisory list --help 2>&1 | head -40
    else
      dnf -q updateinfo list --security > /tmp/a.txt 2>/tmp/a.err; echo "list saida=$? linhas=$(wc -l < /tmp/a.txt)"; head -14 /tmp/a.txt; echo ...; tail -4 /tmp/a.txt; head -3 /tmp/a.err
      echo "-- com cve"; dnf -q updateinfo list --security --with-cve 2>/dev/null | head -5
      echo "-- info"; dnf -q updateinfo info --security 2>/dev/null | head -40
      echo "-- check-update"; dnf -q check-update 2>/dev/null | head -8; echo "saida=$?"
      echo "-- severidades"; awk "{print \$2}" /tmp/a.txt | sort | uniq -c
      echo "-- depois de vencer: -C sem rede"; dnf -q -C updateinfo list --security 2>&1 | wc -l
    fi' 2>&1 | cut -c1-260; } > /tmp/dnf-$n; }
for i in rockylinux:9.3 rockylinux:8.9 almalinux:9.4 almalinux:10.0 rockylinux/rockylinux:10.0 rockylinux/rockylinux:9 oraclelinux:9 fedora:43 fedora:42 redhat/ubi9:latest; do um "$i" & done; wait; cat /tmp/dnf-*
