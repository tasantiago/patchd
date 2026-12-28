#!/bin/bash
# escolhe.sh: a imagem da casa com o disco escolhido na tela: dois discos, a caixa que pergunta, o "não" e o "sim".
export PROPRIA="-d midia=propria -d indice=6"; MODO=kms; CONTA=suporte; . sonda/prov/comum.sh; kit escolher; wait $ISO; cd /mnt/vm; pendrive /tmp/k 200M
qemu-img create -q -f qcow2 outro.qcow2 20G; MAIS="-drive file=outro.qcow2,if=none,id=o,format=qcow2 -device ide-hd,drive=o,bus=ide.3"
liga ABC1200 041200; T0=$SECONDS; V=; sleep 90; foto caixa1; sleep 30; foto caixa2
mon "sendkey 0"; sleep 1; mon "sendkey ret"; sleep 4; foto confirma; mon "sendkey ret"; sleep 4; foto depois-do-nao; mon "sendkey 0"; sleep 1; mon "sendkey ret"; sleep 3; mon "sendkey left"; sleep 1; mon "sendkey ret"; sleep 20; foto aplicando
for i in $(seq 100); do sleep 20; [ $((i%6)) = 0 ] && foto e$((i/3)); E=$(etapa); [ "$E" != "$V" ] && { echo "FATO $(((SECONDS-T0)/60)) min: a ficha está em $E"; V=$E; F=$i; }; [ "${V%% *}" = instalada ] && [ $((i-F)) -ge 6 ] && break; done
echo "FATO discos: $(du -m d.qcow2 outro.qcow2 | paste -sd' ')"; foto fim; kill $(cat pid); le patchd/instalacao.txt; exit 0
