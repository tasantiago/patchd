#!/bin/bash
# pt.sh <11|10>: o ciclo com a mídia em português: o Windows 11 Pro, por volume, e o Windows 10 Enterprise de avaliação, que não pede chave.
B=https://software-static.download.prss.microsoft.com/dbazure; export IDIOMA=pt-BR
[ $1 = 11 ] && { export ISO_USADA=$B/888969d5-f34g-4e03-ac9d-1f9786c66749/26200.6584.250915-1905.25h2_ge_release_svc_refresh_CLIENT_CONSUMER_x64FRE_pt-br.iso; exec bash sonda/prov/ciclo.sh kms; }
export ISO_USADA=$B/988969d5-f34g-4e03-ac9d-1f9786c66750/19045.2006.220908-0225.22h2_release_svc_refresh_CLIENTENTERPRISEEVAL_OEMRET_x64FRE_pt-br.iso EDICAO=
exec bash sonda/prov/ciclo.sh avaliacao
