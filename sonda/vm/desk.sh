# desk.sh: a Tela remota, o recado, as correções, a conta de suporte e o reinício na área de trabalho do próprio derivado (Cinnamon no X11, GNOME no Wayland).
. "$R/sonda/vm/servidor.sh"
mostra() { pnmtojpeg -quality 55 <(pnmscale -xsize 960 /tmp/fotos/$1.ppm 2>/dev/null) > /tmp/fotos/$1.jpg 2>/dev/null; echo "FATO foto $1 $(stat -c %s /tmp/fotos/$1.jpg)"; base64 -w 3000 /tmp/fotos/$1.jpg | sed "s/^/FOTO $1 /"; rm -f /tmp/fotos/$1.ppm; }
foto() { mkdir -p /tmp/fotos; echo "screendump /tmp/fotos/$1.ppm" | socat - unix-connect:mon >/dev/null 2>&1; sleep 1; mostra "$1"; }
aperta() { for t in "$@"; do echo "sendkey $t" | socat - unix-connect:mon >/dev/null 2>&1; sleep 0.4; done; }
pega /tmp/facil /tmp/facil; v 'sudo install -m 755 /tmp/facil /usr/local/bin/facil'; pega "$R/sonda/gtela/janela.py" /tmp/janela.py; v 'sudo install -m 755 /tmp/janela.py /opt/janela.py'
cat > na.sh <<'X'
#!/bin/bash
# na.sh: roda na sessão gráfica da ana, com o ambiente dela.
for n in cinnamon gnome-shell xfce4-session cinnamon-sessio gnome-session-b; do Q=$(pgrep -u ana -x $n | head -1); [ -n "$Q" ] && break; done
while IFS= read -r -d '' x; do case $x in DISPLAY=*|XAUTHORITY=*|DBUS_*|XDG_*|WAYLAND_DISPLAY=*|HOME=*|PATH=*) export "$x";; esac; done < /proc/$Q/environ
exec "$@"
X
pega na.sh /tmp/na.sh; v 'sudo install -m 755 /tmp/na.sh /usr/local/bin/na'
for _ in $(seq 60); do v 'pgrep -u ana -x "cinnamon|gnome-shell" >/dev/null' && break; sleep 3; done; sleep 30
v 'grep PRETTY /etc/os-release; loginctl list-sessions --no-legend; loginctl show-session $(loginctl list-sessions --no-legend | grep seat0 | awk "{print \$1}" | head -1) -p Type -p Desktop -p Service; na env | grep -E "DISPLAY|XDG_CURRENT|XDG_SESSION_TYPE"; aa-status 2>/dev/null | head -3; ps -u ana -o comm= | sort | uniq -c | sort -rn | head -30 | tr "\n" ";"'
aperta esc esc; foto 1-mesa
T=$(token 5); baixa $T a.$F; pega a.$F /tmp/a.$F; v "cd /tmp && $poe ./a.$F > /tmp/i.log 2>&1; echo \"FATO pacote, saiu \$?\"; tail -3 /tmp/i.log"
envia /painel/configuracao/parametros --data-urlencode "grupo=Acesso remoto" -d PATCHD_TELA=1
envia /painel/configuracao/parametros --data-urlencode "grupo=Segurança dos dispositivos" -d PATCHD_ADMIN_LOCAL_LINUX=suporte
for _ in $(seq 60); do ID=$(sql "select id from machines where capabilities::text like '%diag%' limit 1"); [ -n "$ID" ] && break; sleep 4; done; sql "select state->'linux' from machines"; sql "select capabilities from machines" | cut -c1-700
cartao() { pg "$P/painel/maquinas/$ID" | tr '\n' ' ' | grep -oE 'id="tela-remota".{0,1500}' | sed 's/<[^>]*>/ /g; s/  */ /g' | cut -c1-420; }
echo "FATO cartão: $(cartao | cut -c1-260)"
grep -q "falta o zenity" <<<"$(cartao)" && pede "instalar o zenity" software/instalar -d app=zenity
grep -q "falta o leitor" <<<"$(cartao)" && pede "instalar o leitor" software/instalar -d app=leitor-da-tela
for _ in $(seq 60); do cartao | grep -q "Pedir para ver a tela" && break; sleep 5; done; echo "FATO cartão: $(cartao | cut -c1-200)"
v '(nohup na python3 /opt/janela.py 3.0 > /tmp/janela.log 2>&1 &) ; sleep 6; tail -2 /tmp/janela.log'
TELA=
for jeito in "tab ret" "right ret" "ret"; do
  A=$(envia "/painel/maquinas/$ID/tela" --data-urlencode "motivo=chamado 1234, erro ao abrir o sistema" -d modo=controlar -d minutos=30 -d largura=1280); echo "$A"
  TELA=$(echo "$A" | grep -oE '/painel/tela/[A-Za-z0-9_-]+' | tail -1); [ -n "$TELA" ] || break
  pkill -f "tela/.*/video"; (pg "$P$TELA/video" -o /tmp/video.bin 2>/dev/null &)
  for _ in $(seq 50); do v 'pgrep -x zenity >/dev/null' && break; sleep 2; done; sleep 3; foto "2-pergunta-${jeito// /-}"; aperta $jeito; sleep 9
  E=$(pg "$P$TELA" | tr '\n' ' ' | sed 's/<[^>]*>/ /g; s/  */ /g'); echo "FATO página: $(echo "$E" | grep -oE '(esperando a máquina|ativa|recusada|não abriu|encerrada).{0,160}' | head -2 | tr '\n' '|')"
  echo "$E" | grep -q "recusada\|não abriu\|encerrada" || break
