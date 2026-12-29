package winmedia

// A imagem da casa (docs/provisionamento.md, "A imagem de vocês"). O instalador que o Windows 11 traz desde a versão 24H2 desiste de uma imagem capturada, depois
// de copiá-la, com um "a instalação falhou": ela traz o Panther\unattend-original.xml, e ele não aceita que o arquivo já exista (0x80070050 no setuperr.log). O
// caminho que a Microsoft documenta para ela é outro: particionar, aplicar com o DISM e preparar a partida (learn.microsoft.com, "Capture and apply a Windows
// image using a single WIM file"). É o que o aplica.cmd faz, com os programas que já estão na mídia dela. O instalador só abre a conferência, e não chega a
// escolher nada.

// followSetup: a conferência passou, e quem segue é o instalador.
const followSetup = `if %errorlevel%==77 exit /b 0
`

// applyOwn: a conferência passou, e quem segue é o aplica.cmd. 77: o disco 0, que a ficha manda apagar; de 100 em diante, o que a pessoa escolheu.
// O resultado é guardado antes de tudo: num .cmd, até o "set DISCO=" muda o errorlevel.
const applyOwn = `set CONFERE=%errorlevel%
set DISCO=
if %CONFERE%==77 set DISCO=0
if %CONFERE% GEQ 100 if %CONFERE% LSS 164 set /a DISCO=%CONFERE%-100
if defined DISCO call %1\patchd\aplica.cmd %1 %DISCO%
`

// applyScript põe a imagem no disco. Enquanto ele não apaga nada, um erro diz isso; depois, diz que o disco já foi apagado. Não volta: ou reinicia, ou para.
const applyScript = `@echo off
rem Poe a imagem da casa no {{NOME}}, da ficha {{FICHA}}, com o DISM e o diskpart que vem na midia da Microsoft.
rem %1: a pasta da ficha. %2: o numero do disco, ja conferido.
set IMG=
set PARTES=
for %%d in (%~d1 C: D: E: F: G: H: I: J: K:) do if not defined IMG call :procura %%d
if not defined IMG goto semimagem
dism /English /Get-ImageInfo /ImageFile:%IMG% /Index:{{INDICE}} >nul || goto semindice
cls
echo.
echo   Pondo a imagem no {{NOME}}. Leva alguns minutos, e o computador reinicia sozinho.
echo   Nao desligue e nao tire o pen drive.
echo.
set RECEITA=%SystemDrive%\patchd-disco.txt
> %RECEITA% echo select disk %2
>> %RECEITA% echo clean
>> %RECEITA% echo convert gpt
>> %RECEITA% echo create partition efi size=300
>> %RECEITA% echo format quick fs=fat32 label=System
>> %RECEITA% echo assign letter=S
>> %RECEITA% echo create partition msr size=16
>> %RECEITA% echo create partition primary
>> %RECEITA% echo shrink minimum=1024
>> %RECEITA% echo format quick fs=ntfs label=Windows
>> %RECEITA% echo assign letter=W
>> %RECEITA% echo create partition primary
>> %RECEITA% echo format quick fs=ntfs label=Recovery
>> %RECEITA% echo assign letter=R
>> %RECEITA% echo set id=de94bba4-06d1-4d40-a16a-bfd50179d6ac
>> %RECEITA% echo gpt attributes=0x8000000000000001
set ONDE=preparar o disco
rem O que ele escreve so interessa se falhar: na tela, empurraria o aviso para fora.
diskpart /s %RECEITA% > %RECEITA%.log 2>&1 || (type %RECEITA%.log & goto falhou)
set ONDE=copiar a imagem
dism /English /Apply-Image /ImageFile:%IMG% %PARTES% /Index:{{INDICE}} /ApplyDir:W:\ || goto falhou
set ONDE=gravar as respostas da ficha
md W:\Windows\Panther 2>nul
rem Uma resposta que tenha vindo dentro da imagem valeria antes da desta ficha.
del /f /q W:\Windows\Panther\Unattend\*.xml 2>nul
copy /y %1\patchd\resposta.xml W:\Windows\Panther\unattend.xml >nul || goto falhou
set ONDE=preparar a partida
W:\Windows\System32\bcdboot.exe W:\Windows /s S: /f UEFI || goto falhou
rem O ambiente de recuperacao, quando a imagem o tem, vai para a particao dele. Sem ele, o Windows funciona do mesmo jeito.
if exist W:\Windows\System32\Recovery\Winre.wim (
  md R:\Recovery\WindowsRE
  xcopy /h /y /q W:\Windows\System32\Recovery\Winre.wim R:\Recovery\WindowsRE\ >nul
  W:\Windows\System32\reagentc.exe /Setreimage /Path R:\Recovery\WindowsRE /Target W:\Windows >nul
)
echo %date% %time% a imagem da casa esta no disco %2 >> %1\patchd\instalacao.txt
wpeutil reboot
goto fica

:procura
if exist %1\sources\install.wim set IMG=%1\sources\install.wim
if exist %1\sources\install.swm set IMG=%1\sources\install.swm& set PARTES=/SWMFile:%1\sources\install*.swm
exit /b 0

:semimagem
cls
echo.
echo   A INSTALACAO PAROU. NADA FOI APAGADO.
echo.
echo   Falta a imagem de voces na pasta sources do pen drive: install.wim, ou install.swm se foi dividida.
echo   O install.esd que vem da Microsoft nao serve: esta ficha e para a imagem da casa.
goto fica

:semindice
cls
echo.
echo   A INSTALACAO PAROU. NADA FOI APAGADO.
echo.
echo   O arquivo %IMG% nao abre, ou nao tem a imagem de numero {{INDICE}}. Confira o numero no cadastro da imagem.
goto fica

:falhou
copy /y %SystemDrive%\windows\Logs\DISM\dism.log %1\patchd\dism.log >nul 2>&1
echo %date% %time% falhou ao %ONDE% >> %1\patchd\instalacao.txt
echo.
echo   A INSTALACAO PAROU AO %ONDE%. O DISCO JA FOI APAGADO.
echo.
echo   O motivo esta logo acima, e em patchd\dism.log no pen drive. Desligue e ligue de novo pelo pen drive para repetir.
:fica
echo.
pause >nul
goto fica
`

