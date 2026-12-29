#!/bin/bash
# Os testes de verdade do que o agente só faz como root num Mac. Só num executor descartável: mudam a máquina.
set -euo pipefail
[ "${PATCHD_TEST_CORRECOES:-}" = 1 ] || { echo "PATCHD_TEST_CORRECOES não é 1: nada a fazer"; exit 1; }
tmp=$(mktemp -d)
for p in macpkg macsession macrestart macremove macinstall isolate tempadmin localadmin filevault quickfix; do # o isolate corta a rede por alguns segundos; o quickfix por último: ele bloqueia a tela
  go test -c -o "$tmp/$p.test" "./internal/$p"
  (cd "internal/$p" && sudo -n --preserve-env=PATCHD_TEST_CORRECOES "$tmp/$p.test" -test.run 'DeVerdade$' -test.v -test.timeout 10m)
done
# O instalador que o painel entrega, com o agente de verdade.
export PATCHD_TEST_AGENTE="$tmp/agente"
go build -ldflags '-X github.com/tasantiago/patchd/internal/buildinfo.Version=v0.90.0' -o "$PATCHD_TEST_AGENTE" ./cmd/agent
go test -c -o "$tmp/api.test" ./internal/api
(cd internal/api && sudo -n --preserve-env=PATCHD_TEST_CORRECOES,PATCHD_TEST_AGENTE "$tmp/api.test" -test.run 'DeVerdade$' -test.v -test.timeout 10m)
# A imagem preparada sem rede, que só se registra depois do activate, e o registro que espera o token ser renovado.
go test -c -o "$tmp/agent.test" ./cmd/agent
(cd cmd/agent && sudo -n --preserve-env=PATCHD_TEST_CORRECOES,PATCHD_TEST_AGENTE "$tmp/agent.test" -test.run '^Test(ImagemSemRede|RegistroQueEspera|Recuperacao)DeVerdade$' -test.v -test.timeout 10m)
