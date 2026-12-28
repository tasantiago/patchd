#!/bin/bash
# anterior.sh <um|varios>: a ficha com a imagem "da casa" vai para o disco pelo DISM. Aqui a imagem é a oficial, pelo número 6.
export PROPRIA="-d midia=propria -d indice=6"; [ "$1" = varios ] && set -- kms varios || set -- kms; . sonda/prov/ciclo.sh
