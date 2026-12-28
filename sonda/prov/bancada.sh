#!/bin/bash
# bancada.sh <dentro|troca>: um pen drive para muitos computadores no Windows. dentro: o instalador chama outro instalador, com a resposta da ficha.
# troca: a resposta geral instala, e no meio a da ficha entra no lugar dela, com o nome.
MODO=kms; CONTA=suporte; B=https://software-static.download.prss.microsoft.com/dbazure; export IDIOMA=pt-BR
export ISO_USADA=$B/888969d5-f34g-4e03-ac9d-1f9786c66749/26200.6584.250915-1905.25h2_ge_release_svc_refresh_CLIENT_CONSUMER_x64FRE_pt-br.iso
. sonda/prov/comum.sh; kit apagar
python3 sonda/prov/troca.py $1
grep -v '^#' sonda/prov/ciclo.sh | sed 's/^MODO=$1; CONTA=suporte; . sonda\/prov\/comum.sh; kit apagar; //; s/; exit 0$//' > /tmp/ciclo2.sh; head -2 /tmp/ciclo2.sh | cut -c1-120
. /tmp/ciclo2.sh; le patchd/diario.txt; exit 0
