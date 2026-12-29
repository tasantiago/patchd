#!/bin/bash
# partida.sh: com o Windows instalado pela ficha, a ordem da placa pelo painel, e a próxima partida pelo pen drive e pela rede.
MODO=kms; CONTA=suporte; . sonda/prov/comum.sh; kit apagar; wait $ISO; cd /mnt/vm; pendrive /tmp/k 200M; liga ABC1200 041200; T0=$SECONDS; V=
for i in $(seq 130); do sleep 20; E=$(etapa); [ "$E" != "$V" ] && { echo "FATO $(((SECONDS-T0)/60)) min: a ficha está em $E"; V=$E; F=$i; }; [ "${V%% *}" = instalada ] && [ $((i-F)) -ge 9 ] && break; done
M=$(sql 'select id from machines limit 1'); echo "FATO máquina $M"; sql "select 'FATO recursos: ' || capabilities::text from machines" 2>&1 | cut -c1-900
placa() { sql "select 'FATO placa $1: ' || (report->'hardware'->'firmware'->'boot')::text from machines m join inventory_reports i on i.id=m.current_inventory_id" 2>&1 | cut -c1-1500; }
SN=$(tr -d '\r' < /tmp/k/patchd/LEIA-ME.txt | sed -n 's/^Senha: //p')
escreve() { local c k; for c in $(grep -o . <<<"$1"); do case $c in [A-Z]) k=shift-${c,,};; -) k=minus;; /) k=slash;; _) k=spc;; *) k=$c;; esac; mon "sendkey $k"; sleep 0.2; done; }
entra() { mon "sendkey spc"; sleep 8; escreve "$SN"; sleep 1; mon "sendkey ret"; }
pede() { cd $GITHUB_WORKSPACE; envia /painel/entrar --data-urlencode usuario=ti --data-urlencode "senha=$SENHA" >/dev/null; envia /painel/maquinas/$M/bios/$1 "${@:2}"; cd /mnt/vm; }
job() { sql "select 'FATO job ' || id || ' ' || type || ': ' || state || ' ' || detail from jobs order by id desc limit 1"; }
ate() { local s; for _ in $(seq ${2:-80}); do s=$(sql "select state from jobs order by id desc limit 1"); grep -qE "$1" <<<"$s" && return 0; sleep 15; done; echo "FATO não chegou a $1 ($s)"; return 1; }
no() { grep -oE '[0-9A-F]{4}:'$1 <<<"$(sql "select string_agg((e->>'id')||':'||(e->>'kind'),' ') from machines m join inventory_reports i on i.id=m.current_inventory_id cross join lateral jsonb_array_elements(i.report->'hardware'->'firmware'->'boot'->'entries') e")" | head -1; }
desliga() { mon system_powerdown; for _ in $(seq 40); do kill -0 $(cat pid) 2>/dev/null || return 0; sleep 3; done; echo "FATO desligada à força"; kill $(cat pid); sleep 3; }
placa instalada
echo "##### sem a ordem do QEMU: a placa manda, com um pen drive que inicia"
desliga; sudo apt-get install -y -qq shim-signed grub-efi-amd64-signed >/dev/null 2>&1; ls /usr/lib/shim /usr/lib/grub/x86_64-efi-signed | tr '\n' ' '
rm -rf efi; mkdir -p efi/EFI/BOOT efi/EFI/ubuntu; cp $(ls /usr/lib/shim/shimx64.efi.signed* | head -1) efi/EFI/BOOT/BOOTX64.EFI; cp /usr/lib/grub/x86_64-efi-signed/grubx64.efi.signed efi/EFI/BOOT/grubx64.efi; printf 'set timeout=-1\nmenuentry "PEN DRIVE DA TI" { true }\n' > efi/EFI/ubuntu/grub.cfg
rm -f usb.img; truncate -s 100M usb.img; mkfs.vfat -F 32 -n PENDRIVE usb.img >/dev/null; (cd efi && mcopy -i /mnt/vm/usb.img -s -Q ./* ::/)
CD="-drive file=win.iso,if=none,id=c,media=cdrom,readonly=on -device ide-cd,drive=c,bus=ide.1"; DISCO="ide-hd,drive=d,bus=ide.0"; USBOOT=" "
liga ABC1200 041200 0; for i in 1 2 3 4; do sleep 40; foto livre$i; done; sleep 240; placa livre
volta() { mon system_reset; for i in 1 2 3; do sleep 25; foto $1$i; done; sleep 200; }
echo "##### o disco primeiro"; pede ordem -d primeiro=disco --data-urlencode "motivo=chamado 41"; ate "concluido|falhou|rejeitado"; job; placa ordenada; volta disco; placa reiniciada
echo "##### a mao, o pen drive primeiro, e de volta"
U=$(no usb); K=$(no disco); echo "FATO pen drive $U, disco $K, rede $(no rede)"
L=$(sql "select string_agg((e->>'id')||':'||(e->>'kind'),' ') from machines m join inventory_reports i on i.id=m.current_inventory_id cross join lateral jsonb_array_elements(i.report->'hardware'->'firmware'->'boot'->'entries') e"); A=(); n=0; for r in $L; do p=$((n+1)); [ $r = "$U" ] && p=1; A+=(-d "e$n=$r" -d "p$n=$p"); n=$((n+1)); done
pede ordem "${A[@]}" --data-urlencode "motivo=chamado 42"; ate "concluido|falhou|rejeitado"; job; mon system_reset; sleep 60; foto usbprimeiro
mon "sendkey esc"; sleep 2; mon "sendkey c"; sleep 1; for t in e x i t ret; do mon "sendkey $t"; sleep 0.3; done; sleep 90; foto saiu; sleep 200; placa usbprimeiro
pede ordem -d primeiro=disco --data-urlencode "motivo=chamado 43"; ate "concluido|falhou|rejeitado"; job; volta disco2; placa disco2
echo "##### uma vez pelo pen drive, cancelada"; entra; sleep 60; pede parar -d tela=partida:$U -d aviso=5 -d ciente=1; ate "entregue|concluido|falhou|rejeitado" 60; sleep 30; job; foto aviso; mon "sendkey meta_l-r"; sleep 4; escreve "shutdown_-a"; sleep 1; mon "sendkey ret"; sleep 20; foto cancelou; ate "concluido|falhou|rejeitado" 120; job; sleep 30; volta cancelada; placa cancelada
echo "##### uma vez pelo pen drive"; pede parar -d tela=partida:$U -d aviso=2 -d ciente=1; ate "entregue|concluido|falhou|rejeitado" 60; for i in $(seq 9); do sleep 25; foto umausb$i; done; job; volta depoisusb; job; placa depoisusb
echo "##### uma vez pela rede"; W=$(no rede); pede parar -d tela=partida:$W -d aviso=2 -d ciente=1; ate "entregue|concluido|falhou|rejeitado" 60; for i in $(seq 14); do sleep 20; foto rede$i; done; sleep 200; job; placa rede
kill $(cat pid); grep "level=ERROR" $D/srv.log | cut -c1-300 | head -5; exit 0
