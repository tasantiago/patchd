#!/bin/bash
# disco.sh: um disco que o Windows só enxerga com o driver do fabricante (aqui, o virtio). Sem o driver no pen drive, a conferência para e diz; com ele, instala.
MODO=kms; CONTA=suporte; . sonda/prov/comum.sh; kit apagar; (cd /mnt/vm; curl -fsSL --retry 5 -o virtio.iso https://fedorapeople.org/groups/virt/virtio-win/direct-downloads/stable-virtio/virtio-win.iso; ls -la virtio.iso; mkdir -p v; sudo mount -o loop,ro virtio.iso v; ls v/viostor/w11/amd64); wait $ISO; cat /tmp/iso.txt; cd /mnt/vm
grep -a drvload /tmp/k/patchd/confere.cmd; DISCO=virtio-blk-pci,drive=d,bootindex=2
pendrive /tmp/k 200M; liga ABC1200 041200; for i in 1 2 3 4; do sleep 45; foto sem$i 900; done; echo "FATO sem o driver: $(etapa)"; kill $(cat pid); sleep 3; qemu-img info d.qcow2 | grep 'disk size' | sed 's/^/FATO sem o driver, o disco: /'
mkdir -p '/tmp/k/$WinPEDriver$/armazenamento'; cp v/viostor/w11/amd64/* '/tmp/k/$WinPEDriver$/armazenamento/'
pendrive /tmp/k 200M; liga ABC1200 041200; T0=$SECONDS; V=
for i in $(seq 130); do sleep 20; [ $((i%6)) = 0 ] && foto com$((i/3)); E=$(etapa); [ "$E" != "$V" ] && { echo "FATO com o driver, $(((SECONDS-T0)/60)) min: a ficha está em $E"; V=$E; }; [ "${V%% *}" = instalada ] && break; done
foto fim 1000; kill $(cat pid); exit 0
