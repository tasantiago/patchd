#!/bin/bash
# medida.sh <motores>: o scripts/antivirus.sh de verdade, com o código novo, e a mesma coisa com o de antes, para comparar.
[ "$RUNNER_OS" = Linux ] && { sudo apt-get update -qq; sudo apt-get install -y -qq clamav clamav-freshclam yara unzip >/dev/null 2>&1; }
PATCHD_BUILD_SERVER=0 bash scripts/build.sh v0.0.0-dev 2>&1 | tail -3; ls -la dist
bash scripts/antivirus.sh "$@"; echo "FATO com o código novo, saiu $?"
