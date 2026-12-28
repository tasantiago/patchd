#!/bin/bash
# bancwin.sh: o pen drive para vários, em português e no domínio, como sai do painel: dois computadores, um depois do outro, com o mesmo pen drive, e um que não está nele.
export ISO_USADA=https://software-static.download.prss.microsoft.com/dbazure/888969d5-f34g-4e03-ac9d-1f9786c66749/26200.6584.250915-1905.25h2_ge_release_svc_refresh_CLIENT_CONSUMER_x64FRE_pt-br.iso
. sonda/prov/vmwin.sh; prepara; (cd /mnt/vm; baixa_iso "$ISO_USADA" > /tmp/iso.txt 2>&1) & ISO=$!
cd $GITHUB_WORKSPACE; . sonda/prov/servidor.sh
sudo DEBIAN_FRONTEND=noninteractive apt-get install -y -qq samba samba-ad-dc smbclient winbind krb5-user python3-samba ldb-tools dnsutils >/dev/null 2>&1
envia /painel/imagens -d "nome=Windows 11 Pro 25H2" -d sistema=windows -d instalador=windows -d versao=25H2 -d "edicao=Windows 11 Pro" -d arquitetura=amd64 -d em-uso=sim -d idioma=pt-BR -d teclado=0416:00010416 -d conta=suporte -d kms=sim -d dominio=exemplo.teste
for i in 0 1 2; do ficha 4120$i ABC120$i PC-04120$i 1; done
sudo systemctl stop smbd nmbd winbind samba-ad-dc 2>/dev/null; sudo mv /etc/samba/smb.conf /etc/samba/smb.antes; IP=$(hostname -I | awk '{print $1}'); SA='Senha-de-Teste-1'; sudo hostnamectl set-hostname dc1; echo "$IP dc1.exemplo.teste dc1" | sudo tee -a /etc/hosts >/dev/null
sudo samba-tool domain provision --realm=EXEMPLO.TESTE --domain=EXEMPLO --server-role=dc --dns-backend=SAMBA_INTERNAL --adminpass="$SA" --host-ip=$IP --option="interfaces=lo $IP" --option="bind interfaces only=yes" --option="dns forwarder=168.63.129.16" 2>&1 | tail -2
sudo cp /var/lib/samba/private/krb5.conf /etc/krb5.conf; sudo sh -c "samba -D"; sleep 8; sudo rm -f /etc/resolv.conf; printf "nameserver $IP\nsearch exemplo.teste\n" | sudo tee /etc/resolv.conf >/dev/null
for i in 0 2; do sudo net offlinejoin provision domain=exemplo.teste machine_name=PC-04120$i dcname=dc1.exemplo.teste savefile=/tmp/PC-04120$i.txt -U "Administrator%$SA" 2>&1 | tail -1; done; sudo chmod 644 /tmp/PC-*.txt
conta() { sudo ldbsearch -H /var/lib/samba/private/sam.ldb "(sAMAccountName=$1\$)" pwdLastSet lastLogon operatingSystem msDS-KeyVersionNumber 2>/dev/null | grep -i 'KeyVersion\|operatingSystem\|lastLogon:' | tr '\n' ' ' | sed "s/^/FATO conta $1: /"; echo; }
conta PC-041200; conta PC-041202
pg -o $D/k.zip -w "FATO pen drive de varios: %{http_code} %{size_download} %{content_type}\n" -H "Origin: $P" $P/painel/provisionamento/pendrive -F imagem=1 -F ficha=1 -F ficha=2 -F ficha=3 -F disco=apagar -F quantos=3 -F dominio=@/tmp/PC-041202.txt -F dominio=@/tmp/PC-041200.txt
mkdir -p /tmp/k; unzip -o -q $D/k.zip -d /tmp/k; find /tmp/k -type f | sort; cat /tmp/k/patchd/confere.cmd /tmp/k/patchd/agente.cmd; wait $ISO; cat /tmp/iso.txt; cd /mnt/vm; pendrive /tmp/k 200M >/dev/null
liga OUTRO999 041299; for i in 1 2 3 4; do sleep 30; done; foto fora 900; kill $(cat pid); sleep 3; echo "FATO quem não está na lista: disco $(du -m d.qcow2 | cut -f1) MB"
for x in "1 ABC1200 PC-041200" "3 ABC1202 PC-041202"; do set -- $x; N=$1; echo "##### $3"; liga $2 04120$((N-1)); T0=$SECONDS; V=; F=0
  for i in $(seq 100); do sleep 20; [ $((i%12)) = 0 ] && foto c$N-$((i/3)); E=$(sql "select state || ' ' || stage from provision_orders where id=$N"); [ "$E" != "$V" ] && { echo "FATO $3, $(((SECONDS-T0)/60)) min: $E"; V=$E; F=$i; }; [ "${V%% *}" = instalada ] && [ $((i-F)) -ge 15 ] && break; done
  foto c$N-fim 1000; mon "system_powerdown"; for _ in $(seq 40); do kill -0 $(cat pid) 2>/dev/null || break; sleep 3; done; kill $(cat pid) 2>/dev/null; sleep 2
  conta $3; le patchd/fichas/$N/patchd/instalacao.txt | sed 's/^/FATO /'; mdir -i usb.img -b :: | tr '\n' ' ' | sed 's/^/FATO raiz do pen drive: /'; echo; mdir -i usb.img -b ::/patchd/fichas/$N/patchd | grep -c dominio.txt | sed "s/^/FATO $3 arquivos do domínio que sobraram: /"
  SN=$(tr -d '\r' < /tmp/k/patchd/fichas/$N/patchd/LEIA-ME.txt | sed -n 's/^Senha: //p'); sudo modprobe nbd max_part=8; sudo qemu-nbd -c /dev/nbd0 d.qcow2; sleep 3; mkdir -p alvo; sudo mount -t ntfs-3g -o ro,remove_hiberfile /dev/nbd0p3 alvo || sudo mount -t ntfs-3g -o ro /dev/nbd0p3 alvo
  sudo find alvo -xdev -path alvo/Windows/WinSxS -prune -o -type f -size -30M \( -iname '*.xml' -o -iname '*.log' -o -iname '*.txt' -o -iname '*.cmd' -o -iname '*.etl' -o -iname '*.dat' \) -print0 2>/dev/null | sudo xargs -0 grep -laF "$SN" 2>/dev/null | sed "s/^/FATO $3 senha em claro em: /"; sudo grep -a "ComputerName set\|created account" alvo/Windows/Panther/UnattendGC/setupact.log | tr -d '\0\r' | cut -c1-200 | sed 's/^/FATO /'
  sudo umount alvo; sudo qemu-nbd -d /dev/nbd0 >/dev/null; sleep 2
done
sql "select 'FATO evento: ' || order_id || ' ' || kind || ' | ' || detail from provision_events where kind not in ('criada','autorizada') order by id"; sql "select 'FATO token: ' || uses || ' de ' || max_uses from enrollment_tokens order by id"; exit 0
