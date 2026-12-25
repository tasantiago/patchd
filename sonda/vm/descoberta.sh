# descoberta.sh: o comando do SSH que a Descoberta mostra, como está no painel, com o instalador baixado da página do token.
. "$R/sonda/vm/servidor.sh"
mkdir -p ~/.ssh; printf 'Host 127.0.0.1\n Port 2222\n IdentityFile /tmp/vm/k\n StrictHostKeyChecking no\n UserKnownHostsFile /dev/null\n LogLevel ERROR\n' >> ~/.ssh/config; chmod 600 ~/.ssh/config
mkdir -p pasta; T=$(token 2); baixa $T pasta/baixado; case $F in deb) mv pasta/baixado pasta/patchd-agente_0.90.0_amd64.deb ;; *) mv pasta/baixado pasta/patchd-agente-0.90.0.x86_64.rpm ;; esac
(cd "$R" && go run ./sonda/dica 127.0.0.1 ssh ssh) > dica.txt; cat dica.txt
v 'sudo ls /tmp | sort' > antes.txt
sed 's/SEU_USUARIO/ana/g' dica.txt > pasta/dica.sh; (cd pasta && bash dica.sh 2>&1 | tail -8); echo "FATO saiu"
for _ in $(seq 20); do [ "$(sql 'select count(*) from machines')" != 0 ] && break; sleep 3; done
sql "select 'FATO máquinas: ' || count(*) from machines"; v 'echo "FATO serviço $(systemctl is-active patchd-agent)"; sudo ls /tmp | sort' > depois.txt; grep FATO depois.txt; echo "FATO sobrou no /tmp: $(grep -v FATO depois.txt | diff antes.txt - | grep '^>' | tr '\n' ' ')"
v 'sudo ls -la /usr/lib/patchd-instalador; sudo grep -rl patchd_enr_ /tmp /var/tmp /usr/lib/patchd-instalador 2>/dev/null | head -3 | sed "s/^/FATO token em /"'
true
