# comum.ps1: o instalador aberto por quem não é administrador e por um administrador com o UAC ligado (o caso comum).
param([string]$Arquivo)
$pol = 'HKLM:\SOFTWARE\Microsoft\Windows\CurrentVersion\Policies\System'
$inst = "$env:PUBLIC\inst.exe"; Copy-Item $Arquivo $inst -Force; icacls $inst /grant "*S-1-1-0:(RX)" | Out-Null
$senha = 'Aa1!' + [guid]::NewGuid().ToString('N').Substring(0, 12)
foreach ($u in 'bia', 'tec') { New-LocalUser $u -Password (ConvertTo-SecureString $senha -AsPlainText -Force) -PasswordNeverExpires | Out-Null; Add-LocalGroupMember Users $u -ErrorAction SilentlyContinue }
Add-LocalGroupMember Administrators tec
$cred = { param($u) New-Object PSCredential $u, (ConvertTo-SecureString $senha -AsPlainText -Force) }
Set-Service seclogon -StartupType Manual; Start-Service seclogon
function Abre($u, $arg) {
  $p = if ($arg) { Start-Process $inst $arg -Credential (& $cred $u) -WorkingDirectory $env:PUBLIC -PassThru } else { Start-Process $inst -Credential (& $cred $u) -WorkingDirectory $env:PUBLIC -PassThru }
  $null = $p.Handle; $p
}
$p = Abre 'bia' '/quiet'; if ($p.WaitForExit(60000)) { "FATO bia, comum, calado: saiu $($p.ExitCode)" } else { 'FATO bia, calado: não saiu'; $p.Kill() }
Add-Type @"
using System; using System.Text; using System.Runtime.InteropServices;
public static class K {
  [DllImport("user32.dll", CharSet=CharSet.Unicode)] public static extern IntPtr FindWindow(string c, string t);
  [DllImport("user32.dll")] public static extern IntPtr GetDlgItem(IntPtr h, int id);
  [DllImport("user32.dll", CharSet=CharSet.Unicode)] public static extern int GetWindowText(IntPtr h, StringBuilder s, int n);
  [DllImport("user32.dll", CharSet=CharSet.Unicode)] public static extern IntPtr SendMessage(IntPtr h, uint m, IntPtr w, StringBuilder l);
  [DllImport("user32.dll")] public static extern IntPtr PostMessage(IntPtr h, uint m, IntPtr w, IntPtr l);
}
"@
function Janela($quem, $p) {
  $h = [IntPtr]::Zero
  for ($i = 0; $i -lt 120; $i++) { Start-Sleep -Milliseconds 500; $h = [K]::FindWindow('#32770', 'Agente da equipe de TI'); if ($h -ne [IntPtr]::Zero) { break }; if ($p.HasExited) { break } }
  Get-CimInstance Win32_Process -Filter "Name='inst.exe'" | ForEach-Object { "FATO $quem`: processo $($_.ProcessId), pai $($_.ParentProcessId): $($_.CommandLine)" }
  if ($h -eq [IntPtr]::Zero) { "FATO $quem`: sem janela"; if ($p.HasExited) { "FATO $quem`: saiu $($p.ExitCode)" } else { $p.Kill() }; return }
  $s = New-Object System.Text.StringBuilder 2000; [void][K]::SendMessage([K]::GetDlgItem($h, 0xFFFF), 0x000D, [IntPtr]2000, $s)
  "FATO $quem`: a janela diz: " + ($s.ToString() -replace "`r?`n", ' / ')
  [void][K]::PostMessage($h, 0x0111, [IntPtr]2, [IntPtr]::Zero); [void][K]::PostMessage($h, 0x0010, [IntPtr]::Zero, [IntPtr]::Zero)
  if ($p.WaitForExit(20000)) { "FATO $quem`: saiu $($p.ExitCode)" } else { "FATO $quem`: não saiu"; $p.Kill() }
}
# O usuário comum, com a política que nega em vez de pedir a senha de um administrador; e o administrador, que o Windows sobe sem perguntar (aqui não há quem responda).
Set-ItemProperty $pol ConsentPromptBehaviorUser 0; Set-ItemProperty $pol ConsentPromptBehaviorAdmin 0
Janela 'bia, dois cliques' (Abre 'bia' '')
Janela 'tec, administrador, dois cliques' (Abre 'tec' '')
runas /trustlevel:0x20000 "cmd /c $inst /quiet > $env:PUBLIC\saida.txt 2>&1" | Out-Null; Start-Sleep 8; 'FATO restrito, calado: ' + ((Get-Content "$env:PUBLIC\saida.txt" -Encoding UTF8) -join ' / ')
foreach ($u in 'bia', 'tec') { Remove-LocalUser $u }
