# Uma área de trabalho de verdade: GDM, Wayland, placa de vídeo virtual e tela de bloqueio. O aviso do reinício, as configurações e a Tela remota.
case $alvo in
ubuntu*) P="ubuntu-desktop-minimal"; G=/etc/gdm3/custom.conf ;;
debian*) P="gnome-core"; G=/etc/gdm3/daemon.conf ;;
fedora*|rocky*) P=""; G=/etc/gdm/custom.conf ;;
esac
if [ -n "$P" ]; then
  v "sudo apt-get update -qq >/dev/null 2>&1; sudo DEBIAN_FRONTEND=noninteractive apt-get install -y -qq $P > /tmp/inst.log 2>&1; echo \"FATO instalou \$?\"; tail -2 /tmp/inst.log"
  v 'dpkg -l zenity gstreamer1.0-pipewire gstreamer1.0-tools python3-gi gir1.2-gtk-3.0 pulseaudio-utils 2>/dev/null | grep ^ii | cut -c1-70'
  v "sudo DEBIAN_FRONTEND=noninteractive apt-get install -y -qq python3-gi gir1.2-gtk-3.0 >/dev/null 2>&1"
else
  v 'sudo dnf -y -q install @workstation-product-environment > /tmp/inst.log 2>&1; echo "FATO instalou $?"; tail -2 /tmp/inst.log; rpm -q zenity pipewire-gstreamer gstreamer1 python3-gobject gtk3 pulseaudio-utils; sudo dnf -y -q install python3-gobject gtk3 >/dev/null 2>&1'
fi
for f in mao ag; do pega /tmp/$f /tmp/$f; v "sudo install -m 755 /tmp/$f /usr/local/bin/$f"; done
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
v 'sudo systemctl reboot'; sleep 20; for _ in $(seq 90); do v 'pgrep -u ana -x gnome-shell >/dev/null' && break; sleep 3; done; sleep 25
v 'grep PRETTY /etc/os-release; gnome-shell --version; loginctl list-sessions --no-legend; for s in $(loginctl list-sessions --no-legend | awk "{print \$1}"); do loginctl show-session $s -p Type -p Class -p Active -p Remote -p State | tr "\n" " "; echo; done; echo "FATO placa: $(ls /sys/class/drm | tr "\n" " ")"; echo "FATO de fábrica, a Tela remota: $(sudo /usr/local/bin/facil bloqueio)"'
foto 1-mesa
v 'sleep 1; na /usr/local/bin/facil le; na /usr/local/bin/facil som; na /usr/local/bin/facil abre som' ; sleep 8; foto 2-som; v 'pkill -f gnome-control-center'
v '(nohup /usr/local/bin/na python3 /opt/janela.py 3.0 > /tmp/janela.log 2>&1 &) ; sleep 6; cat /tmp/janela.log | tail -2; cat /tmp/eventos.txt | head -3'
v 'na mao -exe /usr/local/bin/ag foto:/tmp/f0.jpg tecla:esc espera:1200 foto:/tmp/f1.jpg 2>&1 | tail -4; ls -la /tmp/f1.jpg'
cat > prova.sh <<'X'
T="Ação à distância: ç ã é ñ € São João 100% ÀÉÎÕÜ «ok» [a]{b} ~^\`\"'´¨ Ü ẽ ő – “x” ≥ 😀"
na gsettings set org.gnome.desktop.input-sources sources "$1"; sleep 2
na mao -exe /usr/local/bin/ag foto:/tmp/f0.jpg clique:300,250 espera:300 tecla:ctrl+a espera:300 tecla:delete espera:300 "texto:$T" espera:900 foto:/tmp/f2.jpg 2>&1 | grep -E "ERRO|texto"
R=$(grep ^texto= /tmp/eventos.txt | tail -1 | cut -c7-); [ "$R" = "$T" ] && echo "FATO $1 TEXTO_IGUAL" || { echo "FATO $1 TEXTO_DIFERENTE"; echo " veio: $R"; }
X
pega prova.sh /tmp/prova.sh; v "bash /tmp/prova.sh \"[('xkb', 'br')]\"; bash /tmp/prova.sh \"[('xkb', 'us+intl')]\"; na /usr/local/bin/facil le | head -c 300; echo"; foto 3-tela-remota
v 'n=$(wc -l < /tmp/eventos.txt); na mao -exe /usr/local/bin/ag foto:/tmp/f0.jpg clique:640,600 espera:600 direito:900,650 espera:600 duplo:300,550 espera:600 rola:2 espera:400 2>&1 | grep ERRO; tail -n +$((n+1)) /tmp/eventos.txt | head -20; na mao -exe /usr/local/bin/ag foto:/tmp/f0.jpg ritmo:4 2>&1 | tail -2'
echo "FATO bloqueia a tela"; v 'sudo loginctl lock-sessions; sleep 4; na mao -exe /usr/local/bin/ag foto:/tmp/f4.jpg 2>&1 | tail -3'; foto 4-bloqueada; v 'sudo loginctl unlock-sessions; sleep 3; na mao -exe /usr/local/bin/ag foto:/tmp/f5.jpg 2>&1 | tail -2'
echo "FATO o reinício, como o agente o pede"; v 'cat /proc/sys/kernel/random/boot_id; sudo systemd-run -q --unit=reinicia -p ProtectSystem=full -p ProtectHome=read-only -p PrivateTmp=yes -p NoNewPrivileges=yes /usr/local/bin/facil reinicia 11; sleep 12; sudo journalctl -u reinicia -o cat --no-pager'; foto 5-aviso
v 'pkill zenity; sleep 2'; sleep 350; v 'sudo journalctl -u reinicia -o cat --no-pager | tail -2'; foto 6-segundo-aviso
sleep 300; for _ in $(seq 60); do v true && break; sleep 3; done; v 'cat /proc/sys/kernel/random/boot_id; uptime -s; sudo /usr/local/bin/facil quedas'
