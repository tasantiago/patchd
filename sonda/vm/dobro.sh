# dobro.sh: a atualização que parou no meio deixa o pacote em duas versões, e o "Reparar" do painel termina.
. "$R/sonda/vm/servidor.sh"
Z='sudo zypper -n --no-refresh'
v 'sudo zypper -n -q refresh >/dev/null 2>&1; echo listas'
T=$(token 5); baixa $T a.$F >/dev/null; pega a.$F /tmp/a.$F; v "cd /tmp && $poe ./a.$F > /tmp/i.log 2>&1; echo \"FATO pacote, saiu \$?\""
for _ in $(seq 60); do ID=$(sql "select id from machines where capabilities::text like '%diag%' limit 1"); [ -n "$ID" ] && break; sleep 4; done
for _ in $(seq 60); do [ "$(sql "select count(*) from scan_reports")" -gt 0 ] && break; sleep 3; done; echo "FATO buscas recebidas: $(sql "select count(*) from scan_reports")"
echo "##### os que têm versão antiga à mão"
case $alvo in
tumble) v 'mkdir -p /tmp/pk && cd /tmp/pk && for d in $(curl -fsSL http://download.opensuse.org/history/ | grep -oE "20[0-9]{6}" | sort -u | tail -14 | head -3); do for p in nano vim-small sudo; do [ -s $p.rpm ] && continue; f=$(curl -fsSL http://download.opensuse.org/history/$d/tumbleweed/repo/oss/x86_64/ | grep -oE "$p-[0-9][^\"<>]*x86_64\.rpm" | head -1); [ -n "$f" ] && ! rpm -q "${f%.rpm}" >/dev/null 2>&1 && curl -fsSL -o $p.rpm "http://download.opensuse.org/history/$d/tumbleweed/repo/oss/x86_64/$f" && echo "FATO velho $f"; done; done; ls -la /tmp/pk' ;;
*) v 'mkdir -p /tmp/pk && cd /tmp/pk && for p in curl less sudo; do V=$(sudo zypper -n -q --no-refresh search -s --match-exact --type package $p 2>/dev/null | awk -F"|" "\$2 ~ /^ *$p *\$/ {gsub(/ /,\"\",\$4); print \$4}" | sort -V | uniq | head -1); N=$(rpm -q --qf "%{VERSION}-%{RELEASE}" $p); echo "FATO $p $N, velho $V"; sudo zypper -n --no-refresh install $p >/dev/null 2>&1; [ "$V" != "$N" ] && { sudo zypper -n --no-refresh --pkg-cache-dir /tmp/pk/$p download "$p=$V" >/dev/null 2>&1; sudo find /tmp/pk/$p -name "$p-*.rpm" -exec cp {} /tmp/pk/$p.rpm \; ; }; done; ls -la /tmp/pk/*.rpm' ;;
esac
v 'cd /tmp/pk && for p in *.rpm; do n=${p%.rpm}; rpm -q $n >/dev/null 2>&1 || sudo zypper -n --no-refresh install $n >/dev/null 2>&1; done; sudo zypper -n --no-refresh update $(ls *.rpm | sed s/.rpm//) 2>&1 | tail -2; for p in *.rpm; do sudo rpm -i --force --nodeps --noscripts $p; echo "FATO dobrado: $(rpm -q ${p%.rpm} | tr "\n" " ")"; echo ${p%.rpm}; done | tee /tmp/dobrados'
echo "##### o plano do zypper, e o que o diagnóstico diz"
v 'n=$(grep -v FATO /tmp/dobrados); a=; for p in $n; do a="$a $p=$(rpm -q --qf "%{VERSION}-%{RELEASE}\n" $p | sort -V | tail -1)"; done; echo "FATO pedido:$a"; sudo zypper -n --quiet --xmlout install --dry-run --force $a | cut -c1-900'
pede "diagnóstico" diagnostico -d x=1
echo "##### o reparo"
VOLTAS=200 pede "reparo da atualização interrompida" corrigir -d correcao=pacotes-linux
v 'for p in $(grep -v FATO /tmp/dobrados); do echo "FATO agora: $(rpm -q $p | tr "\n" " ")"; rpm -V $p && echo "FATO $p inteiro"; done; curl --version | head -1; sudo -V | head -1'
VOLTAS=200 pede "de novo" corrigir -d correcao=pacotes-linux
echo "##### a versão que não está mais nos repositórios"
v 'p=$(grep -v FATO /tmp/dobrados | head -1); sudo rpm -i --force --nodeps --noscripts /tmp/pk/$p.rpm; rpm -q $p; for r in $(zypper lr | awk -F"|" "\$1 ~ /^ *[0-9]/ {print \$1}"); do sudo zypper -n -q mr -d $r; done; zypper lr | head -5'
VOLTAS=200 pede "sem repositório" corrigir -d correcao=pacotes-linux
echo "##### o registro do agente"; v 'sudo journalctl -u patchd-agent -o cat --no-pager -q | grep -E "WARN|ERROR" | cut -c1-500 | tail; sudo ausearch -m avc -ts boot 2>/dev/null | grep -c denied'
true
