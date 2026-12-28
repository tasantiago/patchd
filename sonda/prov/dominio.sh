#!/bin/bash
# dominio.sh: o computador entra no domínio pela resposta, com o arquivo do djoin (aqui, feito pelo Samba), sem senha nenhuma no pen drive.
MODO=kms; CONTA=suporte; B=https://software-static.download.prss.microsoft.com/dbazure; export IDIOMA=pt-BR
export ISO_USADA=$B/888969d5-f34g-4e03-ac9d-1f9786c66749/26200.6584.250915-1905.25h2_ge_release_svc_refresh_CLIENT_CONSUMER_x64FRE_pt-br.iso
. sonda/prov/comum.sh; kit apagar
sudo DEBIAN_FRONTEND=noninteractive apt-get install -y -qq samba samba-ad-dc smbclient winbind krb5-user python3-samba ldb-tools dnsutils >/dev/null 2>&1; samba --version
sudo systemctl stop smbd nmbd winbind samba-ad-dc 2>/dev/null; sudo mv /etc/samba/smb.conf /etc/samba/smb.antes; IP=$(hostname -I | awk '{print $1}'); SA='Senha-de-Teste-1'
sudo hostnamectl set-hostname dc1; echo "$IP dc1.exemplo.teste dc1" | sudo tee -a /etc/hosts >/dev/null
sudo samba-tool domain provision --realm=EXEMPLO.TESTE --domain=EXEMPLO --server-role=dc --dns-backend=SAMBA_INTERNAL --adminpass="$SA" --host-ip=$IP --option="interfaces=lo $IP" --option="bind interfaces only=yes" --option="dns forwarder=168.63.129.16" 2>&1 | tail -5
sudo cp /var/lib/samba/private/krb5.conf /etc/krb5.conf; sudo sh -c "samba -D"; sleep 8; sudo rm -f /etc/resolv.conf; printf "nameserver $IP\nsearch exemplo.teste\n" | sudo tee /etc/resolv.conf; dig +short SRV _ldap._tcp.exemplo.teste @$IP
sudo samba-tool user create ana.souza "$SA" 2>&1 | tail -1; sudo samba-tool domain passwordsettings set --max-pwd-age=0 2>&1 | tail -1
sudo net offlinejoin provision domain=exemplo.teste machine_name=PC-041200 dcname=dc1.exemplo.teste savefile=/tmp/blob.txt printblob -U "Administrator%$SA" 2>&1 | cut -c1-200 | tail -5
sudo chmod 644 /tmp/blob.txt; ls -la /tmp/blob.txt; file /tmp/blob.txt; xxd /tmp/blob.txt | head -3
python3 - <<'PY'
import re
b=open('/tmp/blob.txt','rb').read(); t=(b.decode('utf-16') if b[:2]==b'\xff\xfe' else b.decode('ascii','ignore')).strip('\0\r\n '); print('FATO blob',len(b),'bytes, texto',len(t),t[:24])
import sys
open('/tmp/k/patchd/dominio.txt','wb').write(b)
a='/tmp/k/patchd/agente.cmd'; t2=open(a,newline='').read(); k=t2.rindex('exit /b 0'); open(a,'w',newline='').write(t2[:k]+'djoin /requestodj /loadfile %1\\patchd\\dominio.txt /windowspath %WINDIR% /localos > %WINDIR%\\Setup\\Scripts\\djoin.txt 2>&1\r\n'+t2[k:])
a='/tmp/k/patchd/no-fim.cmd'; t=open(a,newline='').read(); k=t.index('if not exist'); open(a,'w',newline='').write(t[:k]+'nltest /sc_verify:exemplo.teste > %WINDIR%\\Setup\\Scripts\\dominio.txt 2>&1\r\nnltest /sc_change_pwd:exemplo.teste >> %WINDIR%\\Setup\\Scripts\\dominio.txt 2>&1\r\nnltest /sc_verify:exemplo.teste >> %WINDIR%\\Setup\\Scripts\\dominio.txt 2>&1\r\nnltest /dsgetdc:exemplo.teste >> %WINDIR%\\Setup\\Scripts\\dominio.txt 2>&1\r\n'+t[k:])
PY
[ "$1" = troca ] && python3 sonda/prov/troca.py troca >/dev/null; cat /tmp/k/patchd/agente.cmd
grep -v '^#' sonda/prov/ciclo.sh | sed 's/^MODO=$1; CONTA=suporte; . sonda\/prov\/comum.sh; kit apagar; //; s/; exit 0$//; s/^sudo umount alvo;.*//' > /tmp/ciclo2.sh
. /tmp/ciclo2.sh
sudo cat alvo/Windows/Setup/Scripts/djoin.txt alvo/Windows/Setup/Scripts/dominio.txt | tr -d '\r' | sed 's/^/FATO dominio: /'; sudo sh -c 'cat alvo/Windows/debug/NetSetup.LOG' | tr -d '\0\r' | tail -40 | cut -c1-200 | sed 's/^/netsetup: /'
sudo find alvo -xdev -type f -size -30M \( -path '*Panther*' -o -path '*Setup*' -o -iname '*.log' \) -print0 2>/dev/null | sudo xargs -0 grep -laF "$(python3 -c "b=open('/tmp/blob.txt','rb').read(); print((b.decode('utf-16') if b[:2]==b'\xff\xfe' else b.decode('ascii','ignore')).strip(chr(0)+' \r\n')[200:260])")" 2>/dev/null | sed 's/^/FATO o arquivo do domínio ficou em: /'
sudo ldbsearch -H /var/lib/samba/private/sam.ldb '(sAMAccountName=PC-041200$)' pwdLastSet lastLogon operatingSystem msDS-KeyVersionNumber 2>/dev/null | grep -i 'pwdLastSet\|KeyVersion\|operatingSystem' | sed 's/^/FATO conta: /'
sudo umount alvo; sudo qemu-nbd -d /dev/nbd0 >/dev/null; exit 0
