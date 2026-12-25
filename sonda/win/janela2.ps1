# janela2.ps1: abre o .msi como os dois cliques fariam, conta cada janela que aparece (com o texto e a hora), fotografa e fecha a última.
param([string]$Arquivo, [string]$Foto, [int]$Espera = 100, [string]$Como = '', [string]$Senha = '')
Add-Type -AssemblyName System.Drawing, System.Windows.Forms
Add-Type @"
using System; using System.Text; using System.Collections.Generic; using System.Runtime.InteropServices;
public static class W {
  delegate bool P(IntPtr h, IntPtr l);
  [DllImport("user32.dll")] static extern bool EnumWindows(P p, IntPtr l);
  [DllImport("user32.dll")] static extern bool EnumChildWindows(IntPtr h, P p, IntPtr l);
  [DllImport("user32.dll")] static extern bool IsWindowVisible(IntPtr h);
  [DllImport("user32.dll")] static extern uint GetWindowThreadProcessId(IntPtr h, out uint pid);
  [DllImport("user32.dll", CharSet=CharSet.Unicode)] static extern int GetClassName(IntPtr h, StringBuilder s, int n);
  [DllImport("user32.dll", CharSet=CharSet.Unicode)] static extern int GetWindowText(IntPtr h, StringBuilder s, int n);
  [DllImport("user32.dll", CharSet=CharSet.Unicode)] static extern IntPtr SendMessageTimeout(IntPtr h, uint m, IntPtr w, StringBuilder l, uint f, uint t, out IntPtr r);
  [DllImport("user32.dll")] public static extern bool PostMessage(IntPtr h, uint m, IntPtr w, IntPtr l);
  static string Text(IntPtr h) { var s = new StringBuilder(4000); IntPtr r; SendMessageTimeout(h, 0x000D, (IntPtr)4000, s, 2, 500, out r); return s.ToString(); }
  public static List<string[]> All() {
    var o = new List<string[]>();
    EnumWindows((h, l) => { if (!IsWindowVisible(h)) return true; var c = new StringBuilder(200); GetClassName(h, c, 200); if (c.ToString() != "#32770") return true;
      var t = new StringBuilder(400); GetWindowText(h, t, 400); uint pid; GetWindowThreadProcessId(h, out pid); var k = new StringBuilder();
      EnumChildWindows(h, (x, y) => { var s = Text(x); if (s != "") k.Append(s).Append(" | "); return true; }, IntPtr.Zero);
      o.Add(new string[]{h.ToString(), pid.ToString(), t.ToString(), k.ToString()}); return true; }, IntPtr.Zero);
    return o; }
}
"@
function Foto($n) {
  try { $b = [System.Windows.Forms.Screen]::PrimaryScreen.Bounds; $m = New-Object System.Drawing.Bitmap $b.Width, $b.Height; $g = [System.Drawing.Graphics]::FromImage($m); $g.CopyFromScreen($b.Location, [System.Drawing.Point]::Empty, $b.Size)
    $e = [System.Drawing.Imaging.ImageCodecInfo]::GetImageEncoders() | Where-Object MimeType -eq 'image/jpeg'; $q = New-Object System.Drawing.Imaging.EncoderParameters 1; $q.Param[0] = New-Object System.Drawing.Imaging.EncoderParameter ([System.Drawing.Imaging.Encoder]::Quality), 60L
    $f = New-Object System.IO.MemoryStream; $m.Save($f, $e, $q); $t64 = [Convert]::ToBase64String($f.ToArray()); for ($i = 0; $i -lt $t64.Length; $i += 4000) { "FOTO $n " + $t64.Substring($i, [Math]::Min(4000, $t64.Length - $i)) } } catch { "FATO sem foto: $_" }
}
$t = Get-Date
if ($Como) { $p = Start-Process "$env:SystemRoot\System32\msiexec.exe" "/i `"$Arquivo`"" -Credential (New-Object PSCredential $Como, (ConvertTo-SecureString $Senha -AsPlainText -Force)) -WorkingDirectory $env:PUBLIC -PassThru; $null = $p.Handle }
else { $p = Start-Process -FilePath $Arquivo -PassThru; $null = $p.Handle }
$vistas = @{}; $n = 0; $fim = $false; $saiu = $null
while (((Get-Date) - $t).TotalSeconds -lt $Espera -and -not $fim) {
  if ($null -eq $saiu -and $p.HasExited) { $saiu = $p.ExitCode; "FATO $Foto`: o msiexec saiu $saiu em $([int]((Get-Date) - $t).TotalSeconds)s" }
  foreach ($j in [W]::All()) {
    $txt = $j[3] -replace "\s+", ' '; $chave = $j[0] + ($txt -replace '\d', '')
    if ($vistas[$chave]) { continue }; $vistas[$chave] = 1
    $quem = (Get-Process -Id $j[1] -ErrorAction SilentlyContinue).ProcessName
    "FATO $Foto`: janela aos $([math]::Round(((Get-Date) - $t).TotalSeconds, 1))s, de $quem, título [$($j[2])]: $txt"
    if ($n -lt 3) { $n++; Foto "$Foto-$n" }
    if ($txt -match 'computador|servidor|antiv' -and $txt -notmatch 'Aguarde enquanto') {
      Start-Sleep 1; Foto "$Foto-fim"
      foreach ($b in 3, 2, 1) { [void][W]::PostMessage([IntPtr][int64]$j[0], 0x0111, [IntPtr]$b, [IntPtr]::Zero); Start-Sleep -Milliseconds 300 }; Start-Sleep 1; [void][W]::PostMessage([IntPtr][int64]$j[0], 0x0010, [IntPtr]::Zero, [IntPtr]::Zero); Start-Sleep 1
      $ficou = @([W]::All() | Where-Object { $_[0] -eq $j[0] }).Count; "FATO $Foto`: a janela fechou? $($ficou -eq 0)"
      $fim = $true
    }
  }
  Start-Sleep -Milliseconds 300
}
if (-not $fim) { "FATO $Foto`: sem a janela do fim em $Espera s"; Foto "$Foto-nada" }
if ($null -eq $saiu) { if ($p.WaitForExit(20000)) { "FATO $Foto`: o msiexec saiu $($p.ExitCode)" } else { "FATO $Foto`: o msiexec não saiu"; $p.Kill() } }
