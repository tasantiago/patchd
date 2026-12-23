#!/bin/bash
# Sonda temporária dos fatos do macOS sem MDM (vigésima segunda leva): do instalador do painel à versão seguinte, com o primeiro contato em 30 segundos. Sai antes da PR.
export PATCHD_TEST_CORRECOES=1 PATCHD_TEST_AGENTE=/private/tmp/agente-teste
go build -ldflags '-X github.com/tasantiago/patchd/internal/buildinfo.Version=v0.90.0' -o "$PATCHD_TEST_AGENTE" ./cmd/agent && go test -c -o /private/tmp/api.test ./internal/api && (cd internal/api && sudo -n --preserve-env=PATCHD_TEST_CORRECOES,PATCHD_TEST_AGENTE /private/tmp/api.test -test.run 'DeVerdade$' -test.v -test.timeout 10m) 2>&1 | cut -c1-600
bash sonda/pacote.sh 2>&1
