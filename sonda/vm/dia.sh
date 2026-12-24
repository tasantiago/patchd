# dia.sh: o dia a dia de quem atende, com o agente posto pelo pacote e as proteções do sistema ligadas (SELinux, AppArmor).
NOVA=v0.90.1; case $alvo in fedora*|ubuntu*) CATALOGO=12h VEZES=120 ;; esac
. "$R/sonda/vm/servidor.sh"
T=$(token 5); baixa $T a.$F; pega a.$F /tmp/a.$F
echo "##### o servidor fora do ar"; pkill -f "$D/patchd-server$"; sleep 2
v "cd /tmp && $poe ./a.$F > /tmp/i.log 2>&1; echo \"FATO sem o servidor, saiu \$?\"; tail -9 /tmp/i.log; systemctl is-active patchd-agent; sudo ls -la /usr/lib/patchd-instalador/registro.token"
(setsid nohup $D/patchd-server > $D/srv.log 2>&1 &) ; for _ in $(seq 60); do curl -fsS --cacert $D/ca.crt $P/healthz >/dev/null 2>&1 && break; sleep 1; done
v 'sudo /usr/lib/patchd-instalador/instalar.sh; echo "FATO nova tentativa, saiu $?"; systemctl is-active patchd-agent; sudo ls /usr/lib/patchd-instalador'
[ $F = deb ] && v 'sudo dpkg --configure -a; echo "FATO dpkg $?"'
for _ in $(seq 40); do ID=$(sql "select id from machines where capabilities::text like '%diag%' limit 1"); [ -n "$ID" ] && break; sleep 4; done
echo "##### o dia a dia"
v 'sudo useradd -m -s /bin/bash bia; echo "bia:Prov1soria-xyz" | sudo chpasswd; sudo loginctl enable-linger bia 2>/dev/null'
pede "diagnóstico" diagnostico -d x=1; pg "$P/painel/maquinas/$ID?aba=diagnostico" | sed 's/<[^>]*>/ /g' | tr -s ' \n' ' ' | grep -oE 'Diagnóstico de.{0,900}' | head -1
for c in servicos pacotes-linux; do pede "correção $c" corrigir -d correcao=$c; done
O=apt; [ $F = rpm ] && O=dnf; case $alvo in leap*|tumble) O=zypper ;; esac
pede "instalar tree" software/instalar -d origem=$O -d pacote=tree; v 'command -v tree; (rpm -q tree 2>/dev/null || dpkg -l tree) | tail -1'
grep -oE 'name="app" value="[^"]*"' <(pg "$P/painel/maquinas/$ID?aba=software") | sort -u | head -4
envia /painel/configuracao/parametros --data-urlencode "grupo=Segurança dos dispositivos" -d PATCHD_ADMIN_LOCAL_LINUX=suporte
sleep 70; pede "conta de suporte" admin-local/trocar -d x=1; v 'id suporte; sudo passwd -S suporte; sudo ls -laZ /etc/sudoers.d; sudo -l -U suporte | tail -2'
G=$(sql "select max(id) from local_admin_passwords"); envia "/painel/maquinas/$ID/admin-local/$G/revelar" --data-urlencode "motivo=chamado 1234"
SN=$(tr '\n' ' ' < $D/resp | sed 's/&amp;/\&/g; s/&lt;/</g; s/&gt;/>/g; s/&#34;/"/g; s/&#39;/'"'"'/g' | grep -oE '<(pre|code)[^>]*>[^<]{8,40}</(pre|code)>' | head -1 | sed 's/<[^>]*>//g'); echo "FATO senha revelada tem ${#SN} sinais"
printf '%s\n' "$SN" > sn; pega sn /tmp/sn; v 'su suporte -c "id -un" < /tmp/sn 2>&1 | tail -1; su suporte -c "sudo -S -p \"\" id -un" < <(cat /tmp/sn; cat /tmp/sn) 2>&1 | tail -1; rm -f /tmp/sn'
v 'sudo loginctl list-sessions --no-legend | head -3'
pede "buscar atualizações" buscar -d x=1; sql "select reboot_pending, left(report::text,300) from scan_reports order by id desc limit 1"
for _ in $(seq ${VEZES:-30}); do pg "$P/painel/maquinas/$ID?aba=pendencias" -o $D/pag; grep -q 'name="item"\|patch/item' $D/pag && break; sleep 5; done
IT=$(grep -oE 'href="/painel/patch/item[^"]*"' $D/pag | sort -u | sed 's/href="//; s/"$//; s/&amp;/\&/g' | grep -v kernel | head -1); echo "FATO item: $IT ($(grep -oE 'href="/painel/patch/item[^"]*"' $D/pag | sort -u | wc -l) na lista)"
if [ -n "$IT" ]; then
  q=${IT#*\?}; ff=$(echo "$q" | tr '&' '\n' | sed -n 's/^fix=//p'); ii=$(echo "$q" | tr '&' '\n' | sed -n 's/^id=//p')
  envia /painel/patch/aprovar -d "id=$ii" -d "fix=$ff" -d nota=teste; sleep 2
  pg "$P/painel/maquinas/$ID?aba=pendencias" -o $D/pag; N=$(grep -oE 'name="item" value="[^"]*"' $D/pag | head -1 | sed 's/.*value="//; s/"$//'); echo "FATO marcado: $N"
  VOLTAS=200 pede "atualizar" atualizar --data-urlencode "item=$N" -d quando=agora
fi
echo "##### remover pelo painel"; K='/var/lib/dpkg/status (dpkg-query)'; [ $F = rpm ] && K='rpmdb (rpm -qa)'
for _ in $(seq 40); do [ "$(sql "select count(*) from inventory_reports where report::text like '%\"tree\"%'" 2>/dev/null || echo 1)" != 0 ] && break; sleep 5; done
pede "remover tree" software/remover -d nome=tree --data-urlencode "chave=$K"; v 'command -v tree || echo "FATO tree saiu"'
echo "##### terminal e script"; envia /painel/configuracao/parametros --data-urlencode "grupo=Agentes" -d PATCHD_TERMINAL=1; envia "/painel/maquinas/$ID/terminal/abrir" --data-urlencode "motivo=chamado 1234, ver o computador"
envia "/painel/maquinas/$ID/terminal/comando" -d shell=bash -d tempo=60 --data-urlencode 'comando=id -Z; echo erro > /dev/stderr; touch /home/ana/da-ti && echo escrevi; ls -la /tmp | wc -l; systemctl is-active patchd-agent'; sleep 75; sql "select left(command,60), exit_code, replace(output, chr(10), ' / ') from terminal_commands order by id desc limit 1" 2>&1 | cut -c1-500
echo "##### reiniciar"; [ $O = zypper ] && v 'sudo zypper -n install --force systemd glibc 2>&1 | tail -3; ls -la /run/reboot-needed; sudo zypper needs-rebooting | tail -2' || [ $F = deb ] && [ $O = apt ] && v 'sudo touch /var/run/reboot-required' || [ $O = dnf ] && v 'sudo dnf -y -q reinstall glibc systemd dbus-broker >/dev/null 2>&1; sudo dnf needs-restarting -r 2>&1 | tail -2'
pede "buscar" buscar -d x=1; for _ in $(seq 25); do pg "$P/painel/maquinas/$ID" | grep -q '/reiniciar"' && break; sleep 6; done
v 'cat /proc/sys/kernel/random/boot_id'; VOLTAS=3 pede "reiniciar" reiniciar -d aviso=5 -d quando=agora; v 'cat /run/systemd/shutdown/scheduled'
sleep 330; for _ in $(seq 60); do v true && break; sleep 3; done; v 'cat /proc/sys/kernel/random/boot_id; systemctl is-active patchd-agent'; sleep 45; sql "select type, state, left(detail,200) from jobs order by id desc limit 2"
echo "##### o agente se atualiza sozinho"; (cd "$R"; for x in windows/amd64/.exe windows/arm64/.exe linux/amd64/ linux/arm64/ darwin/amd64/ darwin/arm64/; do IFS=/ read o a e <<<"$x"; GOOS=$o GOARCH=$a go build -ldflags "-s -w -X $M/internal/buildinfo.Version=$NOVA -X $M/internal/jobs.PublicKey=$J -X $M/internal/release.PublicKey=$U" -o $D/dist/patchd-agent-$o-$a$e ./cmd/agent; done; $D/patchd-release sign -key $D/release.key -version $NOVA -dist $D/dist -out $D/versoes 2>&1 | head -1; $D/patchd-server release publish $NOVA)
pede "chamar o agente" buscar -d x=1
for _ in $(seq 130); do [ "$(sql "select agent_version from machines limit 1")" = $NOVA ] && break; sleep 5; done; sql "select 'FATO versão do agente: ' || agent_version from machines"; v 'systemctl is-active patchd-agent; ls -laZ /usr/local/sbin/patchd-agent; sudo journalctl -u patchd-agent-update -o cat -q | tail -3'
echo "##### o que o sistema negou"; v 'for b in 0 -1; do sudo journalctl -b $b -q _TRANSPORT=audit -o cat 2>/dev/null | grep -i "avc:.*denied" | cut -c1-260 | sort | uniq -c | sort -rn | head -12; done; sudo journalctl -k -q -o cat | grep -i "apparmor=.DENIED" | cut -c1-260 | head -5; sudo journalctl -u patchd-agent -q -o cat | grep -E "level=(WARN|ERROR)" | cut -c1-300 | tail -12'
grep "level=ERROR" $D/srv.log | cut -c1-300 | head -5; true
