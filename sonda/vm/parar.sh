# parar.sh: numa Ubuntu em UEFI, o reinício que para na tela da BIOS; cancelado, não deixa recado.
CGO_ENABLED=0 go -C $R build -o /tmp/parar ./sonda/parar; pega /tmp/parar /tmp/parar
ind() { v 'f=/sys/firmware/efi/efivars/OsIndications-8be4df61-93ca-11d2-aa0d-00e098032b8c; [ -e $f ] && sudo xxd -p $f || echo sem-recado' | sed "s/^/FATO recado $1: /"; }
v 'ls /sys/firmware/efi >/dev/null && echo FATO em UEFI'; ind antes; v 'sudo /tmp/parar marca longe'; ind marcado; v 'sudo /tmp/parar cancela'; ind cancelado; v 'cat /run/systemd/shutdown/scheduled 2>&1' | sed 's/^/FATO ainda marcado? /'
v 'sudo /tmp/parar marca'; sleep 100; foto bios1; sleep 40; foto bios2; sleep 40; foto bios3; v true && echo "FATO o Linux respondeu: não parou" || echo "FATO parado, fora da rede"
echo system_reset | socat - unix-connect:mon >/dev/null; for _ in $(seq 60); do v true && break; sleep 3; done; v uptime | sed 's/^/FATO voltou: /'; ind depois
