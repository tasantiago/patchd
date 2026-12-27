#!/bin/bash
# fatos.sh: o que existe em cada etapa do instalador do Windows 11 25H2, e se o .msi do agente se instala antes da primeira entrada.
R=$PWD; . sonda/prov/vmwin.sh; mkdir -p /tmp/p/patchd
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -ldflags "-s -w -X github.com/tasantiago/patchd/internal/buildinfo.Version=v0.90.0" -o /tmp/agente.exe ./cmd/agent && go run ./sonda/gera /tmp/agente.exe amd64 /tmp/p/patchd/agente.msi && ls -la /tmp/p/patchd
cat > /tmp/p/patchd/serie.vbs <<'X'
On Error Resume Next
Set w = GetObject("winmgmts:\\.\root\cimv2")
If Err.Number <> 0 Then WScript.Echo "erro no WMI: " & Err.Description
For Each b In w.ExecQuery("SELECT SerialNumber FROM Win32_BIOS")
  WScript.Echo "serie=" & b.SerialNumber
Next
For Each b In w.ExecQuery("SELECT Index, InterfaceType, MediaType, Size, PNPDeviceID, Model FROM Win32_DiskDrive")
  WScript.Echo "disco=" & b.Index & " | " & b.InterfaceType & " | " & b.MediaType & " | " & b.Size & " | " & b.PNPDeviceID & " | " & b.Model
Next
For Each b In w.ExecQuery("SELECT SMBIOSAssetTag, SerialNumber FROM Win32_SystemEnclosure")
  WScript.Echo "tombo=" & b.SMBIOSAssetTag
