#!/bin/bash
# telas.sh: as paradas da conferência e a escolha do disco, em fotos.
MODO=kms; CONTA=; . sonda/prov/comum.sh; kit apagar; wait $ISO; cd /mnt/vm
roda() { liga $2 041200; for i in 1 2 3 4 5 6; do sleep 25; [ $((i%2)) = 0 ] && foto $1$i 900; done; kill $(cat pid); sleep 3; echo "FATO $1: disco $(du -k d.qcow2 | cut -f1) KB"; }
pendrive /tmp/k 200M >/dev/null; roda errada OUTRA999
qemu-img create -q -f qcow2 d2.qcow2 20G; MAIS="-drive file=d2.qcow2,if=none,id=d2 -device ide-hd,drive=d2,bus=ide.2"; roda doisdiscos ABC1200; MAIS=
python3 - <<'PY'
import re
p='/tmp/k/patchd/confere.vbs'; s=open(p,encoding='utf-16').read(); s,n=re.subn(r'limite = .*','limite = DateSerial(2026, 1, 1)\r',s); print('trocas',n); open(p,'w',encoding='utf-16',newline='').write(s)
PY
pendrive /tmp/k 200M >/dev/null; roda vencida ABC1200
rm /tmp/k/patchd/confere.vbs; pendrive /tmp/k 200M >/dev/null; roda semarquivo ABC1200
kit escolher; pendrive /tmp/k 200M >/dev/null; roda escolher ABC1200; echo "FATO a ficha: $(etapa)"; exit 0
