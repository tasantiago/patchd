# winrm.ps1: liga o WinRM com HTTPS neste executor descartável do CI, com um certificado confiável para o IP dele, e cria uma conta de implantação.
# O teste do instalador do agente (internal/api, TestInstaladorDoWindowsDeVerdade) instala por ele, como a Descoberta faz.
$ErrorActionPreference = 'Stop'
$ip = (Get-NetIPConfiguration | Where-Object IPv4DefaultGateway | Select-Object -First 1).IPv4Address.IPAddress
$senha = 'Zz9!' + [guid]::NewGuid().ToString('N')
Write-Output "::add-mask::$senha"
New-LocalUser implanta -Password (ConvertTo-SecureString $senha -AsPlainText -Force) -PasswordNeverExpires | Out-Null
Add-LocalGroupMember -SID S-1-5-32-544 -Member implanta
$cert = New-SelfSignedCertificate -Subject 'CN=estacao.exemplo.local' -CertStoreLocation Cert:\LocalMachine\My -TextExtension @("2.5.29.17={text}DNS=estacao.exemplo.local&IPAddress=$ip", '2.5.29.37={text}1.3.6.1.5.5.7.3.1')
$raiz = New-Object System.Security.Cryptography.X509Certificates.X509Store 'Root', 'LocalMachine'
$raiz.Open('ReadWrite'); $raiz.Add($cert); $raiz.Close()
Enable-PSRemoting -SkipNetworkProfileCheck -Force -WarningAction SilentlyContinue | Out-Null
Get-ChildItem WSMan:\localhost\Listener | Where-Object { $_.Keys -contains 'Transport=HTTPS' } | Remove-Item -Recurse -Force # o que já vem no executor
New-Item -Path WSMan:\localhost\Listener -Transport HTTPS -Address * -CertificateThumbPrint $cert.Thumbprint -HostName estacao.exemplo.local -Force | Out-Null
"PATCHD_TEST_WINRM=$ip`nPATCHD_TEST_WINRM_USUARIO=$env:COMPUTERNAME\implanta`nPATCHD_TEST_WINRM_SENHA=$senha" | Out-File $env:GITHUB_ENV -Append -Encoding utf8
Write-Output "WinRM com HTTPS em $ip"
