# suse.sh: o openSUSE de ponta a ponta, com o agente posto pelo rpm do painel: a busca, a correção aprovada, o programa pedido, o que o zypper recusa, o reparo e a trava.
. "$R/sonda/vm/servidor.sh"
Z='sudo zypper -n --no-refresh'
v 'grep PRETTY /etc/os-release; echo "FATO SELinux $(getenforce 2>/dev/null)"; findmnt -no FSTYPE,OPTIONS /; ls -la /etc/products.d; sudo cat /etc/products.d/baseproduct | head -40; sudo zypper -n -q --xmlout products -i | head -20; ls /usr/share/lifecycle/data /var/lib/lifecycle/data 2>&1 | head'
echo "##### um pacote antigo, de propósito"
case $alvo in
leap*) v 'sudo zypper -n -q refresh >/dev/null 2>&1; V=$(sudo zypper -n -q --no-refresh search -s --match-exact --type package curl 2>/dev/null | awk -F"|" "\$2 ~ /^ *curl *\$/ {gsub(/ /,\"\",\$4); print \$4}" | sort -V | head -1); echo "FATO velho curl $V"; sudo zypper -n --no-refresh install --oldpackage --force-resolution "curl=$V" 2>&1 | tail -3; rpm -q curl libcurl4' ;;
tumble) v 'sudo zypper -n -q refresh >/dev/null 2>&1; for d in $(curl -fsSL http://download.opensuse.org/history/ | grep -oE "20[0-9]{6}" | sort -u | tail -12 | head -4); do sudo zypper -n -q ar -G http://download.opensuse.org/history/$d/tumbleweed/repo/oss/ hist-$d; sudo zypper -n -q refresh hist-$d >/dev/null 2>&1; echo "FATO histórico $d"; done; for p in curl vim nano less git-core tar sqlite3 openssl-3 python313-base zypper file; do rpm -q $p >/dev/null 2>&1 || sudo zypper -n -q --no-refresh install $p >/dev/null 2>&1; V=$(sudo zypper -n -q --no-refresh search -s --match-exact --type package $p 2>/dev/null | awk -F"|" "\$2 ~ /^ *$p *\$/ {gsub(/ /,\"\",\$4); print \$4}" | sort -V | uniq); n=$(echo "$V" | wc -l); [ "$n" -ge 2 ] && { o=$(echo "$V" | head -1); echo "FATO velho $p $o de $n"; sudo zypper -n --no-refresh install --oldpackage --force-resolution "$p=$o" 2>&1 | tail -2; k=$((${k:-0}+1)); [ $k -ge 2 ] && break; }; done; for r in $(zypper lr -u | grep -oE "hist-[0-9]+" | sort -u); do sudo zypper -n -q rr $r; done; zypper lr -u | tail -8' ;;
esac
T=$(token 5); baixa $T a.$F; pega a.$F /tmp/a.$F; v "cd /tmp && $poe ./a.$F > /tmp/i.log 2>&1; echo \"FATO pacote, saiu \$?\"; tail -8 /tmp/i.log"; estado
for _ in $(seq 60); do ID=$(sql "select id from machines where capabilities::text like '%diag%' limit 1"); [ -n "$ID" ] && break; sleep 4; done
sql "select 'FATO computador: ' || (state->'linux')::text from machines"; sql "select 'FATO inventário: ' || (report->'os')::text || ' · pacotes: ' || jsonb_array_length(report->'software')::text from inventory_reports order by id desc limit 1"
busca() { pede "$1" buscar -d x=1; for _ in $(seq 20); do sql "select 1 from scan_reports where received_at > now() - interval '3 minutes'" 2>/dev/null | grep -q 1 && break; sleep 3; done; sql "select 'FATO $1: ' || coalesce(report->'scans'->0->>'source','?') || ' · faltam ' || coalesce(jsonb_array_length(report->'scans'->0->'missing')::text,'nulo') || ' · seg ' || (select count(*) from jsonb_array_elements(coalesce(nullif(report->'scans'->0->'missing','null'),'[]'::jsonb)) m where m->>'classification'='security')::text || ' · listas ' || coalesce(report->'scans'->0->>'catalog_checked_at','não') || ' · por dia ' || coalesce(report->'scans'->0->>'no_security_repo','não') || ' · erro ' || left(coalesce(report->'scans'->0->>'error','nenhum'),400) from scan_reports order by id desc limit 1"; }
busca "a busca"
sql "select 'FATO falta: ' || (m->>'id') || ' ' || (m->>'package') || ' ' || coalesce(m->>'installed_version','?') || ' → ' || (m->>'fixed_version') || ' ' || (m->>'classification') || ' ' || coalesce(m->>'severity','-') || ' ' || coalesce((m->'cves')::text,'-') from (select report from scan_reports order by id desc limit 1) r, jsonb_array_elements(report->'scans'->0->'missing') m limit 30" | cut -c1-330
sql "select 'FATO reinício: ' || (report->'reboot')::text from scan_reports order by id desc limit 1" | cut -c1-700
itens() { pg "$P/painel/maquinas/$ID?aba=pendencias" -o $D/pag; grep -oE 'href="/painel/patch/item[^"]*"' $D/pag | sort -u | sed 's/href="//; s/"$//; s/&amp;/\&/g'; }
aprova() { local q=${1#*\?}; ff=$(echo "$q" | tr '&' '\n' | sed -n 's/^fix=//p'); ii=$(echo "$q" | tr '&' '\n' | sed -n 's/^id=//p'); envia /painel/patch/aprovar -d "id=$ii" -d "fix=$ff" -d nota=teste >/dev/null; }
marca() { pg "$P/painel/maquinas/$ID?aba=pendencias" -o $D/pag; grep -oE 'name="item" value="[^"]*"' $D/pag | sed 's/.*value="//; s/"$//' | sort -u; }
for _ in $(seq 40); do [ "$(itens | wc -l)" -ge 1 ] && break; sleep 4; done; echo "FATO itens: $(itens | wc -l): $(itens | sed 's/.*id=//' | tr '\n' ' ' | cut -c1-400)"
pg "$P/painel/maquinas/$ID?aba=pendencias" | tr '\n' ' ' | sed 's/<[^>]*>/ /g; s/  */ /g' | grep -oE '(Catálogo|Avaliação|busca da própria).{0,600}' | head -2 | cut -c1-700
if [ $alvo = tumble ]; then
  echo "##### tudo o que falta, aprovado de uma vez: o computador vai para o dia de hoje"
  itens > lista; while read -r i; do aprova "$i"; done < lista; A=(); while read -r i; do A+=(--data-urlencode "item=$i"); done < <(marca); echo "FATO marcados: ${#A[@]}"
  VOLTAS=400 pede "atualizar tudo" atualizar "${A[@]}" -d quando=agora
else
  echo "##### o pacote que alguém travou, e depois a correção"
  C=$(itens | grep 'id=curl' | head -1); aprova "$C"; N=$(marca | head -1); echo "FATO marcado: $N"; v 'sudo zypper -n addlock curl | tail -1'
  VOLTAS=200 pede "atualizar o travado" atualizar --data-urlencode "item=$N" -d quando=agora; v 'sudo zypper -n removelock curl | tail -1; rpm -q curl'
  VOLTAS=200 pede "atualizar" atualizar --data-urlencode "item=$N" -d quando=agora; v 'rpm -q curl libcurl4; sudo tail -3 /var/log/zypp/history | cut -c1-200'
fi
busca "a busca depois"; echo "FATO itens: $(itens | wc -l): $(itens | sed 's/.*id=//' | tr '\n' ' ' | cut -c1-400)"
echo "##### programas"
pede "instalar da lista" software/instalar -d app=ferramentas-de-rede; v 'for c in dig netstat traceroute tcpdump; do echo "FATO $c $(command -v $c || ls /usr/sbin/$c 2>/dev/null)"; done'
pede "instalar pelo nome" software/instalar -d origem=zypper -d pacote=htop
pede "o que não existe" software/instalar -d origem=zypper -d pacote=nao-existe-xyz
v "$Z install postfix > /dev/null 2>&1; rpm -q postfix"; pede "o que tiraria outro" software/instalar -d origem=zypper -d pacote=exim; v 'rpm -q postfix exim'
pede "fontes" software/instalar -d app=fontes-office; v 'fc-list 2>/dev/null | grep -iE "carlito|caladea|liberation" | sed "s/:.*style/ style/" | sort -u | head -6; rpm -qa | grep -iE "caladea|carlito|liberation"'
for _ in $(seq 40); do [ "$(sql "select count(*) from inventory_reports where report::text like '%\"htop\"%'")" != 0 ] && break; sleep 5; done
pede "remover htop" software/remover -d nome=htop --data-urlencode "chave=rpmdb (rpm -qa)"; v 'command -v htop || echo "FATO htop saiu"'
echo "##### o reparo"; pede "diagnóstico" diagnostico -d x=1; sql "select 'FATO diagnóstico: ' || (data->'linux')::text from machine_diagnostics order by job_id desc limit 1" 2>&1 | cut -c1-600
pede "reparo sem defeito" corrigir -d correcao=pacotes-linux
v "$Z install tmux >/dev/null 2>&1; L=\$(rpm -q --requires tmux | grep -oE 'libevent[a-z_]*-2\\.1\\.so\\.[0-9]+' | head -1); P=\$(rpm -q --whatprovides \"\$L()(64bit)\" --qf '%{NAME}\\n' | head -1); sudo rpm -e --nodeps \$P; echo \"FATO tirei \$P\"; tmux -V 2>&1 | tail -1"
pede "reparo da dependência" corrigir -d correcao=pacotes-linux; v 'tmux -V 2>&1 | tail -1'
v 'for p in less curl; do V=$(sudo zypper -n -q --no-refresh search -s --match-exact --type package $p 2>/dev/null | awk -F"|" "\$2 ~ /^ *$p *\$/ {gsub(/ /,\"\",\$4); print \$4}" | sort -V | uniq | head -1); N=$(rpm -q --qf "%{VERSION}-%{RELEASE}" $p); echo "FATO $p $N, velho $V"; [ -n "$V" ] && [ "$V" != "$N" ] && { sudo zypper -n --no-refresh --pkg-cache-dir /tmp/pk download "$p=$V" >/dev/null 2>&1; X=$(sudo find /tmp/pk -name "$p-*.rpm" | head -1); sudo rpm -i --force --nodeps --justdb "$X"; rpm -q $p; echo $p > /tmp/dobrado; break; }; done'
pede "reparo do duplicado" corrigir -d correcao=pacotes-linux
v "D=\$(cat /tmp/dobrado 2>/dev/null || echo less); $Z install --force \$D 2>&1 | tail -3; echo \"FATO sobrou \$(rpm -q \$D | wc -l) \$D\""
echo "##### a trava"; v '(nohup sudo sh -c "sleep 45 | zypper shell" >/dev/null 2>&1 &); sleep 4; sudo cat /run/zypp.pid; echo'; S0=$SECONDS; busca "com o zypper ocupado"; echo "FATO esperou $((SECONDS-S0))s"
v "$Z install PackageKit PackageKit-backend-zypp >/dev/null 2>&1; rpm -q PackageKit; (nohup sudo timeout 60 pkcon refresh force >/dev/null 2>&1 &); sleep 2; systemctl is-active packagekit; sudo cat /run/zypp.pid"; busca "com a loja de programas aberta"
echo "##### o administrador temporário, com o sudo que pede a senha do root"; v 'sudo useradd -m -s /bin/bash bia; echo "bia:Prov1soria-xyz" | sudo chpasswd; sudo -l -U bia | tail -2; sudo install -d -m 700 /home/bia/.ssh; sudo cp ~/.ssh/authorized_keys /home/bia/.ssh/; sudo chown -R bia: /home/bia/.ssh; sudo restorecon -R /home/bia/.ssh 2>/dev/null; true'
(ssh -q -o StrictHostKeyChecking=no -o UserKnownHostsFile=/dev/null -i k -p 2222 bia@127.0.0.1 'sleep 2400' > /dev/null 2>&1 &); sleep 4; v 'loginctl list-sessions --no-legend'; pede "a sessão aparece" buscar -d x=1
pede "administrador por um tempo" admin-tempo -d conta=bia -d minutos=15 --data-urlencode "motivo=chamado 1234"; v 'sudo ls -la /etc/sudoers.d; echo "Prov1soria-xyz" | su bia -c "sudo -S -p \"\" id -un" 2>&1 | tail -1'
echo "##### o núcleo e o reinício"; v "[ $alvo = leap156 ] || $Z install --force kernel-default-base 2>&1 | tail -3; sudo zypper -n needs-rebooting; ls -la /run/reboot-needed 2>&1"; v "$Z update --auto-agree-with-licenses 2>&1 | tail -4; ls -la /run/reboot-needed 2>&1; ls /boot | grep vmlinuz; uname -r"
busca "com o núcleo novo"; sql "select 'FATO reinício: ' || (report->'reboot')::text from scan_reports order by id desc limit 1" | cut -c1-700
for _ in $(seq 25); do pg "$P/painel/maquinas/$ID" | grep -q '/reiniciar"' && break; sleep 6; done
v 'cat /proc/sys/kernel/random/boot_id'; VOLTAS=3 pede "reiniciar" reiniciar -d aviso=5 -d quando=agora; sleep 330; for _ in $(seq 60); do v true && break; sleep 3; done
v 'cat /proc/sys/kernel/random/boot_id; uname -r; systemctl is-active patchd-agent; ls /boot | grep vmlinuz'; sleep 45; sql "select type, state, left(detail,200) from jobs order by id desc limit 1"
echo "##### o que sairia sem ninguém reclamar"; v 'for p in $(rpm -qa --qf "%{NAME}\n" | grep -v gpg-pubkey | sort -u); do sudo rpm -e --test $p >/dev/null 2>&1 && printf "%s " $p; done; echo'
echo "##### o que o sistema negou"; v 'for b in 0 -1; do sudo journalctl -b $b -q _TRANSPORT=audit -o cat 2>/dev/null | grep -i "avc:.*denied" | cut -c1-260 | sort | uniq -c | sort -rn | head -12; done; sudo journalctl -k -q -o cat | grep -i "apparmor=.DENIED" | cut -c1-260 | head -5; sudo journalctl -u patchd-agent -q -o cat | grep -E "level.:.(WARN|ERROR)" | cut -c1-400 | tail -25'
grep -E "level=(WARN|ERROR)" $D/srv.log | cut -c1-300 | sort | uniq -c | sort -rn | head -12; sql "select id, type, state, extract(epoch from finished_at-created_at)::int || ' s' from jobs order by id"; true
