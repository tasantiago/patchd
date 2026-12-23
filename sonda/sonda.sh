#!/bin/bash
# Sonda temporária dos fatos do macOS sem MDM (nona leva): assumir a conta de suporte com a senha de hoje. Sai antes da PR.
# Só num executor descartável.
D=/private/tmp/sonda; mkdir -p "$D"
echo "### contas"; dscl . -list /Users UniqueID | awk '$2>=500'
go test -c -o "$D/localadmin.test" ./internal/localadmin || exit 1
echo "### localadmin de verdade"
sudo -n env PATCHD_TEST_CORRECOES=1 "$D/localadmin.test" -test.v -test.run DeVerdade -test.timeout 10m
echo "saída: $?"
echo "### contas que sobraram"; dscl . -list /Users UniqueID | awk '$2>=500'
