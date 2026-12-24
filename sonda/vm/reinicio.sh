# reinicio.sh: a biblioteca trocada pede reinício, sem ninguém ter usado o dnf needs-restarting como root antes (ele guarda listas que o agente não tem).
. "$R/sonda/vm/servidor.sh"
T=$(token 5); baixa $T a.$F; pega a.$F /tmp/a.$F; v "cd /tmp && $poe ./a.$F > /tmp/i.log 2>&1; echo \"FATO pacote, saiu \$?\"; tail -2 /tmp/i.log"
for _ in $(seq 60); do ID=$(sql "select id from machines where capabilities::text like '%diag%' limit 1"); [ -n "$ID" ] && break; sleep 4; done
reboot() { sql "select left((report->'reboot')::text,900) from scan_reports order by id desc limit 1"; }
pede "buscar" buscar -d x=1; echo "FATO antes: $(reboot)"
v 'dnf --version | head -1; sudo dnf -y -q reinstall glibc systemd dbus-broker 2>&1 | tail -2; sudo du -sh /var/cache/libdnf5 /var/cache/dnf 2>/dev/null; sudo find /var/cache/libdnf5 -name "*filelists*" | head -3; echo "com o que o agente tem: "; sudo dnf -C needs-restarting -r 2>&1 | tail -3; echo "sem os repositórios:"; sudo dnf --disablerepo="*" -C needs-restarting -r 2>&1 | tail -6'
pede "buscar" buscar -d x=1; echo "FATO depois: $(reboot)"
for _ in $(seq 25); do pg "$P/painel/maquinas/$ID" | grep -q '/reiniciar"' && { echo "FATO o painel oferece reiniciar"; break; }; sleep 6; done
v 'cat /proc/sys/kernel/random/boot_id'; VOLTAS=3 pede "reiniciar" reiniciar -d aviso=5 -d quando=agora -d ciente=1
sleep 330; for _ in $(seq 60); do v true && break; sleep 3; done; v 'cat /proc/sys/kernel/random/boot_id; systemctl is-active patchd-agent'; sleep 45; sql "select 'FATO ' || type, state, left(detail,200) from jobs order by id desc limit 2"; echo "FATO por fim: $(reboot | cut -c1-300)"
