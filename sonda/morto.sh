#!/bin/bash
# Sonda temporária: um repositório de fora que não responde não pode parar as atualizações do sistema. Sai antes da PR.
export CGO_ENABLED=0; go build -o /tmp/instala ./sonda/instala || exit 1
um() { nome="$1"; img="$2"; pre="$3"; shift 3; docker pull -q "$img" >/dev/null 2>&1 || { echo "### $nome: não baixou $img" > /tmp/mt-$nome; return; }
  { echo "### $nome ($img)"
    docker run -d --name m-$nome --privileged --cgroupns=private --tmpfs /run -v /tmp/instala:/instala:ro "$img" sh -c "$pre; exec /lib/systemd/systemd" >/dev/null
    for i in $(seq 80); do docker exec m-$nome systemctl is-system-running 2>/dev/null | grep -q "running\|degraded" && break; sleep 3; done
    docker exec m-$nome sh -c "LC_ALL=C /instala $*"; echo "saida=$?"; docker rm -f m-$nome >/dev/null; } > /tmp/mt-$nome 2>&1; }
deb='export DEBIAN_FRONTEND=noninteractive; apt-get update -qq >/dev/null 2>&1; apt-get install -y -qq --no-install-recommends systemd systemd-sysv dbus ca-certificates >/dev/null 2>&1; rm -rf /var/lib/apt/lists/*; echo "deb https://ppa.exemplo.invalid/x estavel main" > /etc/apt/sources.list.d/a.list; echo "deb http://deb.debian.org/nao-existe estavel main" > /etc/apt/sources.list.d/b.list'
rpm='test -x /usr/lib/systemd/systemd || dnf -y -q install systemd >/dev/null 2>&1; test -x /usr/bin/systemd-run || dnf -y -q install systemd-udev util-linux >/dev/null 2>&1; printf "[exemplo]\nname=Exemplo\nbaseurl=https://repo.exemplo.invalid/x\nenabled=1\ngpgcheck=0\n" > /etc/yum.repos.d/exemplo.repo'
um rocky9 rockylinux:9.3 "$rpm" vim-minimal & um rocky8 rockylinux:8.9 "$rpm" vim-minimal & um alma10 almalinux:10.0 "$rpm" vim-minimal & um fedora43 fedora:43 "$rpm" sqlite-libs & um debian12 debian:bookworm-20240311 "$deb" perl-base & um ubuntu2204 ubuntu:jammy-20240627.1 "$deb" perl-base & wait
cat /tmp/mt-*