done
ultimo() { python3 -I - "$1" <<'X'
import sys
b=open('/tmp/video.bin','rb').read(); f=b.rfind(b'\xff\xd9'); i=b.rfind(b'\xff\xd8',0,f)
print('FATO vídeo:',len(b),'bytes',b.count(b'Content-Type: image/jpeg'),'quadros; o último tem',f+2-i if i>=0 and f>0 else 0)
if i>=0 and f>0: open('/tmp/fotos/'+sys.argv[1]+'.o.jpg','wb').write(b[i:f+2])
X
djpeg /tmp/fotos/$1.o.jpg 2>/dev/null > /tmp/fotos/$1.ppm; mostra "$1"; }
sleep 3; ultimo 3-pelo-painel
X11=$(v 'na env | grep -c "XDG_SESSION_TYPE=x11"')
TX="Ação à distância: ç ã é ñ € São João 100% ÀÉÎÕÜ «ok» [a]{b} ~^\`\"'´¨ Ü ẽ ő – “x” ≥ 😀"
for l in br us+intl "us br"; do
  if [ "$X11" = 1 ]; then case $l in br) v 'na setxkbmap br';; us+intl) v 'na setxkbmap us intl';; *) v 'na setxkbmap us,br';; esac
  else case $l in br) x="[('xkb', 'br')]";; us+intl) x="[('xkb', 'us+intl')]";; *) x="[('xkb', 'us'), ('xkb', 'br')]";; esac; v "na gsettings set org.gnome.desktop.input-sources sources \"$x\""; fi; sleep 3
  envia "$TELA/clique" -d t.x=300 -d t.y=250 -d botao=esquerdo; sleep 1; envia "$TELA/tecla" --data-urlencode tecla=ctrl+a; sleep 1; envia "$TELA/tecla" -d tecla=delete; sleep 1
  envia "$TELA/texto" --data-urlencode "texto=$TX"; for _ in $(seq 25); do sleep 2; N=$(v 'grep ^texto= /tmp/eventos.txt | tail -1 | cut -c7-'); [ "$N" = "$TX" ] && break; done
  [ "$N" = "$TX" ] && echo "FATO $l TEXTO_IGUAL" || { echo "FATO $l TEXTO_DIFERENTE"; echo " veio: $N"; }
