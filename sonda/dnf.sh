#!/bin/bash
# Sonda temporária: a busca e a instalação nas distribuições de verdade, com o systemd. Sai antes da PR.
export CGO_ENABLED=0; go build -o /tmp/instala ./sonda/instala && go build -o /tmp/agente ./cmd/agent || exit 1
um() { img="$1"; shift; n=$(echo "$img" | tr '/:' '__'); docker pull -q "$img" >/dev/null 2>&1 || { echo "### $img: não baixou" > /tmp/dnf-$n; return; }
  { echo "### $img"
    docker run -d --name c-$n --privileged --cgroupns=private --tmpfs /run -v /tmp/instala:/instala:ro -v /tmp/agente:/agente:ro "$img" sh -c 'test -x /usr/lib/systemd/systemd || dnf -y -q install systemd >/dev/null 2>&1; test -x /usr/bin/systemd-run || dnf -y -q install systemd-udev util-linux >/dev/null 2>&1; exec /usr/lib/systemd/systemd' >/dev/null
    for i in $(seq 40); do docker exec c-$n systemctl is-system-running 2>/dev/null | grep -q "running\|degraded" && break; sleep 3; done
    docker exec c-$n sh -c '/agente -inventory 2>/dev/null | grep -c "\"source\""; systemctl is-system-running; /instala '"$*"; echo "saida=$?"; docker rm -f c-$n >/dev/null; } > /tmp/dnf-$n 2>&1; }
um rockylinux:9.3 curl-minimal vim-minimal & um rockylinux:8.9 vim-minimal & um almalinux:10.0 vim-minimal xz-libs & um oraclelinux:9 sqlite-libs & um fedora:43 sqlite-libs & um fedora:42 rpm-sequoia & um debian:12 & wait
cat /tmp/dnf-*
