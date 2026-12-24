#!/bin/bash
# A conta de suporte, com o useradd, o chpasswd, o sudo e o PAM de cada distribuição. conta.sh <imagem>
export CGO_ENABLED=0; go test -c -o /tmp/conta.test ./internal/localadmin || exit 1
sudo apparmor_parser -R /etc/apparmor.d/unix-chkpwd 2>/dev/null
cat > /tmp/entra.py <<'P'
import os,pty,select,time,re,sys
def le(fd,ate,t=10):
    b=b""; fim=time.time()+t
    while time.time()<fim:
        r,_,_=select.select([fd],[],[],0.3)
        if r:
            try: b+=os.read(fd,4096)
            except OSError: break
            if re.search(ate,b): break
    return b.decode(errors="replace").replace("\r","")
conta,pw=sys.argv[1],sys.argv[2].encode()
pid,fd=pty.fork()
if pid==0: os.execvp("runuser",["runuser","-u","ana","--","bash","--norc"])
time.sleep(.5); os.write(fd,b"su - "+conta.encode()+b"\n"); le(fd,rb"[Pp]assword: "); os.write(fd,pw+b"\n"); time.sleep(1.5); os.write(fd,b"echo EU=$(id -un)\n"); s=le(fd,rb"EU=[a-z]+|ailure"); print("   su:", re.findall(r"EU=[a-z]+|.*ailure.*",s)[-1:])
if "EU="+conta in s and conta!="root":
    os.write(fd,b"sudo id\n"); le(fd,rb"assword[^\r\n]*: "); os.write(fd,pw+b"\n"); print("   sudo:", re.findall(r"uid=\S+|[Ss]orry.*",le(fd,rb"uid=0[^\r]*|orry")))
os.kill(pid,9)
P
img="$1"; docker pull -q "$img" >/dev/null || exit 1
docker run -d --name cx --privileged -v /tmp/conta.test:/conta.test:ro -v /tmp/entra.py:/entra.py:ro "$img" sh -c 'if command -v apt-get >/dev/null; then apt-get update -qq; DEBIAN_FRONTEND=noninteractive apt-get install -y -qq sudo python3 >/dev/null 2>&1; elif command -v zypper >/dev/null; then for p in sudo python3 shadow util-linux; do zypper -n -q install $p >/dev/null 2>&1; done; else dnf -y -q install sudo python3 util-linux passwd shadow-utils >/dev/null 2>&1; fi; touch /pronto; sleep 3000' >/dev/null
for i in $(seq 100); do docker exec cx test -f /pronto && break; sleep 3; done
docker exec cx sh -c '
useradd -m -s /bin/bash ana; echo "ana:Senha-da-ana-42" | chpasswd; useradd -m -s /bin/bash chefe; (getent group sudo >/dev/null && usermod -aG sudo chefe) || usermod -aG wheel chefe
. /etc/os-release; echo "$PRETTY_NAME"; sudo --version 2>&1 | head -1; ls /usr/sbin/unix_chkpwd /sbin/unix_chkpwd 2>/dev/null | head -1
um=abCD-2efg-HJ3k-mnpq; dois=xyCD-7efg-HJ3k-mnpr
poe() { echo "--- $1 $3"; SONDA_CONTA=$1 SONDA_PW=$2 /conta.test -test.run TestSondaConta -test.v 2>&1 | grep resultado; }
poe suporte $um "(não existe)"; id suporte; sudo -n -l -U suporte | tail -1; python3 /entra.py suporte $um
poe suporte $dois "(de novo)"; python3 /entra.py suporte $dois; echo "   com a de antes:"; python3 /entra.py suporte $um
poe chefe $um "(administrador que já existia)"; python3 /entra.py chefe $um
poe ana $um "(uma pessoa)"; poe bin $um "(do sistema)"
echo "root antes: $(getent shadow root | cut -d: -f2 | cut -c1-3)"; poe root $um; python3 /entra.py root $um
groupadd ti; poe ti $um "(há um grupo com esse nome)"; id ti
getent group sudo wheel; ls /etc/sudoers.d; mv /usr/bin/sudo /usr/bin/sudo.fora; poe outra $um "(sem o sudo)"; id outra; mv /usr/bin/sudo.fora /usr/bin/sudo'
docker rm -f cx >/dev/null
