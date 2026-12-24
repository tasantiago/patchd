#!/bin/bash
# Como a pessoa: sobe o PipeWire e o GNOME sem monitor, e confere o auxiliar.
systemctl --user start pipewire.socket pipewire.service wireplumber.service 2>&1 | head -3
sleep 2; echo "serviços: $(systemctl --user is-active pipewire wireplumber | tr '\n' ' ')"
gsettings set org.gnome.desktop.input-sources sources "[('xkb', 'br')]"
gnome-shell --headless --wayland --virtual-monitor 1280x720 > /tmp/gs.log 2>&1 &
pronto() { for i in $(seq $1); do gdbus introspect --session --dest org.gnome.Mutter.ScreenCast --object-path /org/gnome/Mutter/ScreenCast 2>/dev/null | grep -q CreateSession && return 0; sleep 1; done; return 1; }
if ! pronto 25; then # o GNOME 40 não abre sem monitor: dentro de um X
  tail -3 /tmp/gs.log | cut -c1-200; Xvfb :9 -screen 0 1400x900x24 >/dev/null 2>&1 & sleep 1
  DISPLAY=:9 MUTTER_DEBUG_DUMMY_MODE_SPECS=1280x720 gnome-shell --nested --wayland > /tmp/gs.log 2>&1 &
  pronto 40 && echo "dentro de um X"
fi; sleep 6
U=$(id -u); export WAYLAND_DISPLAY=wayland-0
ls $XDG_RUNTIME_DIR | grep -q "^wayland-0$" || export WAYLAND_DISPLAY=$(ls $XDG_RUNTIME_DIR | grep '^wayland-[0-9]*$' | head -1)
X=$(ps -u $U -o args | grep -o 'Xwayland :[0-9]*' | grep -o ':[0-9]*' | head -1); [ -z "$X" ] && X=$(ls /tmp/.X11-unix | sed 's/X/:/' | tail -1)
export DISPLAY=$X XAUTHORITY=$(ls -t $XDG_RUNTIME_DIR/.mutter-Xwaylandauth.* 2>/dev/null | head -1)
echo "wayland=$WAYLAND_DISPLAY x=$DISPLAY cookie=$(basename "$XAUTHORITY")"
M="/sonda/mao -exe /sonda/ag"
(python3 /sonda/janela.py 3.0 > /tmp/janela.log 2>&1 || GSK_RENDERER=cairo python3 /sonda/janela.py 4.0 >> /tmp/janela.log 2>&1) &
sleep 9; tail -2 /tmp/janela.log | cut -c1-200; $M foto:/tmp/f0.jpg tecla:esc espera:1200 foto:/tmp/f1.jpg
echo "== primeiro clique de cada sessão"
for i in 1 2; do : > /tmp/n; n=$(wc -l < /tmp/eventos.txt); $M foto:/tmp/f0.jpg espera:300 clique:640,600 espera:400 | grep ERRO; tail -n +$((n+1)) /tmp/eventos.txt; done
echo "== clique, direito, duplo e roda"
n=$(wc -l < /tmp/eventos.txt); $M foto:/tmp/f0.jpg clique:640,600 espera:600 direito:900,650 espera:600 duplo:300,550 espera:600 rola:2 espera:300 rola:-1 espera:400 | grep ERRO; tail -n +$((n+1)) /tmp/eventos.txt
T="Ação à distância: ç ã é ñ € São João 100% ÀÉÎÕÜ «ok» [a]{b} ~^\`\"'´¨ Ü ẽ ő – “x” ≥ 😀"
prova() { $M foto:/tmp/f0.jpg clique:300,200 espera:200 tecla:ctrl+a espera:300 tecla:delete espera:300 "texto:$T" espera:900 foto:/tmp/f2.jpg | grep -E "texto|ERRO"
R=$(grep ^texto= /tmp/eventos.txt | tail -1 | cut -c7-); [ "$R" = "$T" ] && echo "$1 TEXTO_IGUAL" || { echo "$1 TEXTO_DIFERENTE"; echo " veio: $R"; }; }
for i in 1 2 3; do prova br; done; gsettings set org.gnome.desktop.input-sources sources "[('xkb', 'us')]"; sleep 2; for i in 1 2 3; do prova us; done
gsettings set org.gnome.desktop.input-sources sources "[('xkb', 'us+intl')]"; sleep 2; prova us+intl
echo "== aviso"; $M foto:/tmp/f3.jpg espera:300 foto:/tmp/f3.jpg aviso: espera:500 foto:/tmp/f0.jpg
echo "== ritmo"; $M foto:/tmp/f0.jpg ritmo:4
grep -iE "mutter.*(WARN|ERR)" /tmp/gs.log | sort | uniq -c | sort -rn | head -5 | cut -c1-200
