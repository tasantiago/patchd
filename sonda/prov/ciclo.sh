#!/bin/bash
# ciclo.sh: a ficha, o pen drive que o painel gera, a máquina errada, a máquina certa, e a ficha que percebe a volta.
. sonda/prov/vmwin.sh; prepara; (cd /mnt/vm; baixa_iso "$ISO_PRO" > /tmp/iso.txt 2>&1) & ISO=$!
cd $GITHUB_WORKSPACE; . sonda/prov/servidor.sh
envia /painel/imagens -d "nome=Windows 11 Pro 25H2" -d sistema=windows -d instalador=windows -d versao=25H2 -d "edicao=Windows 11 Pro" -d arquitetura=amd64 -d em-uso=sim -d idioma=en-US -d teclado=0416:00010416 -d conta=suporte
ficha 41200 ABC1200 PC-041200 1
pg -o $D/k.zip -w "FATO pen drive: %{http_code} %{size_download} %{content_type}\n" -H "Origin: $P" $P/painel/provisionamento/$N/pendrive -d disco=apagar -d confirma=41200
mkdir -p /tmp/k; unzip -o -q $D/k.zip -d /tmp/k; ls -laR /tmp/k; cat /tmp/k/patchd/confere.cmd; grep -v -i '<value>' /tmp/k/autounattend.xml | head -60
wait $ISO; cat /tmp/iso.txt; cd /mnt/vm; pendrive /tmp/k 200M
echo "##### a máquina errada"; liga OUTRA999 041999; for i in 1 2 3 4 5; do sleep 30; foto errada$i; done; kill $(cat pid); sleep 3
echo "FATO disco da máquina errada: $(du -k d.qcow2 | cut -f1) KB, setores escritos: $(qemu-img map d.qcow2 | tail -n +2 | wc -l)"; le patchd/instalacao.txt
echo "##### a máquina certa"; liga ABC1200 041200; T0=$SECONDS; V=
for i in $(seq 100); do sleep 20; [ $((i%6)) = 0 ] && foto certa$((i/3)); E=$(sql "select state from provision_orders where id=$N"); [ "$E" != "$V" ] && { echo "FATO $(((SECONDS-T0)/60)) min: a ficha está em $E"; foto muda-$E; V=$E; F=$i; }; [ "$V" = instalada ] && [ $((i-F)) -ge 24 ] && break; done
sql "select 'FATO evento: ' || kind || ' | ' || by || ' | ' || detail from provision_events order by id" 2>/dev/null || sql "\\d provision_events"
sql "select 'FATO máquina: ' || id from machines"; sql "select 'FATO token: ' || uses || ' de ' || max_uses from enrollment_tokens"
foto antes-de-entrar 1000
SN=$(tr -d '\r' < /tmp/k/patchd/LEIA-ME.txt | sed -n 's/^Senha: //p'); mon "sendkey spc"; sleep 6; for c in $(grep -o . <<<"$SN"); do case $c in [A-Z]) k=shift-${c,,};; -) k=minus;; *) k=$c;; esac; mon "sendkey $k"; done; sleep 1; mon "sendkey ret"; sleep 60; foto dentro1 1000; sleep 60; foto dentro2 1000
pg "$P/painel/provisionamento/$N" | sed 's/<[^>]*>/ /g' | tr -s ' \n' ' ' | cut -c1-6000 | sed 's/^/FATO pagina: /'
mon "system_powerdown"; for _ in $(seq 40); do kill -0 $(cat pid) 2>/dev/null || break; sleep 3; done; kill $(cat pid) 2>/dev/null; sleep 2
le patchd/instalacao.txt; grep "level=ERROR" $D/srv.log | cut -c1-300 | head -5; exit 0
