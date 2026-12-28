#!/bin/bash
# comum.sh: a VM, o servidor e a ficha, para as sondas do Windows. MODO kms: a imagem usa a chave de volume.
. sonda/prov/vmwin.sh; prepara; (cd /mnt/vm; baixa_iso "${ISO_USADA:-$ISO_PRO}" > /tmp/iso.txt 2>&1) & ISO=$!
cd $GITHUB_WORKSPACE; . sonda/prov/servidor.sh
envia /painel/imagens -d "nome=Windows 11 Pro 25H2" -d sistema=windows -d instalador=windows -d versao=25H2 -d "edicao=${EDICAO-Windows 11 Pro}" -d arquitetura=amd64 -d em-uso=sim -d idioma=${IDIOMA:-en-US} -d teclado=0416:00010416 -d conta=$CONTA $([ $MODO = kms ] && echo -d kms=sim) $PROPRIA
ficha 41200 ABC1200 PC-041200 1
kit() { # kit <escolher|apagar>
  pg -o $D/k.zip -w "FATO pen drive: %{http_code} %{size_download} %{content_type}\n" -H "Origin: $P" $P/painel/provisionamento/$N/pendrive -d disco=$1 -d confirma=41200; rm -rf /tmp/k; mkdir -p /tmp/k; unzip -o -q $D/k.zip -d /tmp/k; }
etapa() { sql "select state || ' ' || stage from provision_orders where id=$N"; }
