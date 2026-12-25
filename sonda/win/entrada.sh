#!/bin/bash
# entrada.sh: quem lê a entrada do comando, o script ou o próprio PowerShell? O jeito antigo (JSON em base64, [Console]::In) e o novo (bytes, OpenStandardInput).
export MSYS2_ARG_CONV_EXCL='*' MSYS_NO_PATHCONV=1; unset PSModulePath; cd "$RUNNER_TEMP"
python -c "
import os,json,base64
b=os.urandom(3_000_000); open('bytes.bin','wb').write(b)
open('um.json','w').write(json.dumps({'Binary':base64.b64encode(b).decode(),'Token':'x'}))
open('linhas.txt','w').write('uma\ndois\ntres\nquatro\ncinco\n'*2000)"
wc -c bytes.bin um.json linhas.txt
antigo='$ProgressPreference = "SilentlyContinue"; $t = [Console]::In.ReadToEnd(); "leu " + $t.Length; try { $p = $t | ConvertFrom-Json; "json " + $p.Token } catch { "sem json" }'
cod=$(printf '%s' "$antigo" | iconv -f UTF-8 -t UTF-16LE | base64 -w0)
for i in 1 2 3; do echo "FATO antigo, json de uma linha: $(powershell.exe -EncodedCommand $cod < um.json | tr -d '\r' | tr '\n' ' ')"; done
for i in 1 2 3; do echo "FATO antigo, texto de 10000 linhas (esperado $(wc -c < linhas.txt)): $(powershell.exe -EncodedCommand $cod < linhas.txt | tr -d '\r' | tr '\n' ' ')"; done
novo='$m = New-Object System.IO.MemoryStream; [Console]::OpenStandardInput().CopyTo($m); $m.Position = 0; (Get-FileHash -InputStream $m -Algorithm SHA256).Hash.ToLower()'
echo "FATO certo: $(sha256sum bytes.bin | cut -c1-64)"
for i in 1 2 3; do echo "FATO bytes, sem o InputFormat: $(powershell.exe -NoProfile -NonInteractive -Command "$novo" < bytes.bin | tr -d '\r')"; done
for i in 1 2 3; do echo "FATO bytes, com -InputFormat None: $(powershell.exe -NoProfile -NonInteractive -InputFormat None -Command "$novo" < bytes.bin | tr -d '\r')"; done
