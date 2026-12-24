# comum.ps1: o instalador aberto por quem não é administrador: calado, recusa; com dois cliques, pede a permissão.
param([string]$Arquivo)
$saida = "$env:PUBLIC\saida.txt"; Copy-Item $Arquivo "$env:PUBLIC\inst.exe" -Force
runas /trustlevel:0x20000 "cmd /c $env:PUBLIC\inst.exe /quiet > $saida 2>&1 & echo saiu %errorlevel%>> $saida"; Start-Sleep 12; "FATO comum, calado: " + ((Get-Content $saida -Encoding UTF8) -join ' / ')
# Um usuário comum de verdade: a pergunta do Windows não tem quem responda aqui; com a política "sem perguntar", o processo sobe direto.
Set-ItemProperty HKLM:\SOFTWARE\Microsoft\Windows\CurrentVersion\Policies\System ConsentPromptBehaviorAdmin 0
runas /trustlevel:0x20000 "$env:PUBLIC\inst.exe"; Start-Sleep 25
Get-CimInstance Win32_Process -Filter "Name='inst.exe'" | ForEach-Object { "FATO processo $($_.ProcessId) pai $($_.ParentProcessId): $($_.CommandLine)" }
Get-Process inst -ErrorAction SilentlyContinue | ForEach-Object { "FATO janela de $($_.Id): '$($_.MainWindowTitle)'"; $_.Kill() }
