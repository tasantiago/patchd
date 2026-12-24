#!/bin/bash
# grupos.sh: cada programa da lista do Linux com o nome do openSUSE, numa instalação simulada; os que precisam de um comando, de verdade. E o reparo.
export LC_ALL=C; . /etc/os-release; echo "FATO versao $PRETTY_NAME"
Z="zypper -n --no-refresh"
zypper -n -q --gpg-auto-import-keys refresh >/dev/null 2>&1
echo "##### caladea e carlito"; $Z search caladea carlito crosextra | tail -8
echo "##### quem traz o quê"; for a in /usr/bin/gst-launch-1.0 /usr/bin/netstat /usr/bin/certutil /usr/sbin/pcscd /usr/bin/dig /usr/bin/zenity /usr/bin/wireshark /usr/sbin/nft /usr/bin/notify-send /usr/bin/xdotool; do echo "FATO $a: $($Z -q search --provides --match-exact $a 2>/dev/null | awk -F'|' 'NR>2{gsub(/ /,"",$2); print $2}' | sort -u | tr '\n' ' ')"; done
$Z info --requires NetworkManager-applet-openvpn 2>/dev/null | grep -A12 Requires | head -14
sim() { n=$1; shift; $Z install --dry-run --auto-agree-with-licenses "$@" > /tmp/sim 2>&1; c=$?; echo "FATO grupo $n: $c | $(grep -E 'to install|to upgrade|Nothing to do|not found|Problem' /tmp/sim | head -2 | tr '\n' ' ') | sai: $(sed -n '/REMOVED/,/^$/p' /tmp/sim | tr '\n' ' ')"; }
sim firefox MozillaFirefox MozillaFirefox-translations-common
sim thunderbird MozillaThunderbird MozillaThunderbird-translations-common
sim libreoffice libreoffice-writer libreoffice-calc libreoffice-impress libreoffice-l10n-pt_BR
sim remmina remmina remmina-plugin-rdp remmina-plugin-vnc
sim openvpn NetworkManager-applet-openvpn
sim openconnect NetworkManager-applet-openconnect
sim token pcsc-lite pcsc-ccid opensc mozilla-nss-tools
sim pastas cifs-utils samba-client gvfs-backend-samba
sim fontes google-carlito-fonts google-caladea-fonts liberation-fonts
sim fontes2 google-carlito-fonts google-carlito-fonts liberation-fonts
sim corretor myspell-pt_BR
sim nextcloud nextcloud-desktop
sim wireshark wireshark-ui-qt
sim rede bind-utils traceroute tcpdump net-tools-deprecated
sim zenity zenity
sim leitor gstreamer gstreamer-utils gstreamer-plugin-pipewire gstreamer-plugins-base gstreamer-plugins-good
for p in chromium gimp inkscape vlc audacity kdenlive evince okular xournalpp pdfarranger simple-scan hplip keepassxc telegram-desktop flameshot filezilla putty 7zip git gparted gnome-disk-utility deja-dup java-21-openjdk; do sim $p $p; done
echo "##### de verdade"; $Z install --auto-agree-with-licenses gstreamer gstreamer-utils net-tools-deprecated mozilla-nss-tools nftables tmux myspell-pt_BR > /tmp/inst 2>&1; echo "FATO instalar de verdade $?"
for c in gst-launch-1.0 gst-inspect-1.0 netstat certutil nft; do echo "FATO $c em $(command -v $c)"; done; rpm -ql myspell-pt_BR | grep -E "\.(aff|dic)$" | head
echo "##### dependência que falta"; L=$(rpm -q --requires tmux | grep -oE 'libevent[a-z_]*-2\.1\.so\.[0-9]+' | head -1); P=$(rpm -q --whatprovides "$L()(64bit)" --qf '%{NAME}\n' | head -1); echo "FATO tiro $P"; rpm -e --nodeps "$P"
rpm -Va --nofiles --nodigest --nosignature 2>&1 | head -5
$Z -q --xmlout verify --dry-run; echo "FATO verify simulado $?"
$Z verify; echo "FATO verify $?"; rpm -Va --nofiles --nodigest --nosignature; echo "FATO depois rpm -Va $?"
echo "##### o conflito que o verify acha"; rpm -e --nodeps "$P"; zypper -n addlock "$P" >/dev/null; $Z -q --xmlout verify --dry-run; echo "FATO verify travado $?"; zypper -n removelock "$P" >/dev/null; $Z verify >/dev/null 2>&1
echo "##### o mesmo pacote em duas versões"
for p in less nano vim-small curl tar xz sqlite3; do v=$($Z -q search -s --match-exact --type package $p 2>/dev/null | awk -F'|' 'NR>2{gsub(/ /,"",$4); print $4}' | sort -V | uniq | head -1); n=$(rpm -q --qf '%{VERSION}-%{RELEASE}' $p 2>/dev/null) || continue; [ -n "$v" ] && [ "$v" != "$n" ] && break; v=; done
echo "FATO pacote $p tem $n, velho $v"
if [ -n "$v" ]; then zypper -n --no-refresh --pkg-cache-dir /tmp/pk download "$p=$v" > /tmp/dl 2>&1; echo "FATO download $?"; R=$(find /tmp/pk /var/cache/zypp/packages -name "$p-$v*.rpm" 2>/dev/null | head -1); echo "FATO rpm $R"; rpm -i --force --nodeps --justdb "$R"; rpm -q $p
$Z verify --dry-run | tail -5; echo "FATO verify com duas $?"; $Z install --force $p | tail -12; echo "FATO install --force ${PIPESTATUS[0]}"; rpm -q $p; echo "FATO sobrou $(rpm -q $p | wc -l)"; fi
echo "##### núcleos"; vs=$($Z -q search -s --match-exact --type package kernel-default-base 2>/dev/null | awk -F'|' 'NR>2{gsub(/ /,"",$4); print $4}' | sort -V | uniq | tail -2); echo "FATO nucleos $vs"
for v in $vs; do $Z install --auto-agree-with-licenses --no-recommends "kernel-default-base=$v" > /tmp/k 2>&1; echo "FATO nucleo $v: $?"; done; rpm -qa 'kernel-default*'; ls /boot | head -20; ls -d /usr/lib/modules/* /lib/modules/* 2>/dev/null
for k in $(ls /boot | sed -n 's/^vmlinuz-//p'); do echo "FATO dono de $k: $(rpm -qf --qf '%{NAME}=%{VERSION}-%{RELEASE}\n' /usr/lib/modules/$k/vmlinuz /boot/vmlinuz-$k 2>&1 | tr '\n' ' ')"; done
k=$(ls /boot | sed -n 's/^vmlinuz-//p' | sort -V | head -1); m=$(rpm -qf --qf '%{NAME}=%{VERSION}-%{RELEASE}\n' /usr/lib/modules/$k/vmlinuz /boot/vmlinuz-$k 2>/dev/null | grep '^kernel-' | head -1)
[ -n "$m" ] && { $Z remove "$m" | tail -8; echo "FATO tirar $m: ${PIPESTATUS[0]}"; rpm -qa 'kernel-default*'; ls /boot | grep vmlinuz; }
exit 0
