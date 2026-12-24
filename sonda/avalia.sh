#!/bin/bash
# Sonda temporária: a avaliação pela busca da própria máquina, nas distribuições de verdade. Sai antes da PR.
export CGO_ENABLED=0; go build -o /tmp/avalia ./sonda/avalia || exit 1
um() { nome="$1"; img="$2"; pre="$3"; docker pull -q "$img" >/dev/null 2>&1 || { echo "### $nome: não baixou $img" > /tmp/av-$nome; return; }
  { echo "### $nome ($img)"
    docker run -d --name c-$nome --privileged --cgroupns=private --tmpfs /run -v /tmp/avalia:/avalia:ro "$img" sh -c "$pre; exec /lib/systemd/systemd" >/dev/null
    for i in $(seq 60); do docker exec c-$nome systemctl is-system-running 2>/dev/null | grep -q "running\|degraded" && break; sleep 3; done
    docker exec c-$nome sh -c 'grep -E "^(ID|VERSION_ID)=" /etc/os-release | tr "\n" " "; systemctl is-system-running; LC_ALL=C /avalia'; echo "saida=$?"; docker rm -f c-$nome >/dev/null; } > /tmp/av-$nome 2>&1; }
deb='export DEBIAN_FRONTEND=noninteractive; apt-get update -qq >/dev/null 2>&1; apt-get install -y -qq --no-install-recommends systemd systemd-sysv >/dev/null 2>&1; rm -rf /var/lib/apt/lists/*'
mint="$deb; printf 'NAME=\"Linux Mint\"\nVERSION=\"22 (Wilma)\"\nID=linuxmint\nID_LIKE=\"ubuntu debian\"\nVERSION_ID=\"22\"\nUBUNTU_CODENAME=noble\n' > /etc/os-release"
rpm='test -x /usr/lib/systemd/systemd || dnf -y -q install systemd >/dev/null 2>&1; test -x /usr/bin/systemd-run || dnf -y -q install systemd-udev util-linux >/dev/null 2>&1'
um debian12 debian:bookworm-20240311 "$deb" & um debian13 debian:trixie-20250811 "$deb" & um mint22 ubuntu:noble-20240605 "$mint" & um rocky9 rockylinux:9.3 "$rpm" & um alma10 almalinux:10.0 "$rpm" & um oracle9 oraclelinux:9 "$rpm" & wait
cat /tmp/av-*
