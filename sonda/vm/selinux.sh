# selinux.sh: o que o SELinux nega quando o serviço pede ao systemd para rodar algo fora das proteções dele.
pega "$R/sonda/vm/prova-fora.py" /tmp/prova-fora.py
v 'grep PRETTY /etc/os-release; systemctl --version | head -1; getenforce; rpm -q selinux-policy dbus-broker dbus-daemon 2>&1 | tr "\n" " "; echo; ls -Z /usr/bin/systemd-run /usr/bin/python3; sudo dnf -y -q install setools-console >/dev/null 2>&1; command -v sesearch'
S1='-p ProtectSystem=full -p ProtectHome=read-only -p PrivateTmp=yes -p NoNewPrivileges=yes'
v 'sudo install -m 755 /tmp/prova-fora.py /usr/local/bin/prova-fora.py; sudo semodule -DB 2>&1 | tail -1'
for modo in "$S1" "-p PrivateTmp=no"; do echo "##### serviço com: $modo"; v "sudo systemd-run --quiet --wait --collect --unit=prova $modo -p SELinuxContext=system_u:system_r:unconfined_service_t:s0 /usr/bin/python3 /usr/local/bin/prova-fora.py; sudo journalctl -u prova -o cat --no-pager -q | tail -8; sudo journalctl _TRANSPORT=audit -o cat -q --since -60s | grep 'avc:.*denied' | grep -v 'noatsecure\|siginh\|rlimitinh' | sed 's/pid=[0-9]* //; s/ino=[0-9]* //' | sort | uniq -c | sort -rn | cut -c1-330 | head -14"; done
v 'for s in system_dbusd_t init_t; do for c in fd fifo_file unix_stream_socket; do echo "-- $s -> unconfined_service_t:$c"; sudo sesearch -A -s $s -t unconfined_service_t -c $c 2>/dev/null | head -6; done; done'
