# comum2.ps1: o .msi aberto por quem não é administrador e por um administrador com o UAC ligado (o caso comum).
param([string]$Arquivo)
$pol = 'HKLM:\SOFTWARE\Microsoft\Windows\CurrentVersion\Policies\System'
"FATO UAC: EnableLUA=$((Get-ItemProperty $pol).EnableLUA) usuario=$((Get-ItemProperty $pol).ConsentPromptBehaviorUser) admin=$((Get-ItemProperty $pol).ConsentPromptBehaviorAdmin)"
$inst = "$env:PUBLIC\patchd-agente.msi"; Copy-Item $Arquivo $inst -Force; icacls $inst /grant "*S-1-1-0:(RX)" | Out-Null
$senha = 'Aa1!' + [guid]::NewGuid().ToString('N').Substring(0, 12)
foreach ($u in 'bia', 'tec') { New-LocalUser $u -Password (ConvertTo-SecureString $senha -AsPlainText -Force) -PasswordNeverExpires | Out-Null; Add-LocalGroupMember Users $u -ErrorAction SilentlyContinue }
Add-LocalGroupMember Administrators tec
Set-Service seclogon -StartupType Manual; Start-Service seclogon
$p = Start-Process "$env:SystemRoot\System32\msiexec.exe" "/i `"$inst`" /qn /l*v `"$env:PUBLIC\bia.log`"" -Credential (New-Object PSCredential 'bia', (ConvertTo-SecureString $senha -AsPlainText -Force)) -WorkingDirectory $env:PUBLIC -PassThru; $null = $p.Handle
if ($p.WaitForExit(60000)) { "FATO bia, comum, calado: saiu $($p.ExitCode)" } else { 'FATO bia, calado: não saiu'; $p.Kill() }
Get-Content "$env:PUBLIC\bia.log" -ErrorAction SilentlyContinue | Select-String 'rror [0-9]|return value 3|privil' | Select-Object -First 4 | ForEach-Object { "$_".Substring(0, [Math]::Min(240, "$_".Length)) }
"FATO bia instalou? $(Test-Path 'C:\Program Files\patchd\patchd-agent.exe')"
Set-ItemProperty $pol ConsentPromptBehaviorUser 0; Set-ItemProperty $pol ConsentPromptBehaviorAdmin 0
& "$PSScriptRoot\janela2.ps1" -Arquivo $inst -Foto bia -Como bia -Senha $senha -Espera 40
"FATO bia instalou? $(Test-Path 'C:\Program Files\patchd\patchd-agent.exe')"
& "$PSScriptRoot\janela2.ps1" -Arquivo $inst -Foto tec -Como tec -Senha $senha -Espera 90
"FATO tec instalou? $(Test-Path 'C:\Program Files\patchd\patchd-agent.exe')"
foreach ($u in 'bia', 'tec') { Remove-LocalUser $u }
