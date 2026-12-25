# reparo.sh: onde o agente para no openSUSE: o reparo da dependência e a loja de programas aberta, com os processos de 5 em 5 segundos e o registro dele.
. "$R/sonda/vm/servidor.sh"
Z='sudo zypper -n --no-refresh'
v 'sudo zypper -n -q refresh >/dev/null 2>&1; echo listas'
T=$(token 5); baixa $T a.$F >/dev/null; pega a.$F /tmp/a.$F; v "cd /tmp && $poe ./a.$F > /tmp/i.log 2>&1; echo \"FATO pacote, saiu \$?\""
v 'sudo mkdir -p /etc/systemd/system/patchd-agent.service.d; printf "[Service]\nEnvironment=PATCHD_LOG_LEVEL=debug\n" | sudo tee /etc/systemd/system/patchd-agent.service.d/x.conf >/dev/null; sudo systemctl daemon-reload; sudo systemctl restart patchd-agent; systemctl is-active patchd-agent'
for _ in $(seq 60); do ID=$(sql "select id from machines where capabilities::text like '%diag%' limit 1"); [ -n "$ID" ] && break; sleep 4; done
cat > olho.sh <<'X'
#!/bin/sh
while :; do l=$(ps -eo pid,ppid,stat,wchan:20,args --sort=start_time | grep -E 'zypper|systemd-run|patchd|/rpm|pkcon|packagekit|gpg|busctl' | grep -vE 'grep|olho' | cut -c1-190); [ "$l" = "$a" ] || { echo "== $(date +%T) trava: $(cat /run/zypp.pid 2>/dev/null)"; echo "$l"; a=$l; }; sleep 3; done
X
pega olho.sh /tmp/olho.sh; v 'sudo cp /tmp/olho.sh /usr/local/bin/olho; sudo chmod 755 /usr/local/bin/olho; sudo systemd-run --quiet --unit=olho sh -c "/usr/local/bin/olho > /var/tmp/olho.txt 2>&1"; systemctl is-active olho'
pede "diagnóstico" diagnostico -d x=1
v "$Z install tmux >/dev/null 2>&1; L=\$(rpm -q --requires tmux | grep -oE 'libevent[a-z_]*-2\\.1\\.so\\.[0-9]+' | head -1); P=\$(rpm -q --whatprovides \"\$L()(64bit)\" --qf '%{NAME}\\n' | head -1); sudo rpm -e --nodeps \$P; echo \"FATO tirei \$P\""
v 'S=$(date +%s); sudo env ZYPP_LOCK_TIMEOUT=330 zypper --non-interactive --quiet --xmlout verify --dry-run </dev/null >/tmp/v1 2>&1; echo "FATO à mão, conferir: saiu $? em $(($(date +%s)-S))s, $(wc -c </tmp/v1) bytes"; S=$(date +%s); sudo systemd-run --quiet --wait --pipe --collect /usr/bin/env ZYPP_LOCK_TIMEOUT=330 /usr/bin/zypper --non-interactive --quiet --xmlout verify --dry-run </dev/null >/tmp/v2 2>&1; echo "FATO numa unidade: saiu $? em $(($(date +%s)-S))s, $(wc -c </tmp/v2) bytes"; tail -c 900 /tmp/v2'
v 'date +%T'; S0=$SECONDS; VOLTAS=230 pede "reparo da dependência" corrigir -d correcao=pacotes-linux; echo "FATO o reparo levou $((SECONDS-S0))s"; v 'tmux -V 2>&1 | tail -1'
echo "##### o olho no reparo"; v 'sudo tail -c 9000 /var/tmp/olho.txt; date +%T | sudo tee /var/tmp/marca; sudo truncate -s 0 /var/tmp/olho.txt'
echo "##### o registro do agente"; v 'sudo journalctl -u patchd-agent -o short-precise --no-pager -q | cut -c1-420 | tail -45'
echo "##### a loja aberta"; v "$Z install PackageKit PackageKit-backend-zypp >/dev/null 2>&1; rpm -q PackageKit; (nohup sudo timeout 60 pkcon refresh force >/dev/null 2>&1 &); sleep 2; systemctl is-active packagekit; date +%T"
S0=$SECONDS; VOLTAS=230 pede "buscar com a loja aberta" buscar -d x=1; echo "FATO a busca levou $((SECONDS-S0))s"; sql "select 'FATO ' || coalesce(report->'scans'->0->>'error','sem erro') || ' · faltam ' || coalesce(jsonb_array_length(report->'scans'->0->'missing')::text,'nulo') from scan_reports order by id desc limit 1" | cut -c1-500
echo "##### o olho na loja"; v 'sudo tail -c 9000 /var/tmp/olho.txt'
echo "##### o registro do agente, na loja"; v 'sudo journalctl -u patchd-agent -o short-precise --no-pager -q --since "$(sudo cat /var/tmp/marca)" | cut -c1-420 | tail -40'
true