done
ultimo 4-texto
echo "##### a conta de suporte e a janela da senha"; pede "conta de suporte" admin-local/trocar -d x=1
G=$(sql "select max(id) from local_admin_passwords"); envia "/painel/maquinas/$ID/admin-local/$G/revelar" --data-urlencode "motivo=chamado 1234"
SN=$(tr '\n' ' ' < $D/resp | sed 's/&amp;/\&/g; s/&lt;/</g; s/&gt;/>/g; s/&#34;/"/g; s/&#39;/'"'"'/g' | grep -oE '<(pre|code)[^>]*>[^<]{8,40}</(pre|code)>' | head -1 | sed 's/<[^>]*>//g'); echo "FATO a senha tem ${#SN} sinais"
v 'na systemd-run --user --quiet --collect -p StandardOutput=append:/tmp/pkexec.log -p StandardError=append:/tmp/pkexec.log pkexec id; sleep 25'; foto 5-senha
envia "$TELA/texto" --data-urlencode "texto=$SN"; sleep 4; envia "$TELA/tecla" -d tecla=enter; sleep 6; foto 5-senha-dada; v 'echo "FATO pkexec: $(cat /tmp/pkexec.log)"; pkill -x pkexec; true'
echo "##### as correções"; v 'echo "antes: $(pgrep -u ana -x "cinnamon|gnome-shell|nemo-desktop" | tr "\n" " ")"; pactl info 2>/dev/null | grep -i "default sink"; na pactl info 2>&1 | grep -iE "server name|default sink"'
for c in som-linux mesa-linux; do pede "correção $c" corrigir -d correcao=$c; sleep 6; v 'echo "depois: $(pgrep -u ana -x "cinnamon|gnome-shell|nemo-desktop" | tr "\n" " "); a janela da pessoa: $(pgrep -f /opt/janela.py | wc -l)"; na pactl info 2>&1 | grep -iE "default sink"'; foto 6-$c; done
echo "##### o recado"; (pede "recado" recado --data-urlencode "texto=Vamos trocar o cabo de rede às 15h. Salve o que estiver aberto." &) ; sleep 45; foto 7-recado; aperta ret; sleep 3
echo "##### a Central"; v 'ls /usr/share/applications/patchd-central.desktop /etc/xdg/autostart/patchd-standardization.desktop; (nohup na bash -c "gtk-launch patchd-central || gio launch /usr/share/applications/patchd-central.desktop" > /tmp/central.log 2>&1 &); sleep 25; cat /tmp/central.log | head -5; ps -u ana -o args= | grep -iE "firefox|brave|patchd-agent app" | head -3 | cut -c1-200'; foto 8-central
echo "##### bloquear a tela"; pede "bloquear" corrigir -d correcao=bloquear-tela; sleep 5; foto 9-bloqueada; v 'sudo loginctl unlock-sessions'; sleep 3
envia "$TELA/encerrar" -d x=1
echo "##### o reinício"; v 'sudo touch /var/run/reboot-required'; pede "buscar" buscar -d x=1; for _ in $(seq 25); do pg "$P/painel/maquinas/$ID" | grep -q '/reiniciar"' && break; sleep 6; done
v 'cat /proc/sys/kernel/random/boot_id'; VOLTAS=5 pede "reiniciar" reiniciar -d aviso=5 -d quando=agora -d ciente=1; sleep 12; foto 10-reinicio
sleep 330; for _ in $(seq 60); do v true && break; sleep 3; done; v 'cat /proc/sys/kernel/random/boot_id; systemctl is-active patchd-agent'; sleep 45; sql "select type, state, left(detail,200) from jobs order by id desc limit 2"
v 'sudo journalctl -u patchd-agent -q -o cat -p warning | cut -c1-300 | tail -8; sudo journalctl -k -q -o cat | grep -i "apparmor=.DENIED.*patchd" | head -5'
grep "level=ERROR" $D/srv.log | cut -c1-300 | head -5; true
