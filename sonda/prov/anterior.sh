#!/bin/bash
# anterior.sh <um|varios>: a ficha com a imagem "da casa" chama o instalador anterior da mídia. Aqui a imagem é a oficial, pelo número 6: prova só a chamada.
export PROPRIA="-d midia=propria -d indice=6"; [ "$1" = varios ] && set -- kms varios || set -- kms; . sonda/prov/ciclo.sh
