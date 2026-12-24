# gnomex11.sh: reiniciar a barra do GNOME no X11 sem levar a pessoa à tela "Algo deu errado": com que sinal, e o que o systemd da sessão diz.
mostra() { pnmtojpeg -quality 55 <(pnmscale -xsize 800 /tmp/fotos/$1.ppm 2>/dev/null) > /tmp/fotos/$1.jpg 2>/dev/null; echo "FATO foto $1 $(stat -c %s /tmp/fotos/$1.jpg)"; base64 -w 3000 /tmp/fotos/$1.jpg | sed "s/^/FOTO $1 /"; rm -f /tmp/fotos/$1.ppm; }
foto() { mkdir -p /tmp/fotos; echo "screendump /tmp/fotos/$1.ppm" | socat - unix-connect:mon >/dev/null 2>&1; sleep 1; mostra "$1"; }
aperta() { for t in "$@"; do echo "sendkey $t" | socat - unix-connect:mon >/dev/null 2>&1; sleep 0.4; done; }
case $alvo in
ubuntu*) v "sudo apt-get update -qq >/dev/null 2>&1; sudo DEBIAN_FRONTEND=noninteractive apt-get install -y -qq ubuntu-desktop-minimal python3-gi gir1.2-gtk-3.0 > /tmp/inst.log 2>&1; echo \"FATO instalou \$?\""; G=/etc/gdm3/custom.conf ;;
debian*) v "sudo apt-get update -qq >/dev/null 2>&1; sudo DEBIAN_FRONTEND=noninteractive apt-get install -y -qq gnome-core python3-gi gir1.2-gtk-3.0 > /tmp/inst.log 2>&1; echo \"FATO instalou \$?\""; G=/etc/gdm3/daemon.conf ;;
zorin) G=/etc/gdm3/custom.conf ;;
esac
pega "$R/sonda/gtela/janela.py" /tmp/janela.py
v "sudo install -m 755 /tmp/janela.py /opt/janela.py; printf '[daemon]\nWaylandEnable=false\nAutomaticLoginEnable=true\nAutomaticLogin=ana\n' | sudo tee $G >/dev/null; mkdir -p ~/.config; echo yes > ~/.config/gnome-initial-setup-done; sudo systemctl set-default graphical.target 2>/dev/null"
cat > na.sh <<'X'
#!/bin/bash
# na.sh: roda na sessão gráfica da ana, com o ambiente dela.
for n in gnome-shell gnome-session-b; do Q=$(pgrep -u ana -x $n | head -1); [ -n "$Q" ] && break; done
while IFS= read -r -d '' x; do case $x in DISPLAY=*|XAUTHORITY=*|DBUS_*|XDG_*|HOME=*|PATH=*) export "$x";; esac; done < /proc/$Q/environ
exec "$@"
X
pega na.sh /tmp/na.sh; v 'sudo install -m 755 /tmp/na.sh /usr/local/bin/na'
for sinal in TERM HUP KILL; do
  echo "##### $sinal"; v 'sudo systemctl reboot'; sleep 25; for _ in $(seq 90); do v 'pgrep -u ana -x gnome-shell >/dev/null' && break; sleep 3; done; sleep 30; aperta esc esc
  [ $sinal = TERM ] && v 'grep PRETTY /etc/os-release; gnome-shell --version; na env | grep -E "XDG_SESSION_TYPE|XDG_CURRENT"; systemctl --user cat "org.gnome.Shell@x11.service" 2>/dev/null | grep -vE "^#|^$" | head -40'
  v '(nohup na python3 /opt/janela.py 3.0 > /tmp/janela.log 2>&1 &) ; sleep 6'; foto $sinal-antes
  v "date '+%F %T' > /tmp/quando; echo antes \$(pgrep -u ana -x gnome-shell); pkill -$sinal -u ana -x gnome-shell; for i in 1 2 3 4 5 6 7 8 9 10 11 12; do sleep 1; echo \"\${i}s: \$(pgrep -u ana -x gnome-shell | tr '\n' ' ')| erro: \$(pgrep -u ana gnome-session-f | tr '\n' ' ')\"; done; sleep 8; echo \"FATO $sinal: gnome-shell \$(pgrep -u ana -x gnome-shell | tr '\n' ' '), tela de erro \$(pgrep -u ana gnome-session-f | wc -l), janela da pessoa \$(pgrep -f '^python3 /opt/janela.py' | wc -l)\"; systemctl --user --no-pager status 'org.gnome.Shell@x11.service' 2>&1 | head -14; journalctl --user --no-pager -o short-monotonic --since \"\$(cat /tmp/quando)\" 2>/dev/null | grep -iE 'systemd|gnome-shell|gnome-session' | cut -c1-230 | head -45"
  foto $sinal-depois
done
