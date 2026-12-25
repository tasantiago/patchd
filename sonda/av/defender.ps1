param([string]$Pasta)
$ErrorActionPreference = 'Continue'
Set-MpPreference -SubmitSamplesConsent 2 -MAPSReporting 0
$mp = "$env:ProgramFiles\Windows Defender\MpCmdRun.exe"
$s = Get-MpComputerStatus; "FATO serviço=$($s.AMServiceEnabled) tempo real=$($s.RealTimeProtectionEnabled) assinaturas=$($s.AntivirusSignatureVersion) de $($s.AntivirusSignatureLastUpdated)"
& $mp -SignatureUpdate 2>&1 | Select-Object -Last 3
$x = Get-MpPreference; "FATO exclusões: $($x.ExclusionPath -join ', ') | $($x.ExclusionExtension -join ', ') | $($x.ExclusionProcess -join ', ')"
foreach ($e in $x.ExclusionPath) { Remove-MpPreference -ExclusionPath $e }
Set-MpPreference -DisableRealtimeMonitoring $false -DisableBehaviorMonitoring $false -DisableIOAVProtection $false -DisableScriptScanning $false -PUAProtection Enabled -ErrorAction SilentlyContinue
Start-Sleep 5; $s = Get-MpComputerStatus; "FATO agora: tempo real=$($s.RealTimeProtectionEnabled) comportamento=$($s.BehaviorMonitorEnabled) assinaturas=$($s.AntivirusSignatureVersion) de $($s.AntivirusSignatureLastUpdated)"
# o motor está vivo? O arquivo de teste da própria indústria (EICAR), montado aqui, tem de ser pego.
$t = "$env:PUBLIC\teste.txt"; $a = 'X5O!P%@AP[4\PZX54(P^)7CC)7}$'; $b = 'EICAR-STANDARD-ANTIVIRUS-TEST-FILE!$H+H*'; try { [IO.File]::WriteAllText($t, $a + $b) } catch { "gravar: $_" }; Start-Sleep 2; & $mp -Scan -ScanType 3 -File $t -DisableRemediation 2>&1 | Select-Object -Last 6; "FATO o arquivo de teste: saiu $LASTEXITCODE (2 é pego)"
foreach ($f in Get-ChildItem $Pasta) { & $mp -Scan -ScanType 3 -File $f.FullName -DisableRemediation 2>&1 | Select-Object -Last 4; "FATO $($f.Name): saiu $LASTEXITCODE (0 é limpo)" }
"FATO a instalação com a proteção ligada"
$p = Start-Process msiexec "/i `"$Pasta\patchd-agente-amd64.msi`" /qn" -PassThru -Wait; "FATO msiexec saiu $($p.ExitCode)"
Start-Sleep 60; Get-CimInstance Win32_Service -Filter "Name='patchd-agent'" | ForEach-Object { "FATO serviço: $($_.State) $($_.PathName)" }
Get-Content C:\ProgramData\patchd\logs\agent.log -ErrorAction SilentlyContinue | Select-Object -First 8 | ForEach-Object { "$_".Substring(0, [Math]::Min(300, "$_".Length)) }
"FATO detecções: $(@(Get-MpThreatDetection).Count)"; Get-MpThreatDetection | Format-List ThreatID, Resources, ProcessName, ActionSuccess | Out-String; Get-MpThreat | Format-List ThreatName, SeverityID, Resources | Out-String
"FATO o programa continua lá: $(Test-Path 'C:\Program Files\patchd\patchd-agent.exe')"
