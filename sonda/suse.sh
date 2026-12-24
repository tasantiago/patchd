#!/bin/bash
# O sudo, o polkit e o zypper do openSUSE. suse.sh <imagem>
img="$1"; docker pull -q "$img" >/dev/null || exit 1
docker run --rm --privileged "$img" sh -c '
. /etc/os-release; echo "== $PRETTY_NAME | $ID | $VERSION_ID | $ID_LIKE | $CPE_NAME"
zypper --version; for p in sudo python3 shadow util-linux polkit; do echo "-- instalar $p"; zypper -n install $p 2>&1 | tail -4; done
echo "== sudoers"; ls -la /etc/sudoers /usr/etc/sudoers /etc/sudoers.d /usr/etc/sudoers.d 2>&1; for f in /etc/sudoers /usr/etc/sudoers; do [ -f $f ] && echo "# $f" && grep -vE "^[[:space:]]*(#[^i]|#$|$)" $f; done
useradd -m ana; useradd -m chefe; getent group wheel sudo; groupadd -f wheel; usermod -aG wheel chefe
echo "== sudo -l ana"; sudo -n -l -U ana; echo "codigo $?"; echo "== sudo -l chefe"; sudo -n -l -U chefe
printf "Defaults:ana !targetpw\nana ALL=(ALL:ALL) ALL\n" > /tmp/r1; printf "Defaults:#$(id -u ana) !targetpw\n#$(id -u ana) ALL=(ALL:ALL) NOTAFTER=20300101000000Z ALL\n" > /tmp/r2; ls -la /usr/sbin/visudo; for r in r1 r2; do visudo -cf /tmp/$r; echo "visudo $r: $?"; done
mkdir -p /etc/sudoers.d; install -m 0440 /tmp/r2 /etc/sudoers.d/patchd-teste; echo "== ana com a regra pelo numero"; sudo -n -l -U ana; echo "== chefe depois"; sudo -n -l -U chefe
echo "== polkit"; ls /etc/polkit-1/rules.d /usr/share/polkit-1/rules.d /etc/polkit-1/localauthority.conf.d 2>&1 | head -20; grep -rl addAdminRule /usr/share/polkit-1/rules.d /etc/polkit-1/rules.d 2>/dev/null | while read f; do echo "# $f"; grep -A4 addAdminRule $f; done; ls /etc/pam.d | tr "\n" " "; ls -la /usr/sbin/unix_chkpwd /sbin/unix_chkpwd /usr/sbin/useradd /usr/sbin/chpasswd /usr/bin/install /usr/bin/getent /bin/bash 2>&1
echo "== zypper"; time zypper -n -q --xmlout list-updates -t package 2>&1 | head -c 1500; echo; zypper -n -q --xmlout list-patches 2>&1 | head -c 1500; echo; zypper -n -q --xmlout list-patches --cve 2>&1 | head -c 1200; echo; zypper needs-rebooting; echo "needs-rebooting $?"; rpm -q rpm zypper glibc'
