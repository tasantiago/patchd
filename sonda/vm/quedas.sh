# As quedas: quem as recebe em cada distribuição, e o que o agente (root) e a Central (ana) leem.
quedas() { echo "--- $1: o agente"; v 'sudo /usr/local/bin/facil quedas'; echo "--- $1: a Central"; v '/usr/local/bin/facil quedas'; }
v 'grep PRETTY /etc/os-release; uname -r; systemctl --version | head -1; echo "FATO recebe: $(cat /proc/sys/kernel/core_pattern)"; ls -ld /var/log/journal /var/crash /var/lib/systemd/coredump /var/lib/systemd/pstore 2>&1; systemctl is-active apport systemd-coredump.socket systemd-oomd 2>&1 | tr "\n" " "'
quedas "antes de tudo"
v 'cat > /tmp/cai.py <<X
import ctypes, sys, threading, time
for _ in range(int(sys.argv[1])): threading.Thread(target=time.sleep, args=(60,), daemon=True).start()
ctypes.string_at(0)
X
python3 /tmp/cai.py 0; sleep 4; python3 /tmp/cai.py 80; sleep 6; python3 -c "import os; os.abort()"; sleep 4; bash -c "kill -SEGV \$\$"; sleep 6; true' 2>&1 | tail -5
v 'systemd-run --user --scope --unit=app-gnome-firefox-4321 -p MemoryMax=60M -p MemorySwapMax=0 python3 -c "x=bytearray(300*1024*1024)" 2>&1 | tail -2; sleep 3; ls -la /var/crash /var/lib/systemd/coredump 2>/dev/null; sudo tail -n 8 /var/log/apport.log 2>/dev/null
echo "FATO mensagens da queda no journal, em JSON (nula: passou de 4 KB)"; sudo journalctl MESSAGE_ID=fc2e22bc6ee647b6b90729ab34a250b1 -o json -q | python3 -c "
import sys, json
for l in sys.stdin:
    d = json.loads(l); m = d.get(\"MESSAGE\"); print(d.get(\"COREDUMP_COMM\"), \"nula\" if m is None else len(m), d.get(\"PRIORITY\"), d.get(\"COREDUMP_PACKAGE_VERSION\"))"
sudo journalctl _TRANSPORT=kernel -q -o cat | grep -E "segfault|trap |Killed process" | tail -5; journalctl --user -q -o cat | grep -iE "oom" | tail -4'
quedas "depois das quedas"
sleep 45; corta; liga || exit 1
quedas "depois do corte de energia"
v 'sudo systemctl reboot' ; sleep 15; for _ in $(seq 60); do v true && break; sleep 2; done
quedas "depois de reiniciar direito (o corte continua contado uma vez)"
v 'sudo journalctl --list-boots -q; for i in -1 -2; do echo "== fim da partida $i"; sudo journalctl -b $i -n 4 -q -o short-monotonic; done' 2>&1 | cut -c1-200
v 'echo 1 | sudo tee /proc/sys/kernel/sysrq >/dev/null; sudo sync; sleep 1; echo c | sudo tee /proc/sysrq-trigger' & sleep 25; corta; liga || exit 1
quedas "depois da queda do núcleo"
v 'sudo ls -la /var/lib/systemd/pstore /sys/fs/pstore 2>&1 | head; ls /home'
