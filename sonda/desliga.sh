#!/bin/bash
# desliga.sh: que combinações do shutdown o Windows aceita para parar na BIOS (/fw) e nas opções (/o). Cada uma é cancelada na hora.
cat > /c/teste.cmd <<'C'
@echo off
setlocal enabledelayedexpansion
set N=0
for %%a in ("/r /o /t 600" "/r /o /t 600 /c teste" "/r /o /t 600 /d p:2:4" "/r /o /t 600 /d p:4:1" "/r /o /t 600 /d p:2:4 /c teste" "/r /o /f /t 600 /d p:2:4 /c teste" "/r /o /t 600 /d p:0:0 /c teste" "/r /fw /t 600" "/r /fw /t 600" "/a /fw" "/r /fw /t 600 /d p:2:4 /c teste" "/r /t 600 /d p:2:4 /c teste") do (
  shutdown.exe %%~a > C:\saida.txt 2>&1
  set E=!errorlevel!
  set /p L=<C:\saida.txt
  echo FATO %1 [%%~a] =^> !E! !L!
  set L=
  type nul > C:\saida.txt
  shutdown.exe /a >nul 2>&1
)
C
unix2dos /c/teste.cmd 2>/dev/null || sed -i 's/$/\r/' /c/teste.cmd
export MSYS_NO_PATHCONV=1; whoami; cmd /c 'C:\teste.cmd admin'
cmd /c 'schtasks /create /tn patchdteste /ru SYSTEM /sc once /st 23:59 /f /tr "cmd /c C:\teste.cmd system > C:\system.txt 2>&1"'; cmd /c 'schtasks /run /tn patchdteste'; sleep 25; cat /c/system.txt
bcdedit /enum '{current}' | sed 's/^/bcd: /'; reagentc /info | sed 's/^/FATO re: /'; exit 0
