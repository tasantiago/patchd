# tela.sh: a Tela remota inteira numa área de trabalho de verdade (GDM, Wayland, SELinux): o agente entra pelo pacote, o admin abre pelo painel, a
# pessoa aceita com o teclado da máquina, e o admin vê, clica e digita.
. "$R/sonda/vm/servidor.sh"
mostra() { pnmtojpeg -quality 55 <(pnmscale -xsize 960 /tmp/fotos/$1.ppm 2>/dev/null) > /tmp/fotos/$1.jpg 2>/dev/null; echo "FATO foto $1 $(stat -c %s /tmp/fotos/$1.jpg)"; base64 -w 3000 /tmp/fotos/$1.jpg | sed "s/^/FOTO $1 /"; rm -f /tmp/fotos/$1.ppm; }
foto() { mkdir -p /tmp/fotos; echo "screendump /tmp/fotos/$1.ppm" | socat - unix-connect:mon >/dev/null 2>&1; sleep 1; mostra "$1"; }
aperta() { for t in "$@"; do echo "sendkey $t" | socat - unix-connect:mon >/dev/null 2>&1; sleep 0.4; done; }
case $alvo in
ubuntu*) P2="ubuntu-desktop-minimal"; G=/etc/gdm3/custom.conf ;;
debian*) P2="gnome-core"; G=/etc/gdm3/daemon.conf ;;
fedora*) P2="@workstation-product-environment"; G=/etc/gdm/custom.conf ;;
rocky*) P2="@workstation-product-environment"; G=/etc/gdm/custom.conf ;;
esac
if [ $F = deb ]; then v "sudo apt-get update -qq >/dev/null 2>&1; sudo DEBIAN_FRONTEND=noninteractive apt-get install -y -qq $P2 python3-gi gir1.2-gtk-3.0 > /tmp/inst.log 2>&1; echo \"FATO instalou \$?\"; tail -2 /tmp/inst.log"
else v "sudo dnf -y -q install $P2 python3-gobject gtk3 > /tmp/inst.log 2>&1; echo \"FATO instalou \$?\"; tail -2 /tmp/inst.log"; fi
for f in mao teclas facil; do [ -f /tmp/$f ] || CGO_ENABLED=0 go -C "$R" build -o /tmp/$f ./sonda/$f; pega /tmp/$f /tmp/$f; v "sudo install -m 755 /tmp/$f /usr/local/bin/$f"; done
pega "$R/sonda/gtela/janela.py" /tmp/janela.py
v "sudo mkdir -p $(dirname $G); printf '[daemon]\nAutomaticLoginEnable=true\nAutomaticLogin=ana\n' | sudo tee $G >/dev/null; mkdir -p ~/.config; echo yes > ~/.config/gnome-initial-setup-done; sudo systemctl set-default graphical.target 2>/dev/null; sudo install -m 755 /tmp/janela.py /opt/janela.py"
cat > na.sh <<'X'
#!/bin/bash
# na.sh: roda na sessão gráfica da ana, com o ambiente dela.
U=$(id -u ana); XA=$(ls -t /run/user/$U/.mutter-Xwaylandauth.* 2>/dev/null | head -1); XD=$(ps -eo args | grep -o 'Xwayland :[0-9]*' | head -1 | grep -o ':[0-9]*')
D=$(tr '\0' '\n' < /proc/$(pgrep -u ana -x gnome-shell | head -1)/environ | sed -n 's/^XDG_CURRENT_DESKTOP=//p')
export HOME=/home/ana XDG_RUNTIME_DIR=/run/user/$U DBUS_SESSION_BUS_ADDRESS=unix:path=/run/user/$U/bus XDG_SESSION_TYPE=wayland XDG_CURRENT_DESKTOP=${D:-GNOME} WAYLAND_DISPLAY=wayland-0 DISPLAY=${XD:-:0} XAUTHORITY=$XA LANG=C.UTF-8
exec "$@"
X
pega na.sh /tmp/na.sh; v 'sudo install -m 755 /tmp/na.sh /usr/local/bin/na'
T=$(token 5); baixa $T a.$F; pega a.$F /tmp/a.$F; v "cd /tmp && $poe ./a.$F > /tmp/i.log 2>&1; echo \"FATO pacote, saiu \$?\"; tail -3 /tmp/i.log"
envia /painel/configuracao/parametros --data-urlencode "grupo=Acesso remoto" -d PATCHD_TELA=1
v 'sudo systemctl reboot'; sleep 20; for _ in $(seq 90); do v 'pgrep -u ana -x gnome-shell >/dev/null' && break; sleep 3; done; sleep 25
v 'grep PRETTY /etc/os-release; gnome-shell --version; getenforce 2>/dev/null; systemctl is-active patchd-agent; ps -eo args | grep -i "[x]wayland" | cut -c1-120 | head -2; echo "FATO Xwayland no ar: $(pgrep -c Xwayland)"'
for _ in $(seq 40); do ID=$(sql "select id from machines limit 1"); [ "$(sql "select 'tela' = any(capabilities) or capabilities::text like '%tela%' or state->'linux'->>'can_tell' = 'false' from machines limit 1")" = t ] && break; sleep 5; done; sql "select capabilities from machines" | cut -c1-600
sql "select state->'linux' from machines"
cartao() { pg "$P/painel/maquinas/$ID" | tr '\n' ' ' | grep -oE 'id="tela-remota".{0,1500}' | sed 's/<[^>]*>/ /g; s/  */ /g' | cut -c1-420; }
echo "FATO cartão: $(cartao)"
O=apt; [ $F = rpm ] && O=dnf
v 'na gsettings set org.gnome.shell welcome-dialog-last-shown-version "9999" 2>/dev/null; na gsettings set org.gnome.desktop.session idle-delay 0; na gsettings set org.gnome.desktop.screensaver lock-enabled false; na gsettings set org.gnome.software download-updates false 2>/dev/null; na gsettings set org.gnome.software allow-updates false 2>/dev/null; true'
v 'command -v zenity >/dev/null' || { pg "$P/painel/maquinas/$ID" | tr '\n' ' ' | grep -oE 'name="app" value="zenity"><button[^<]*<' | sed 's/^/FATO botão do cartão: /'; pede "instalar o zenity" software/instalar -d app=zenity; T0=$(date +%s); for _ in $(seq 60); do cartao | grep -q "falta o zenity" || break; sleep 3; done; echo "FATO o cartão soube em $(( $(date +%s) - T0 )) s, sem reiniciar o agente: $(cartao | cut -c1-260)"; }
if [ $F = deb ]; then PG="gstreamer1.0-tools gstreamer1.0-pipewire"; else PG="gstreamer1 pipewire-gstreamer"; fi
v 'command -v gst-launch-1.0 >/dev/null && gst-inspect-1.0 pipewiresrc >/dev/null 2>&1' || pede "instalar o leitor da tela" software/instalar -d app=leitor-da-tela
v 'command -v zenity gst-launch-1.0; gst-inspect-1.0 pipewiresrc 2>&1 | head -2'
envia /painel/configuracao/parametros --data-urlencode "grupo=Segurança dos dispositivos" -d PATCHD_ADMIN_LOCAL_LINUX=suporte
for _ in $(seq 60); do cartao | grep -q "Pedir para ver a tela" && break; sleep 5; done; echo "FATO cartão: $(cartao | cut -c1-200)"
pede "conta de suporte" admin-local/trocar -d x=1
aperta esc esc; sleep 2
foto 1-mesa
v '(nohup /usr/local/bin/na python3 /opt/janela.py 3.0 > /tmp/janela.log 2>&1 &) ; sleep 6; tail -2 /tmp/janela.log'
TELA=
for jeito in "tab ret" "right ret" "ret"; do
  A=$(envia "/painel/maquinas/$ID/tela" --data-urlencode "motivo=chamado 1234, erro ao abrir o sistema" -d modo=controlar -d minutos=30 -d largura=1280); echo "$A"
  TELA=$(echo "$A" | grep -oE '/painel/tela/[A-Za-z0-9_-]+' | tail -1); [ -n "$TELA" ] || break
  echo "FATO sessão $TELA"; pkill -f "tela/.*/video"; (pg "$P$TELA/video" -o /tmp/video.bin 2>/dev/null &)
  for _ in $(seq 50); do v 'pgrep -x zenity >/dev/null' && break; sleep 2; done; sleep 3; foto "2-pergunta-${jeito// /-}"; aperta $jeito; sleep 9
  E=$(pg "$P$TELA" | tr '\n' ' ' | sed 's/<[^>]*>/ /g; s/  */ /g'); echo "FATO página: $(echo "$E" | grep -oE '(esperando a máquina|ativa|recusada|não abriu|encerrada).{0,160}' | head -2 | tr '\n' '|')"
  echo "$E" | grep -q "recusada\|não abriu\|encerrada" || break
