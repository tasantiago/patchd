#!/bin/bash
go build -o /c/osi.exe ./cmd/zzosi || exit 1
printf '@echo off\r\nC:\\osi.exe > C:\\system.txt 2>&1\r\n' > /c/roda.cmd; export MSYS_NO_PATHCONV=1
schtasks /create /tn patchdteste /ru SYSTEM /sc once /st 23:59 /f /tr 'C:\roda.cmd'; schtasks /run /tn patchdteste; sleep 45; echo "#### como SYSTEM"; cat /c/system.txt; echo "#### como administrador"; /c/osi.exe; exit 0
