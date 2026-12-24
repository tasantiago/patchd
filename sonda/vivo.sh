#!/bin/bash
# vivo.sh <derivado>: o sistema do derivado ligado (com o systemd dele), o agente posto pelo .deb do painel, e o dia a dia pedido pelo painel, com os avisos de verdade.
set -u; R=$PWD
sed '/^cat > dentro.sh/,$d' sonda/derivado.sh > /tmp/abre.sh; alvo=$1; . /tmp/abre.sh "$1"
C=$PWD; sudo ip addr add 10.0.2.2/32 dev lo
for f in "" ; do :; done
sudo rm -f r/etc/resolv.conf; sudo cp -L /etc/resolv.conf r/etc/resolv.conf; [ -x r/usr/lib/systemd/systemd ] && [ -e r/usr/bin/systemd-run ] && { [ -e r/usr/bin/dbus-daemon ] || [ -e r/usr/bin/dbus-broker ]; } || sudo systemd-nspawn -q -D r --resolv-conf=off --timezone=off /bin/bash -c 'apt-get update -qq; DEBIAN_FRONTEND=noninteractive apt-get install -y -qq systemd systemd-sysv dbus' 2>&1 | tail -2
for u in casper casper-md5check NetworkManager systemd-networkd systemd-resolved snapd snapd.seeded gdm gdm3 lightdm sddm cosmic-greeter plymouth-quit-wait ubiquity whoopsie apport unattended-upgrades apt-daily.timer apt-daily-upgrade.timer packagekit; do sudo ln -sf /dev/null "r/etc/systemd/system/$u$(case $u in *.*) ;; *) echo .service ;; esac)"; done
sudo ln -sf /usr/lib/systemd/system/multi-user.target r/etc/systemd/system/default.target
sudo mkdir -p r/etc/systemd/system/patchd-agent.service.d; printf '[Service]\nEnvironment=PATCHD_ALLOW_CONTAINER=1\n' | sudo tee r/etc/systemd/system/patchd-agent.service.d/teste.conf >/dev/null
sudo mkdir -p r/etc/xdg; (sudo setsid systemd-nspawn -q -b -D r -M dv --resolv-conf=off --timezone=off > /tmp/boot.log 2>&1 &)
v() { sudo systemd-run -q -M dv --pipe --wait --collect -E PATCHD_ALLOW_CONTAINER=1 -E DEBIAN_FRONTEND=noninteractive -E LC_ALL=C.UTF-8 -E PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin /bin/bash -c "$*"; }
pega() { sudo cp "$1" "$C/r$2"; }
for _ in $(seq 60); do v true 2>/dev/null && break; sleep 2; done; v 'echo "FATO ligou: $(systemctl is-system-running)"; systemctl --failed --no-legend | head -5' || { tail -20 /tmp/boot.log; exit 1; }
mkdir -p /tmp/vm; CATALOGO=12h; . "$R/sonda/vm/servidor.sh"
T=$(token 2); baixa $T a.deb; pega a.deb /opt/a.deb; v 'apt-get update -qq 2>&1 | tail -2; apt-get install -y /opt/a.deb > /tmp/i.log 2>&1; echo "FATO pacote, saiu $?"; tail -4 /tmp/i.log; systemctl is-active patchd-agent'
for _ in $(seq 40); do ID=$(sql "select id from machines where capabilities::text like '%diag%' limit 1"); [ -n "$ID" ] && break; sleep 4; done
sql "select state->'linux' from machines"; pg "$P/painel/linux" | tr '\n' ' ' | grep -oE 'id="versoes".{0,900}' | sed 's/<[^>]*>/ /g; s/  */ /g' | cut -c1-300
pede "diagnóstico" diagnostico -d x=1; pede "instalar" software/instalar -d origem=apt -d pacote=tree; v 'command -v tree'
for _ in $(seq 60); do sql "select source || ' ' || ok || ' ' || detail from catalog_runs where source in ('ubuntu','debian','kev')" | tee /tmp/cat.txt | wc -l | grep -q '^3$' && break; sleep 10; done; echo "FATO catálogos:"; cat /tmp/cat.txt; sql "select extract(epoch from finished_at-started_at)::int || 's ' || source from catalog_runs order by id"
pede "buscar" buscar -d x=1; for _ in $(seq 40); do pg "$P/painel/maquinas/$ID?aba=pendencias" -o $D/pag; grep -q 'patch/item' $D/pag && break; sleep 6; done
$D/patchd-server compliance -machine "$ID" 2>&1 | head -40 | cut -c1-200
IT=$(grep -oE 'href="/painel/patch/item[^"]*"' $D/pag | sort -u | sed 's/href="//; s/"$//; s/&amp;/\&/g' | grep -v "linux\|firefox\|grub" | head -1); echo "FATO item: $IT ($(grep -oE 'href="/painel/patch/item[^"]*"' $D/pag | sort -u | wc -l) na lista)"
tr '\n' ' ' < $D/pag | grep -oE '(USN|DSA|DLA)-[0-9]+-[0-9]+' | sort -u | wc -l | sed 's/^/FATO avisos com número na página: /'
if [ -n "$IT" ]; then q=${IT#*\?}; ff=$(echo "$q" | tr '&' '\n' | sed -n 's/^fix=//p'); ii=$(echo "$q" | tr '&' '\n' | sed -n 's/^id=//p')
  envia /painel/patch/aprovar -d "id=$ii" -d "fix=$ff" -d nota=teste; sleep 2; pg "$P/painel/maquinas/$ID?aba=pendencias" -o $D/pag; N=$(grep -oE 'name="item" value="[^"]*"' $D/pag | head -1 | sed 's/.*value="//; s/"$//'); VOLTAS=200 pede "atualizar $N" atualizar --data-urlencode "item=$N" -d quando=agora; fi
pede "remover" software/remover -d nome=tree --data-urlencode "chave=/var/lib/dpkg/status (dpkg-query)"; v 'command -v tree || echo "FATO tree saiu"; journalctl -u patchd-agent -q -o cat | grep -E "level.:.(WARN|ERROR)" | cut -c1-300 | tail -6'
grep "level=ERROR" $D/srv.log | cut -c1-300 | head -4; true
