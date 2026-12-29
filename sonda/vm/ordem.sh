# ordem.sh: numa Ubuntu em UEFI, a ordem da placa e a próxima partida, com as proteções do serviço do agente.
CGO_ENABLED=0 go -C $R build -o /tmp/ordem ./sonda/ordem; pega /tmp/ordem /tmp/ordem
o() { v "sudo systemd-run -q --pipe --wait -p ProtectSystem=full -p NoNewPrivileges=no /tmp/ordem $*" 2>&1; }
espera_volta() { for _ in $(seq 90); do v true && return 0; sleep 3; done; echo "FATO nao voltou"; return 1; }
v 'sudo install -m 755 /tmp/ordem /usr/local/bin/ordem; sudo apt-get install -y -qq efibootmgr >/dev/null 2>&1; sudo efibootmgr' | sed 's/^/efibootmgr antes: /'
o() { v "sudo systemd-run -q --pipe --wait -p ProtectSystem=full /usr/local/bin/ordem $*" 2>&1; }
o ver
A=$(v 'sudo efibootmgr' | sed -n 's/^BootOrder: //p'); echo "FATO efibootmgr diz a ordem: $A"
cat > /tmp/inv.py <<'P'
import re,sys
t=sys.stdin.read(); m=re.search(r'FATO placa: atual \S*; (\[.*\]);',t); l=re.findall(r'ID:(\w+) Name:(.*?) Kind:(\w+) ',m.group(1)); r=[f"{i}:{k}" for i,_,k in l]
n=[x for x in r if not x.endswith((':placa',':disco'))]; d=[x for x in r if x.endswith(':disco')]; p=[x for x in r if x.endswith(':placa')]
print(','.join(n[::-1]+d+p) if sys.argv[1]=='inverte' else ','.join(p+n+d) if sys.argv[1]=='para' else next((x for x in r if x.endswith(':'+sys.argv[1])),''))
P
INV=$(o ver | python3 /tmp/inv.py inverte); REDE=$(o ver | python3 /tmp/inv.py rede); DISCO=$(o ver | python3 /tmp/inv.py disco); echo "FATO invertida $INV; rede $REDE; disco $DISCO"
echo "##### a tela da placa na frente: tem de recusar"; o ordem $(o ver | python3 /tmp/inv.py para)
o ordem $INV; v 'sudo efibootmgr' | sed -n 's/^BootOrder/FATO efibootmgr depois: &/p'
v 'sudo reboot'; sleep 45; foto depois; espera_volta; v uptime; o ver; v 'sudo efibootmgr' | sed -n 's/^BootOrder/FATO efibootmgr depois do reinicio: &/p'
o ordem $DISCO,$(tr , '\n' <<<"$INV" | grep -v "^$DISCO$" | paste -sd,)
echo "##### uma vez pela rede, cancelada"; v "sudo ordem uma $REDE"; o cancela
echo "##### uma vez pela rede"; v "sudo ordem uma $REDE"; for i in $(seq 12); do sleep 14; foto rede$i; done; espera_volta; v uptime | sed 's/^/FATO voltou: /'; o ver
v 'sudo reboot'; sleep 40; espera_volta; o ver