Next
X
cat > /tmp/p/patchd/pe.cmd <<'X'
@echo off
(
ver
set
for %%i in (powershell.exe cscript.exe wscript.exe wmic.exe msg.exe mshta.exe diskpart.exe wpeutil.exe curl.exe choice.exe timeout.exe findstr.exe) do where %%i 2>nul || echo sem %%i
reg query HKLM\HARDWARE\DESCRIPTION\System\BIOS
cscript //nologo %1\patchd\serie.vbs
echo cscript saiu %errorlevel%
wmic bios get serialnumber
powershell -NoProfile -Command "(Get-CimInstance Win32_BIOS).SerialNumber"
curl.exe --version
echo lis dis > x:\dp.txt
echo lis vol >> x:\dp.txt
diskpart /s x:\dp.txt
ipconfig
) > %1\patchd\pe.txt 2>&1
X
cat > /tmp/p/patchd/sp.cmd <<'X'
@echo off
(
ver
whoami
hostname
echo %date% %time%
sc query msiserver
curl.exe --version
reg query "HKLM\SOFTWARE\Microsoft\Cryptography" /v MachineGuid
sc query winmgmt
powershell -NoProfile -Command "(Get-CimInstance Win32_BIOS).SerialNumber; (Get-CimInstance Win32_SystemEnclosure).SMBIOSAssetTag; Get-ExecutionPolicy"
msiexec /i %1\patchd\agente.msi /qn /l*v C:\Windows\Temp\patchd.log
echo msiexec saiu %errorlevel%
sc query patchd-agent
sc qc patchd-agent
dir "C:\Program Files\patchd"
ipconfig
echo %date% %time%
) > %1\patchd\sp.txt 2>&1
copy C:\Windows\Temp\patchd.log %1\patchd\msi.txt
X
cat > /tmp/p/patchd/fl.cmd <<'X'
@echo off
(
ver
whoami
hostname
echo %date% %time%
sc query patchd-agent
reg query "HKLM\SOFTWARE\Microsoft\Cryptography" /v MachineGuid
cscript //nologo C:\Windows\System32\slmgr.vbs /dli
dir "C:\Program Files\patchd" C:\ProgramData\patchd
type C:\ProgramData\patchd\logs\agent.log
dir C:\Windows\Panther\unattend.xml C:\Windows\System32\Sysprep\unattend.xml
findstr /i password C:\Windows\Panther\unattend.xml
net user suporte
reg query "HKLM\SOFTWARE\Microsoft\Windows NT\CurrentVersion" /v ProductName
reg query "HKLM\SOFTWARE\Microsoft\Windows NT\CurrentVersion" /v DisplayVersion
powershell -NoProfile -Command "Get-CimInstance Win32_ComputerSystem | fl Name,Domain; (Get-TimeZone).Id; (Get-Culture).Name; Get-WinUserLanguageList; manage-bde -status c:"
) > %1\patchd\fl.txt 2>&1
type C:\Windows\Panther\setupact.log | findstr /i "unattend serie patchd RunSynchronous" > %1\patchd\panther.txt
shutdown /s /t 5
X
cat > /tmp/p/autounattend.xml <<'X'
<?xml version="1.0" encoding="utf-8"?>
<unattend xmlns="urn:schemas-microsoft-com:unattend" xmlns:wcm="http://schemas.microsoft.com/WMIConfig/2002/State">
<settings pass="windowsPE">
<component name="Microsoft-Windows-International-Core-WinPE" processorArchitecture="amd64" publicKeyToken="31bf3856ad364e35" language="neutral" versionScope="nonSxS"><SetupUILanguage><UILanguage>en-US</UILanguage></SetupUILanguage><InputLocale>0416:00010416</InputLocale><SystemLocale>pt-BR</SystemLocale><UILanguage>en-US</UILanguage><UserLocale>pt-BR</UserLocale></component>
<component name="Microsoft-Windows-Setup" processorArchitecture="amd64" publicKeyToken="31bf3856ad364e35" language="neutral" versionScope="nonSxS">
<RunSynchronous><RunSynchronousCommand wcm:action="add"><Order>1</Order><Path>cmd /c for %d in (C D E F G H I J) do if exist %d:\patchd\pe.cmd call %d:\patchd\pe.cmd %d:</Path></RunSynchronousCommand></RunSynchronous>
<DiskConfiguration><WillShowUI>OnError</WillShowUI><Disk wcm:action="add"><DiskID>0</DiskID><WillWipeDisk>true</WillWipeDisk><CreatePartitions>
<CreatePartition wcm:action="add"><Order>1</Order><Type>EFI</Type><Size>300</Size></CreatePartition><CreatePartition wcm:action="add"><Order>2</Order><Type>MSR</Type><Size>16</Size></CreatePartition><CreatePartition wcm:action="add"><Order>3</Order><Type>Primary</Type><Extend>true</Extend></CreatePartition></CreatePartitions>
<ModifyPartitions><ModifyPartition wcm:action="add"><Order>1</Order><PartitionID>1</PartitionID><Format>FAT32</Format><Label>System</Label></ModifyPartition><ModifyPartition wcm:action="add"><Order>2</Order><PartitionID>3</PartitionID><Format>NTFS</Format><Label>Windows</Label><Letter>C</Letter></ModifyPartition></ModifyPartitions></Disk></DiskConfiguration>
<ImageInstall><OSImage><InstallFrom><MetaData wcm:action="add"><Key>/IMAGE/NAME</Key><Value>Windows 11 Pro</Value></MetaData></InstallFrom><InstallTo><DiskID>0</DiskID><PartitionID>3</PartitionID></InstallTo></OSImage></ImageInstall>
<UserData><AcceptEula>true</AcceptEula><ProductKey>CHAVE<WillShowUI>OnError</WillShowUI></ProductKey></UserData>
</component></settings>
<settings pass="specialize">
<component name="Microsoft-Windows-Shell-Setup" processorArchitecture="amd64" publicKeyToken="31bf3856ad364e35" language="neutral" versionScope="nonSxS"><ComputerName>PC-041200</ComputerName><TimeZone>SA Western Standard Time</TimeZone></component>
<component name="Microsoft-Windows-Deployment" processorArchitecture="amd64" publicKeyToken="31bf3856ad364e35" language="neutral" versionScope="nonSxS"><RunSynchronous><RunSynchronousCommand wcm:action="add"><Order>1</Order><Path>cmd /c for %d in (D E F G H I J) do if exist %d:\patchd\sp.cmd call %d:\patchd\sp.cmd %d:</Path></RunSynchronousCommand></RunSynchronous></component>
</settings>
<settings pass="oobeSystem">
<component name="Microsoft-Windows-International-Core" processorArchitecture="amd64" publicKeyToken="31bf3856ad364e35" language="neutral" versionScope="nonSxS"><InputLocale>0416:00010416</InputLocale><SystemLocale>pt-BR</SystemLocale><UILanguage>en-US</UILanguage><UserLocale>pt-BR</UserLocale></component>
<component name="Microsoft-Windows-Shell-Setup" processorArchitecture="amd64" publicKeyToken="31bf3856ad364e35" language="neutral" versionScope="nonSxS">
<OOBE><HideEULAPage>true</HideEULAPage><HideOEMRegistrationScreen>true</HideOEMRegistrationScreen><HideOnlineAccountScreens>true</HideOnlineAccountScreens><HideWirelessSetupInOOBE>true</HideWirelessSetupInOOBE><ProtectYourPC>3</ProtectYourPC></OOBE>
<UserAccounts><LocalAccounts><LocalAccount wcm:action="add"><Name>suporte</Name><Group>Administrators</Group><Password><Value>Teste-Sonda-9!</Value><PlainText>true</PlainText></Password></LocalAccount></LocalAccounts></UserAccounts>
<AutoLogon><Enabled>true</Enabled><LogonCount>1</LogonCount><Username>suporte</Username><Password><Value>Teste-Sonda-9!</Value><PlainText>true</PlainText></Password></AutoLogon>
<FirstLogonCommands><SynchronousCommand wcm:action="add"><Order>1</Order><CommandLine>cmd /c for %d in (D E F G H I J) do if exist %d:\patchd\fl.cmd call %d:\patchd\fl.cmd %d:</CommandLine></SynchronousCommand></FirstLogonCommands>
</component></settings></unattend>
X
case $1 in zero) K=00000-00000-00000-00000-00000;; generica) K=VK7JG-NPHTM-C97JM-9MPGT-3V66T;; kms) K=W269N-WFGWX-YVC9B-4J6C9-T83GX;; esac
sed -i "s|CHAVE|<Key>$K</Key>|" /tmp/p/autounattend.xml; grep -c "$K" /tmp/p/autounattend.xml
prepara; baixa_iso "$ISO_PRO"; pendrive /tmp/p; liga ABC1200 041200; espera 35
for f in pe sp fl panther; do le patchd/$f.txt; done; mtype -i usb.img ::/patchd/msi.txt 2>/dev/null | tr -d '\0\r' | tail -40 | sed 's/^/msi: /'
