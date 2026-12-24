# janela.ps1: abre o instalador como os dois cliques fariam, lê a janela do fim, fotografa e fecha.
param([string]$Arquivo, [string]$Foto)
Add-Type -AssemblyName System.Drawing, System.Windows.Forms
Add-Type @"
using System; using System.Text; using System.Runtime.InteropServices;
public static class J {
  [DllImport("user32.dll", CharSet=CharSet.Unicode)] public static extern IntPtr FindWindow(string c, string t);
  [DllImport("user32.dll")] public static extern IntPtr GetDlgItem(IntPtr h, int id);
  [DllImport("user32.dll", CharSet=CharSet.Unicode)] public static extern int GetWindowText(IntPtr h, StringBuilder s, int n);
  [DllImport("user32.dll")] public static extern IntPtr PostMessage(IntPtr h, uint m, IntPtr w, IntPtr l);
}
"@
$t = Get-Date
$p = Start-Process -FilePath $Arquivo -PassThru
$h = [IntPtr]::Zero
for ($i = 0; $i -lt 240; $i++) { Start-Sleep -Milliseconds 500; $h = [J]::FindWindow("#32770", "Agente da equipe de TI"); if ($h -ne [IntPtr]::Zero) { break }; if ($p.HasExited) { break } }
if ($h -eq [IntPtr]::Zero) { "FATO sem janela; saiu $($p.ExitCode)"; return }
$s = New-Object System.Text.StringBuilder 2000; [void][J]::GetWindowText([J]::GetDlgItem($h, 0xFFFF), $s, 2000)
"FATO janela em $([int]((Get-Date) - $t).TotalSeconds)s: " + ($s.ToString() -replace "`r?`n", ' / ')
try { $b = [System.Windows.Forms.Screen]::PrimaryScreen.Bounds; $m = New-Object System.Drawing.Bitmap $b.Width, $b.Height; $g = [System.Drawing.Graphics]::FromImage($m); $g.CopyFromScreen($b.Location, [System.Drawing.Point]::Empty, $b.Size); $e = [System.Drawing.Imaging.ImageCodecInfo]::GetImageEncoders() | Where-Object MimeType -eq 'image/jpeg'; $q = New-Object System.Drawing.Imaging.EncoderParameters 1; $q.Param[0] = New-Object System.Drawing.Imaging.EncoderParameter ([System.Drawing.Imaging.Encoder]::Quality), 60L
  $f = New-Object System.IO.MemoryStream; $m.Save($f, $e, $q); $t64 = [Convert]::ToBase64String($f.ToArray()); for ($i = 0; $i -lt $t64.Length; $i += 4000) { "FOTO $Foto " + $t64.Substring($i, [Math]::Min(4000, $t64.Length - $i)) } } catch { "FATO sem foto: $_" }
[void][J]::PostMessage($h, 0x0111, [IntPtr]2, [IntPtr]::Zero); [void][J]::PostMessage($h, 0x0010, [IntPtr]::Zero, [IntPtr]::Zero)
if ($p.WaitForExit(20000)) { "FATO a janela fechou; saiu $($p.ExitCode)" } else { "FATO não saiu"; $p.Kill() }