done
ultimo() { python3 -I - "$1" <<'X'
import sys
b=open('/tmp/video.bin','rb').read(); f=b.rfind(b'\xff\xd9'); i=b.rfind(b'\xff\xd8',0,f)
q=b.count(b'Content-Type: image/jpeg')
print('FATO vídeo:',len(b),'bytes',q,'quadros; o último tem',f+2-i if i>=0 and f>0 else 0)
if i>=0 and f>0: open('/tmp/fotos/'+sys.argv[1]+'.o.jpg','wb').write(b[i:f+2])
X
djpeg /tmp/fotos/$1.o.jpg 2>/dev/null > /tmp/fotos/$1.ppm || jpegtopnm /tmp/fotos/$1.o.jpg > /tmp/fotos/$1.ppm 2>/dev/null; mostra "$1"; }
sleep 3; ultimo 3-pelo-painel
TX="Ação à distância: ç ã é ñ € São João 100% ÀÉÎÕÜ «ok» [a]{b} ~^\`\"'´¨ Ü ẽ ő – “x” ≥ 😀"
for l in "[('xkb', 'br')]" "[('xkb', 'us+intl')]" "[('xkb', 'us'), ('xkb', 'br')]"; do
  v "na gsettings set org.gnome.desktop.input-sources sources \"$l\""; sleep 3
  envia "$TELA/clique" -d t.x=300 -d t.y=250 -d botao=esquerdo; sleep 1; envia "$TELA/tecla" --data-urlencode tecla=ctrl+a; sleep 1; envia "$TELA/tecla" -d tecla=delete; sleep 1
  envia "$TELA/texto" --data-urlencode "texto=$TX"; for _ in $(seq 25); do sleep 2; N=$(v 'grep ^texto= /tmp/eventos.txt | tail -1 | cut -c7-'); [ "$N" = "$TX" ] && break; done
  [ "$N" = "$TX" ] && echo "FATO $l TEXTO_IGUAL" || { echo "FATO $l TEXTO_DIFERENTE"; echo " veio: $N"; }
