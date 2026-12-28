#!/bin/bash
# parar.sh: com o Windows instalado pela ficha, o painel pede que ele reinicie e pare na tela da BIOS, e depois nas opções; e o pedido cancelado não deixa recado na placa.
MODO=kms; CONTA=suporte; . sonda/prov/comum.sh; kit apagar; wait $ISO; cd /mnt/vm; pendrive /tmp/k 200M; liga ABC1200 041200; T0=$SECONDS; V=
for i in $(seq 130); do sleep 20; E=$(etapa); [ "$E" != "$V" ] && { echo "FATO $(((SECONDS-T0)/60)) min: a ficha está em $E"; V=$E; F=$i; }; [ "${V%% *}" = instalada ] && [ $((i-F)) -ge 9 ] && break; done
M=$(sql 'select id from machines limit 1'); echo "FATO máquina $M"; sql "select 'FATO recursos: ' || capabilities::text from machines" 2>&1 | cut -c1-600 | head -3; sql "select 'FATO firmware: ' || (document->'hardware'->'firmware')::text from inventories" 2>&1 | cut -c1-300 | head -3
SN=$(tr -d '\r' < /tmp/k/patchd/LEIA-ME.txt | sed -n 's/^Senha: //p')
escreve() { local c k; for c in $(grep -o . <<<"$1"); do case $c in [A-Z]) k=shift-${c,,};; -) k=minus;; /) k=slash;; _) k=spc;; *) k=$c;; esac; mon "sendkey $k"; sleep 0.2; done; }
entra() { mon "sendkey spc"; sleep 8; escreve "$SN"; sleep 1; mon "sendkey ret"; }
pede() { cd $GITHUB_WORKSPACE; envia /painel/entrar --data-urlencode usuario=ti --data-urlencode "senha=$SENHA" >/dev/null; envia /painel/maquinas/$M/bios/parar -d tela=$1 -d aviso=$2 -d ciente=1; cd /mnt/vm; }
job() { sql "select 'FATO job ' || id || ' ' || type || ': ' || state || ' ' || detail from jobs order by id desc limit 1"; }
entregue() { for _ in $(seq 60); do [ "$(sql "select state from jobs order by id desc limit 1")" = "$1" ] && return 0; sleep 15; done; echo "FATO não chegou a $1"; job; return 1; }
entra; sleep 60; foto entrou
echo "##### a tela da BIOS"; pede bios 2; sql "select 'FATO estado inicial: ' || state from jobs order by id desc limit 1"; for i in $(seq 60); do sleep 15; [ "$(sql "select state from jobs order by id desc limit 1")" != pending ] && break; done; job; sleep 40; foto aviso-bios; sleep 110; foto bios1; sleep 30; foto bios2; sleep 60; foto bios3; job
mon system_reset; sleep 150; foto voltou1; for i in $(seq 40); do sleep 15; S1=$(sql "select state from jobs order by id desc limit 1"); case $S1 in done|failed|rejected|concluido) break;; esac; done; job
echo "##### as opções"; entra; sleep 60; pede opcoes 2; for i in $(seq 60); do sleep 15; [ "$(sql "select state from jobs order by id desc limit 1")" != pending ] && break; done; job; sleep 40; foto aviso-opcoes; sleep 130; foto opcoes1; sleep 40; foto opcoes2; mon "sendkey ret"; sleep 5; foto opcoes3
mon system_reset; sleep 200; foto voltou2; for i in $(seq 40); do sleep 15; S1=$(sql "select state from jobs order by id desc limit 1"); case $S1 in done|failed|rejected|concluido) break;; esac; done; job
echo "##### cancelado"; entra; sleep 60; pede bios 5; for i in $(seq 60); do sleep 15; [ "$(sql "select state from jobs order by id desc limit 1")" != pending ] && break; done; job; mon "sendkey meta_l-r"; sleep 4; escreve "shutdown_/a"; sleep 1; foto cancela; mon "sendkey ret"; sleep 20; foto cancelou
for i in $(seq 140); do sleep 20; S1=$(sql "select state from jobs order by id desc limit 1"); case $S1 in done|failed|rejected|falhou) break;; esac; done; job; sleep 60; mon system_reset; sleep 60; foto depois1; sleep 60; foto depois2
kill $(cat pid); grep "level=ERROR" $D/srv.log | cut -c1-300 | head -5; exit 0
