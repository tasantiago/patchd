#!/bin/bash
# fatos.sh: as respostas de verdade do zypper e do rpm. Roda como root dentro do contêiner ou da máquina virtual.
export LC_ALL=C LANG=C; T=/tmp/f; mkdir -p $T
arq() { gzip -9c "$2" | base64 -w 3000 | sed "s#^#ARQ $1 #"; }
roda() { local n=$1 c a b; shift; a=$(date +%s%N); timeout 240 "$@" > $T/$n.out 2> $T/$n.err; c=$?; b=$(date +%s%N); echo "FATO $n codigo=$c tempo=$(( (b-a)/1000000 ))ms saida=$(wc -c < $T/$n.out) erro=$(wc -c < $T/$n.err) :: $*" | cut -c1-300; [ "$(wc -c < $T/$n.out)" -lt 1500000 ] && arq $n.out $T/$n.out; [ -s $T/$n.err ] && arq $n.err $T/$n.err; return 0; }
Z="zypper --non-interactive"; X="zypper --non-interactive --quiet --xmlout"
roda osrelease cat /etc/os-release
roda versoes sh -c 'zypper --version; rpm --version; rpm -q libzypp libsolv-tools-base libsolv-tools; uname -r; id'
roda repos $X lr -d
roda arquivos sh -c 'ls -la /etc/zypp /etc/zypp/repos.d /etc/zypp/services.d /etc/zypp/vendors.d /usr/etc/zypp /usr/share/zypp 2>&1; for f in /etc/zypp/repos.d/* /etc/zypp/services.d/* /etc/zypp/locks; do echo "## $f"; cat $f; done; for f in /etc/zypp/zypp.conf /usr/etc/zypp/zypp.conf /etc/zypp/zypper.conf; do echo "## $f"; grep -vE "^[[:space:]]*(#|$)" $f; done' 
roda refresh $Z refresh
roda refreshx $X refresh
roda lp $X list-patches
roda lu $X list-updates
roda luall $X list-updates --all
roda pchk $X patch-check
roda nr zypper needs-rebooting
roda rpmqa rpm -qa --qf '%{NAME}\t%{EPOCH}\t%{VERSION}\t%{RELEASE}\t%{ARCH}\t%{SOURCERPM}\t%{INSTALLTIME}\t%{VENDOR}\n'
P=$(grep -oE 'name="[^"]*"[^>]*kind="patch"|kind="patch" name="[^"]*"' $T/lp.out | grep -oE 'name="[^"]*"' | sed 's/name="//; s/"//' | sort -u)
echo "FATO patches pendentes: $(echo $P | wc -w)"
[ -n "$P" ] && { roda pinfo $Z --quiet --no-refresh info -t patch $P; roda pinfox $X --no-refresh info -t patch $(echo $P | cut -d' ' -f1-2); }
roda dryup $Z --no-refresh update --dry-run --details
roda dryupx $X --no-refresh update --dry-run --details
roda drypatch $X --no-refresh patch --dry-run --category security
roda drydup $X --no-refresh dup --dry-run
echo "##### um pacote de versão antiga, para haver o que atualizar"
for p in curl vim xz sqlite3 openssl tar less nano; do n=$($X --no-refresh search -s -x -t package $p 2>/dev/null | grep -oE 'edition="[^"]*"' | sort -u | wc -l); echo "FATO versoes de $p: $n"; [ "$n" -gt 1 ] && PK=${PK:-$p}; done
PK=${PK:-curl}; roda busca $X --no-refresh search -s -x -t package $PK naoexiste-xyz vlc gimp
roda buscanada $X --no-refresh search -s -x -t package naoexiste-xyz
OLD=$($X --no-refresh search -s -x -t package $PK 2>/dev/null | grep -oE 'edition="[^"]*"' | sed 's/edition="//; s/"//' | sort -uV | head -1); echo "FATO escolhido $PK $OLD"
roda velho $Z --no-refresh install --oldpackage --force-resolution $PK=$OLD
rpm -q $PK
roda lp2 $X --no-refresh list-patches
roda lu2 $X --no-refresh list-updates
P=$(grep -oE 'name="[^"]*"' $T/lp2.out | sed 's/name="//; s/"//' | sort -u); [ -n "$P" ] && roda pinfo2 $Z --quiet --no-refresh info -t patch $P
roda upnada $X --no-refresh update naoexiste-xyz
roda upnaoinst $X --no-refresh update nano
roda upsim $X --no-refresh update --dry-run $PK
roda upvai $Z --no-refresh update --auto-agree-with-licenses $PK
rpm -q $PK
roda updenovo $Z --no-refresh update $PK
roda innada $X --no-refresh install naoexiste-xyz
roda insim $X --no-refresh install --dry-run --auto-agree-with-licenses htop
roda invai $Z --no-refresh install --auto-agree-with-licenses htop
roda indenovo $Z --no-refresh install htop
roda verify $X --no-refresh verify --dry-run
roda rpmva rpm -Va --nofiles --nodigest --nosignature
echo "##### pacote com trava (addlock)"
$Z --no-refresh install --oldpackage --force-resolution $PK=$OLD >/dev/null 2>&1; $Z addlock $PK
roda ll $X locks; roda lplock $X --no-refresh list-patches; roda lulock $X --no-refresh list-updates; roda uplock $Z --no-refresh update $PK; $Z removelock $PK
echo "##### um repositório de fora que não responde"
$Z addrepo -f http://repo.exemplo.invalid/programa morto
roda mortoref $Z refresh; roda mortolu $X list-updates; roda mortolp $X list-patches; roda mortolunr $X --no-refresh list-updates; roda mortoup $Z update $PK; rpm -q $PK
roda mortorefs $Z refresh --repo morto
$Z modifyrepo -d morto; roda mortodes $X list-updates; $Z removerepo morto
echo "##### a trava de outro zypper"
(sleep 25 | zypper shell >/dev/null 2>&1) & sleep 4
roda travaarq sh -c 'ls -la /run/zypp.pid /var/run/zypp.pid /run/zypp* 2>&1; cat /run/zypp.pid 2>/dev/null; echo; ps -ef | grep -i zypp | head'
roda trava $X --no-refresh list-updates; roda travain $Z --no-refresh update $PK
roda travaespera env ZYPP_LOCK_TIMEOUT=60 zypper --non-interactive --quiet --xmlout --no-refresh list-updates
wait
echo "##### o catálogo por dentro"
roda cache sh -c 'ls -laR /var/cache/zypp | head -120; ls -la /var/lib/zypp; ls -la --time-style=full-iso /var/cache/zypp/raw/*/cookie /var/cache/zypp/raw/*/repodata/repomd.xml'
roda soquetes sh -c 'systemctl --version | head -1; command -v systemd-run apparmor_parser aa-status getenforce sestatus snapper transactional-update kdialog zenity notify-send python3 sudo iptables nft firewall-cmd'