done
ultimo 4-texto
v '/usr/local/bin/na /usr/local/bin/teclas 2>&1 | grep -v arranjo'
echo "FATO a senha de administrador"; G=$(sql "select max(id) from local_admin_passwords"); envia "/painel/maquinas/$ID/admin-local/$G/revelar" --data-urlencode "motivo=chamado 1234"
SN=$(tr '\n' ' ' < $D/resp | sed 's/&amp;/\&/g; s/&lt;/</g; s/&gt;/>/g; s/&#34;/"/g; s/&#39;/'"'"'/g' | grep -oE '<(pre|code)[^>]*>[^<]{8,40}</(pre|code)>' | head -1 | sed 's/<[^>]*>//g'); echo "FATO a senha tem ${#SN} sinais"
v 'na gsettings set org.gnome.desktop.input-sources sources "[(\"xkb\", \"br\")]"; na systemd-run --user --quiet --collect -p StandardOutput=append:/tmp/pkexec.log -p StandardError=append:/tmp/pkexec.log pkexec id; sleep 7'; foto 5-senha
envia "$TELA/texto" --data-urlencode "texto=$SN"; sleep 4; envia "$TELA/tecla" -d tecla=enter; sleep 6; foto 5-senha-dada; v 'echo "FATO pkexec: $(cat /tmp/pkexec.log)"'
envia "$TELA/encerrar" -d x=1; sleep 2; foto 6-encerrada
echo "##### o que o sistema negou"; v 'sudo journalctl -b -q _TRANSPORT=audit -o cat 2>/dev/null | grep -i "avc:.*denied" | cut -c1-240 | sort | uniq -c | sort -rn | head -12; sudo journalctl -u patchd-agent -b -q -o cat -p warning | cut -c1-300 | tail -8'
[ $F = deb ] && v 'sudo touch /var/run/reboot-required' || v 'sudo dnf -y -q reinstall glibc systemd dbus-broker >/dev/null 2>&1; dnf needs-restarting -r 2>&1 | tail -2'
pede "buscar" buscar -d x=1; for _ in $(seq 20); do sql "select state->>'reboot_pending', state->>'reboot' from machines" | grep -q true && break; sleep 6; done; sql "select left(state::text,700) from machines"
VOLTAS=5 pede "reiniciar" reiniciar -d aviso=5 -d quando=agora -d ciente=1; sleep 12; foto 7-aviso; v 'sudo journalctl -u patchd-agent -b -q -o cat | tail -5 | cut -c1-300'
sleep 330; for _ in $(seq 60); do v true && break; sleep 3; done; v 'uptime -s; systemctl is-active patchd-agent'; sleep 20; sql "select type, state, left(detail,200) from jobs order by id desc limit 2"
tail -3 $D/srv.log | cut -c1-250; grep "level=ERROR" $D/srv.log | cut -c1-300 | head -5
