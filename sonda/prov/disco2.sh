#!/bin/bash
# disco2.sh: com o driver no pen drive e o disco escolhido na tela: o disco aparece? Instala, e o Windows liga por ele?
MODO=kms; CONTA=suporte; . sonda/prov/comum.sh; kit escolher; (cd /mnt/vm; curl -fsSL --retry 5 -o virtio.iso https://fedorapeople.org/groups/virt/virtio-win/direct-downloads/stable-virtio/virtio-win.iso; mkdir -p v; sudo mount -o loop,ro virtio.iso v); wait $ISO; cat /tmp/iso.txt; cd /mnt/vm
mkdir -p '/tmp/k/$WinPEDriver$/armazenamento'; cp v/viostor/w11/amd64/* '/tmp/k/$WinPEDriver$/armazenamento/'; DISCO=virtio-blk-pci,drive=d,bootindex=2
pendrive /tmp/k 200M; liga ABC1200 041200; sleep 150; foto lista 1000
mon "sendkey ret"; sleep 4; foto limpa 1000; mon "sendkey alt-n"; sleep 15; foto seguinte 1000
[ $(du -m d.qcow2 | cut -f1) -lt 200 ] && { mon "sendkey ret"; sleep 15; foto ret 1000; }
T0=$SECONDS; V=; for i in $(seq 110); do sleep 20; [ $((i%6)) = 0 ] && foto com$((i/3)); E=$(etapa); [ "$E" != "$V" ] && { echo "FATO $(((SECONDS-T0)/60)) min: a ficha está em $E; disco $(du -m d.qcow2 | cut -f1) MB"; V=$E; }; [ "${V%% *}" = instalada ] && break; [ $i = 15 ] && [ $(du -m d.qcow2 | cut -f1) -lt 200 ] && { echo "FATO não começou"; break; }; done
foto fim 1000; kill $(cat pid); exit 0