// chooseDisk, no confere.vbs: a pessoa escolhe o disco pelo número, vendo o modelo e o tamanho, e confirma. Devolve 100 mais o número.
const chooseDisk = `' A imagem da casa ocupa o disco inteiro. Quem escolhe qual e a pessoa.
Dim quais, unico, resposta, nomes
If bios Then Para "Este computador ligou no modo antigo (BIOS ou Legacy), e a imagem só entra em UEFI." & vbCrLf & "Na configuração da placa, mude para UEFI e desligue o CSM; ou ligue de novo escolhendo a linha do pen drive que diz UEFI."
Set nomes = CreateObject("Scripting.Dictionary")
quais = ""
unico = ""
For vez = 1 To 5
  For Each disco In wmi.ExecQuery("SELECT Index, InterfaceType, MediaType, Size, Model FROM Win32_DiskDrive")
    If "" & disco.InterfaceType <> "USB" And InStr(1, "" & disco.MediaType, "removable", 1) = 0 And InStr(1, "" & disco.MediaType, "external", 1) = 0 And "" & disco.Size <> "" Then
      nomes("" & disco.Index) = disco.Model & ", " & Int(CDbl(disco.Size) / 1000000000) & " GB"
      quais = quais & vbCrLf & "   " & disco.Index & "   " & nomes("" & disco.Index)
      unico = "" & disco.Index
    End If
  Next
  If nomes.Count > 0 Then Exit For
  WScript.Sleep 3000
Next
If nomes.Count = 0 Then Para "O instalador não enxerga nenhum disco interno neste computador. Quase sempre falta o driver do controlador do disco." & vbCrLf & vbCrLf & "Na configuração da placa, procure VMD, RST ou RAID e mude para AHCI (ou NVMe)."
If nomes.Count > 1 Then unico = ""
Do
  resposta = InputBox("Em qual disco vai o Windows? O disco escolhido é APAGADO INTEIRO." & vbCrLf & quais & vbCrLf & vbCrLf & "Escreva o número:", "patchd: ficha {{FICHA}}", unico)
  If IsEmpty(resposta) Then Para "Ninguém escolheu o disco."
  resposta = Trim(resposta)
  If nomes.Exists(resposta) Then
    If MsgBox("Apagar TUDO do disco " & resposta & "?" & vbCrLf & vbCrLf & nomes(resposta), vbYesNo + vbExclamation + vbDefaultButton2 + vbSystemModal, "patchd: ficha {{FICHA}}") = vbYes Then WScript.Quit 100 + CInt(resposta)
  End If
Loop
`

// onlyDisk e onlyDiskVBS: a ficha sem o número de série não tem o que conferir; falta só o disco.
const (
	onlyDisk = `@echo off
rem A ficha {{FICHA}} nao tem o numero de serie: nao ha o que conferir, so o disco a escolher.
set MOTIVO=
{{ARQUIVOS}}set MODO=
wpeutil UpdateBootInfo >nul 2>&1
reg query HKLM\SYSTEM\CurrentControlSet\Control /v PEFirmwareType 2>nul | find "0x1" >nul && set MODO=bios
cscript //nologo %1\patchd\confere.vbs %MODO%
{{SEGUE}}:parou
cls
echo.
echo   A INSTALACAO PAROU. NADA FOI APAGADO.
echo.
if defined MOTIVO echo   %MOTIVO%
:fica
pause >nul
goto fica
`
	onlyDiskVBS = `Option Explicit
Dim wmi, bios, item, disco, vez
Set wmi = GetObject("winmgmts:\\.\root\cimv2")
bios = False
For Each item In WScript.Arguments
  If item = "bios" Then bios = True
Next

Sub Para(motivo)
  Do
    MsgBox motivo & vbCrLf & vbCrLf & "Nada foi apagado. Desligue o computador, tire o pen drive e confira a ficha {{FICHA}}.", vbCritical + vbSystemModal, "patchd: a instalação parou"
  Loop
End Sub

{{DISCO}}WScript.Quit 1
`
)
