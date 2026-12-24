#!/bin/bash
# O administrador por tempo limitado, com o sudo e o polkit de cada distribuição. sudo.sh <imagem>
export CGO_ENABLED=0; go build -o /tmp/agente ./cmd/agent || exit 1; cp sonda/pk3.py /tmp/pk3.py; chmod 644 /tmp/pk3.py
sudo apparmor_parser -R /etc/apparmor.d/unix-chkpwd 2>/dev/null # o AppArmor do Ubuntu 24.04 do CI quebra o PAM do Rocky 9 e do Alma 10 no contêiner
img="$1"; docker pull -q "$img" >/dev/null || exit 1
docker run -d --name cx --privileged --cgroupns=private --tmpfs /run -v /tmp/agente:/agente:ro -v /tmp/pk3.py:/pk3.py:ro "$img" sh -c 'if command -v apt-get >/dev/null; then apt-get update -qq; DEBIAN_FRONTEND=noninteractive apt-get install -y -qq systemd systemd-sysv dbus sudo python3 >/dev/null 2>&1; DEBIAN_FRONTEND=noninteractive apt-get install -y -qq polkitd pkexec >/dev/null 2>&1 || DEBIAN_FRONTEND=noninteractive apt-get install -y -qq policykit-1 >/dev/null 2>&1; elif command -v zypper >/dev/null; then for p in systemd dbus-1 sudo polkit python3 util-linux shadow; do zypper -n -q install $p >/dev/null 2>&1; done; else dnf -y -q install systemd sudo polkit python3 util-linux passwd >/dev/null 2>&1; fi; exec /usr/lib/systemd/systemd' >/dev/null
for i in $(seq 80); do docker exec cx systemctl is-system-running 2>/dev/null | grep -q "running\|degraded" && break; sleep 3; done
docker exec cx sh -c '
useradd -m -s /bin/bash ana 2>&1; U=$(id -u ana); echo "ana = $U"; echo "ana:Senha-da-ana-42" | chpasswd; useradd -m chefe; (getent group sudo >/dev/null && usermod -aG sudo chefe) || usermod -aG wheel chefe
sudo --version 2>&1 | head -1; (dpkg -l polkitd policykit-1 2>/dev/null || rpm -q polkit) | tail -1; ls -d /etc/polkit-1/* 2>/dev/null; systemctl start polkit; systemctl is-active polkit
tenta() { runuser -u ana -- sh -c "echo Senha-da-ana-42 | sudo -S -k -p \"\" id 2>&1" | tail -1; python3 /pk3.py 2>&1 | sed "s/^/   /"; }
echo "--- chefe:"; sudo -n -l -U chefe | tail -1; echo "--- ana:"; sudo -n -l -U ana; echo "codigo $?"
echo "--- sem a regra"; tenta
/agente admin-tempo-sistema dar $U ana $(( $(date +%s) + 45 )); echo "dar=$?"; ls /etc/sudoers.d /etc/polkit-1/rules.d /etc/polkit-1/localauthority.conf.d 2>/dev/null; cat /etc/sudoers.d/patchd-tempo-$U /etc/polkit-1/localauthority.conf.d/99-patchd-tempo.conf 2>/dev/null
echo "--- lista:"; sudo -n -l -U ana | tail -1; sleep 2
echo "--- com a regra"; tenta
sleep 46; echo "--- depois do prazo, com o arquivo ainda la"; tenta
/agente admin-tempo-sistema tirar $U; echo "tirar=$?"; ls /etc/sudoers.d /etc/polkit-1/rules.d /etc/polkit-1/localauthority.conf.d 2>/dev/null'
docker rm -f cx >/dev/null
