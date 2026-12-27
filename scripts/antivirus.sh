#!/usr/bin/env bash
# Os executáveis que vão para os computadores, olhados por antivírus e regras de detecção de verdade (docs/antivirus.md).
#
#   clamav    o ClamAV, com as assinaturas de hoje
#   yara      as regras públicas que o YARA Forge reúne (umas 11 mil)
#   defender  o Microsoft Defender, só no Windows, sem mandar amostra nenhuma para fora
#
# Uso, depois do scripts/build.sh:
#   scripts/antivirus.sh clamav yara          olha a pasta dist/, o .msi que o painel montaria com ela e os arquivos do pen drive
#   PASTA=/outra scripts/antivirus.sh yara    olha outra pasta
#
# Sai com erro quando algum acusa um arquivo. O motor que não pôde ser atualizado ou baixado não acusa ninguém: o aviso diz que ele não olhou.
set -euo pipefail

cd "$(dirname "$0")/.."
PASTA="${PASTA:-dist}"
[ $# -gt 0 ] || { sed -n '2,13p' "$0"; exit 2; }
[ -d "$PASTA" ] || { echo "ERRO: não há $PASTA: rode antes o scripts/build.sh" >&2; exit 2; }
temp="$(mktemp -d)"
trap 'rm -rf "$temp"' EXIT
acusou=0
olhar=("$PASTA")

# O .msi é o servidor que monta, na hora do download: um de exemplo de cada processador, com os agentes deste build, passa junto.
if [ -f "$PASTA/patchd-agent-windows-amd64.exe" ]; then
  mkdir "$temp/msi"
  caminho() { if command -v cygpath >/dev/null; then cygpath -am "$1"; else realpath "$1"; fi; }
  PATCHD_TEST_AGENTES="$(caminho "$PASTA")" PATCHD_TEST_MSI="$(caminho "$temp/msi")" go test -count=1 -run '^TestInstaladoresParaOsAntivirus$' ./internal/winpkg
  olhar+=("$temp/msi")
fi

# Os arquivos do pen drive de instalação (docs/provisionamento.md) também são montados na hora: os do Windows, do Ubuntu, do Fedora e do Debian.
mkdir "$temp/pendrive"
PATCHD_TEST_PENDRIVE="$(if command -v cygpath >/dev/null; then cygpath -am "$temp/pendrive"; else realpath "$temp/pendrive"; fi)" go test -count=1 -run '^TestPenDriveParaOsAntivirus$' ./internal/winmedia ./internal/linuxmedia
olhar+=("$temp/pendrive")

cego=""
nao_olhou() { cego=1; echo "::warning::$1"; }

olha_clamav() {
  command -v clamscan >/dev/null || { nao_olhou "o ClamAV não está instalado (apt install clamav)"; return; }
  if ! freshclam --quiet --datadir="$temp" --log="$temp/freshclam.log" --user="$(id -un)"; then
    tail -3 "$temp/freshclam.log" >&2 || true
    nao_olhou "as assinaturas do ClamAV não puderam ser baixadas: ele não olhou"
    return
  fi
  clamscan --version --database="$temp"
  clamscan --database="$temp" --detect-pua=yes --max-filesize=400M --max-scansize=800M --recursive "${olhar[@]}" || acusou=1
}

olha_yara() {
  command -v yara >/dev/null || { nao_olhou "o YARA não está instalado (apt install yara unzip)"; return; }
  if ! curl -fsSL --retry 3 -o "$temp/regras.zip" https://github.com/YARAHQ/yara-forge/releases/latest/download/yara-forge-rules-full.zip || ! unzip -qo "$temp/regras.zip" -d "$temp/regras"; then
    nao_olhou "as regras do YARA Forge não puderam ser baixadas: ele não olhou"
    return
  fi
  local regras achado
  regras="$(find "$temp/regras" -name '*.yar' | head -1)"
  echo "YARA Forge: $(grep -c '^rule ' "$regras") regras"
  achado="$(for p in "${olhar[@]}"; do yara -w -r "$regras" "$p"; done)" # por pasta: ler as regras leva segundos
  if [ -n "$achado" ]; then
    echo "$achado"
    acusou=1
  fi
}

olha_defender() {
  local mp="${MPCMDRUN:-/c/Program Files/Windows Defender/MpCmdRun.exe}" arquivo i saida saiu
  [ -x "$mp" ] || { nao_olhou "o Microsoft Defender só existe no Windows"; return; }
  export MSYS2_ARG_CONV_EXCL='*'
  # Às vezes o serviço dele está parado na máquina do CI (0x800106ba). Sem proibir antes o envio de amostras, ele não olha nada.
  for i in 1 2 3 4 5 6; do
    powershell -NoProfile -Command 'try { if ((Get-Service WinDefend).Status -ne "Running") { Start-Service WinDefend }; Set-MpPreference -SubmitSamplesConsent 2 -MAPSReporting 0 -ErrorAction Stop } catch { Write-Host $_.Exception.Message; exit 1 }' && break
    [ "$i" -lt 6 ] || { nao_olhou "o serviço do Microsoft Defender não subiu: ele não olhou"; return; }
    sleep "${ESPERA:-10}"
  done
  "$mp" -SignatureUpdate >/dev/null 2>&1 || nao_olhou "as assinaturas do Defender são as que já estavam aqui"
  powershell -NoProfile -Command '"Defender: assinaturas " + (Get-MpComputerStatus).AntivirusSignatureVersion'
  while IFS= read -r arquivo; do # -DisableRemediation: não apaga nada, e olha também as pastas de fora da proteção
    saiu=0
    saida="$("$mp" -Scan -ScanType 3 -File "$(cygpath -aw "$arquivo")" -DisableRemediation 2>&1)" || saiu=$?
    grep -iE "threat|file  " <<<"$saida" || true
    [ "$saiu" != 0 ] || continue
    # O MpCmdRun sai com 2 quando acha algo e também quando não consegue olhar: o texto diz qual dos dois.
    if grep -iE "threat" <<<"$saida" | grep -qiv "no threats"; then
      echo "ACUSOU: $arquivo"
      acusou=1
    else
      nao_olhou "o Microsoft Defender não conseguiu olhar $arquivo (saída $saiu): $(tail -n 1 <<<"$saida")"
    fi
  done < <(find "${olhar[@]}" -type f)
}

for motor in "$@"; do
  case "$motor" in
    clamav | yara | defender) echo "== $motor"; "olha_$motor" ;;
    *) echo "ERRO: motor desconhecido: $motor" >&2; exit 2 ;;
  esac
done
[ "$acusou" = 0 ] || { echo "ERRO: um antivírus tomaria um destes arquivos por vírus. Veja docs/antivirus.md." >&2; exit 1; }
echo "ninguém acusou nada${cego:+, mas nem tudo foi olhado: veja os avisos acima}"
