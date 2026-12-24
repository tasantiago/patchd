#!/bin/bash
# Como a pessoa: sobe o PipeWire e o GNOME sem tela, e tenta ver e mexer.
systemctl --user start pipewire.socket pipewire.service wireplumber.service 2>&1 | head -3
sleep 2; systemctl --user is-active pipewire wireplumber
(gnome-shell --headless --wayland --virtual-monitor 1280x720 --no-x11 > /tmp/gs.log 2>&1 || gnome-shell --headless --wayland --virtual-monitor 1280x720 > /tmp/gs.log 2>&1) &
for i in $(seq 40); do gdbus introspect --session --dest org.gnome.Mutter.ScreenCast --object-path /org/gnome/Mutter/ScreenCast >/dev/null 2>&1 && break; sleep 1; done
sleep 4; tail -5 /tmp/gs.log | cut -c1-200; ls $XDG_RUNTIME_DIR | tr '\n' ' '; echo
gdbus introspect --session --dest org.gnome.Mutter.RemoteDesktop --object-path /org/gnome/Mutter/RemoteDesktop 2>&1 | grep -E "CreateSession|Version|Supported" 
gdbus introspect --session --dest org.gnome.Mutter.ScreenCast --object-path /org/gnome/Mutter/ScreenCast 2>&1 | grep -E "CreateSession|Version"
timeout 60 python3 /sonda/ve.py 2>&1 | tail -40
