package winmedia

import (
	"archive/zip"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"
)

// Boot são os arquivos com que vocês montam a ISO, num Windows com o ADK da Microsoft (docs/provisionamento-iso.md). Uma ISO serve para todos os
// computadores, e não tem senha nem token: só o endereço do servidor e o certificado dele. O patchd não distribui o WinPE, que é da Microsoft.
type Boot struct {
	Server string // "https://patchd.exemplo.local:8443"
	CA     []byte // vazio: o certificado é de uma autoridade pública
	At     time.Time
}

// BootVersion é a versão do inicio.ps1. A ISO diz a dela, e o painel avisa quando ela ficou para trás.
const BootVersion = 1

// As rotas com que a ISO fala. O sinal da instalação é o do pen drive (provision.StagePath).
const (
	BootStartPath = "/api/v1/provision/boot/start"
	BootNextPath  = "/api/v1/provision/boot/next"
	BootFilePath  = "/api/v1/provision/boot/file/"
	BootPanelPath = "/painel/provisionamento/iso"
)

const startnet = `@echo off
rem O que o ambiente de instalacao da Microsoft (WinPE) roda ao ligar: a rede, e o programa do patchd.
wpeinit
wpeutil UpdateBootInfo >nul 2>&1
powershell -NoProfile -ExecutionPolicy RemoteSigned -File X:\patchd\inicio.ps1
`

// buildScript monta a ISO com as ferramentas da Microsoft. Não apaga nada: se a pasta de trabalho já existe, ele para e diz.
const buildScript = `@echo off
rem Monta a ISO de instalacao do patchd com o ADK da Microsoft.
rem Abra "Ambiente de Ferramentas de Implantacao e Imagens" (Deployment and Imaging Tools Environment) como administrador e rode este arquivo.
rem   monta-iso.cmd        a ISO comum
rem   monta-iso.cmd 2023   a ISO assinada com o certificado de 2023, para os computadores que ja nao aceitam o de 2011
setlocal
set AQUI=%~dp0
set PE=%SystemDrive%\patchd-iso
set EX=
if /i "%~1"=="2023" set EX=/bootex
if not defined WinPERoot goto semadk
if not exist "%WinPERoot%\amd64\WinPE_OCs\WinPE-PowerShell.cab" goto sempe
if exist "%PE%" goto jaexiste
if exist "%AQUI%patchd.iso" goto jatem
dism /English /Get-MountedImageInfo >nul 2>&1
if errorlevel 1 goto semadmin
call copype amd64 "%PE%"
if not exist "%PE%\media\sources\boot.wim" goto falhou
dism /English /Mount-Image /ImageFile:"%PE%\media\sources\boot.wim" /Index:1 /MountDir:"%PE%\mount"
if errorlevel 1 goto falhou
rem A ordem importa: cada um precisa do anterior.
for %%p in (WinPE-WMI WinPE-NetFX WinPE-Scripting WinPE-PowerShell) do (
  dism /English /Image:"%PE%\mount" /Add-Package /PackagePath:"%WinPERoot%\amd64\WinPE_OCs\%%p.cab" /PackagePath:"%WinPERoot%\amd64\WinPE_OCs\en-us\%%p_en-us.cab"
  if errorlevel 1 goto desfaz
)
dir /b /s "%AQUI%drivers\*.inf" >nul 2>&1
if errorlevel 1 goto semdriver
dism /English /Image:"%PE%\mount" /Add-Driver /Driver:"%AQUI%drivers" /Recurse
if errorlevel 1 goto desfaz
:semdriver
dism /English /Image:"%PE%\mount" /Set-ScratchSpace:512
if errorlevel 1 goto desfaz
md "%PE%\mount\patchd"
copy /y "%AQUI%patchd\*.*" "%PE%\mount\patchd\" >nul
if errorlevel 1 goto desfaz
move /y "%PE%\mount\patchd\startnet.cmd" "%PE%\mount\Windows\System32\startnet.cmd" >nul
if errorlevel 1 goto desfaz
dism /English /Unmount-Image /MountDir:"%PE%\mount" /Commit
if errorlevel 1 goto falhou
call MakeWinPEMedia /ISO "%PE%" "%AQUI%patchd.iso" %EX%
if not exist "%AQUI%patchd.iso" goto falhou
echo.
echo   Pronto: %AQUI%patchd.iso
echo   Para um pen drive, que sera APAGADO:  MakeWinPEMedia /UFD "%PE%" E: %EX%   (troque E: pela letra dele)
goto fim
:semadk
echo   Abra este arquivo pelo "Ambiente de Ferramentas de Implantacao e Imagens", que vem com o ADK da Microsoft.
goto erro
:sempe
echo   Falta o complemento do Windows PE do ADK. Instale-o, na mesma versao do ADK, e tente de novo.
goto erro
:semadmin
echo   Abra o ambiente como administrador.
goto erro
:jaexiste
echo   A pasta %PE% ja existe, de outra vez. Confira se nao precisa dela, apague-a e rode de novo.
goto erro
:jatem
echo   Ja existe um patchd.iso aqui. Mude o nome dele, ou apague-o, e rode de novo.
goto erro
:desfaz
dism /English /Unmount-Image /MountDir:"%PE%\mount" /Discard
:falhou
echo   A ISO nao foi montada. O motivo esta logo acima. Antes de tentar de novo, apague a pasta %PE%.
:erro
endlocal
exit /b 1
:fim
endlocal
exit /b 0
`

// bootScript é o que a ISO roda. Ele só traz do servidor dados: o que se faz com o disco está todo aqui, às claras.
const bootScript = `# patchd: instala este computador pela rede. Roda no ambiente de instalacao da Microsoft (WinPE), na ISO feita por voces.
# Fala so com o servidor escrito em servidor.json, e so apaga o disco que alguem confirmou no painel, para este computador.
$ErrorActionPreference = 'Stop'
$ProgressPreference = 'SilentlyContinue'
$Versao = 1
$Servidor = (Get-Content -Raw (Join-Path $PSScriptRoot 'servidor.json') | ConvertFrom-Json).servidor
$Trabalho = Join-Path ([IO.Path]::GetTempPath()) 'patchd-ficha'
$Partida = [guid]::NewGuid().ToString()
$Apagado = $false

function Diz($texto) { Write-Host ('  ' + $texto) }

function Titulo($texto) {
  Clear-Host
  Write-Host ''
  Diz ('patchd: ' + $texto)
  Write-Host ''
}

# O certificado do servidor, quando ele e da casa. Vale so ate desligar: o ambiente roda na memoria.
function Confia {
  # O PowerShell do ambiente pode vir sem o TLS 1.2 ligado. Zero: quem escolhe e o Windows, e ele ja o usa.
  if ([int][Net.ServicePointManager]::SecurityProtocol -ne 0) { [Net.ServicePointManager]::SecurityProtocol = [Net.ServicePointManager]::SecurityProtocol -bor [Net.SecurityProtocolType]::Tls12 }
  foreach ($arquivo in @(Get-ChildItem (Join-Path $PSScriptRoot '*.crt') -ErrorAction SilentlyContinue)) {
    $certificado = New-Object Security.Cryptography.X509Certificates.X509Certificate2 $arquivo.FullName
    $raizes = New-Object Security.Cryptography.X509Certificates.X509Store 'Root', 'LocalMachine'
    $raizes.Open('ReadWrite')
    $raizes.Add($certificado)
    $raizes.Close()
  }
}

function Chama($caminho, $corpo, $chave) {
  $cabecalho = @{}
  if ($chave) { $cabecalho['Authorization'] = 'Bearer ' + $chave }
  $dados = [Text.Encoding]::UTF8.GetBytes((ConvertTo-Json $corpo -Depth 6 -Compress))
  Invoke-RestMethod -Method Post -Uri ($Servidor + $caminho) -Headers $cabecalho -Body $dados -ContentType 'application/json; charset=utf-8' -TimeoutSec 30 -UseBasicParsing
}

# O numero da resposta do servidor; 0 quando ele nem respondeu.
function Resposta($erro) {
  if ($erro.Exception.Response) { return [int]$erro.Exception.Response.StatusCode }
  return 0
}

function Discos {
  foreach ($d in @(Get-CimInstance Win32_DiskDrive)) {
    if (-not $d.Size -or $d.InterfaceType -eq 'USB' -or ('' + $d.MediaType) -match 'removable|external') { continue }
    @{ numero = [int]$d.Index; id = ('' + $d.SerialNumber).Trim(); modelo = ('' + $d.Model).Trim(); bytes = [long]$d.Size; vazio = ([int]$d.Partitions -eq 0) }
  }
}

function Computador {
  $produto = Get-CimInstance Win32_ComputerSystemProduct | Select-Object -First 1
  $bios = Get-CimInstance Win32_BIOS | Select-Object -First 1
  $sistema = Get-CimInstance Win32_ComputerSystem | Select-Object -First 1
  $caixa = Get-CimInstance Win32_SystemEnclosure | Select-Object -First 1
  $modo = (Get-ItemProperty 'HKLM:\SYSTEM\CurrentControlSet\Control' -ErrorAction SilentlyContinue).PEFirmwareType
  @{ versao = $Versao; partida = $Partida; serie = '' + $produto.IdentifyingNumber; serie_bios = '' + $bios.SerialNumber; etiqueta = '' + $caixa.SMBIOSAssetTag
     fabricante = '' + $sistema.Manufacturer; modelo = '' + $sistema.Model; memoria = [long]$sistema.TotalPhysicalMemory; uefi = ($modo -eq 2); discos = @(Discos) }
}

# O sinal da instalacao, com o token da ficha. Devolve o que o servidor respondeu.
function Sinal($plano, $etapa, $mais) {
  $corpo = @{ etapa = $etapa; serie = $plano.serie; partida = $Partida }
  foreach ($k in $mais.Keys) { $corpo[$k] = $mais[$k] }
  ('' + (Invoke-RestMethod -Method Post -Uri $plano.sinal -Headers @{ Authorization = 'Bearer ' + $plano.token } -Body $corpo -TimeoutSec 30 -UseBasicParsing)).Trim()
}

function Roda($fazendo, $programa, $argumentos) {
  & $programa @argumentos | Out-Host
  if ($LASTEXITCODE -ne 0) { throw ('erro ' + $LASTEXITCODE + ' ao ' + $fazendo) }
}

function Instala($plano, $chave) {
  Titulo ($plano.nome + ', ficha ' + $plano.ficha)
  Diz ('Sequencia: ' + $plano.sequencia)

  # O disco e o mesmo que a pessoa viu no painel?
  $disco = @(Discos) | Where-Object { $_.numero -eq $plano.disco.numero }
  if (-not $disco -or $disco.id -ne $plano.disco.id -or $disco.modelo -ne $plano.disco.modelo -or $disco.bytes -ne $plano.disco.bytes) {
    throw 'os discos deste computador nao sao os que o painel mostrou'
  }

  # Tudo o que pode faltar e conferido antes de tocar no disco.
  Diz 'Abrindo a pasta de imagens...'
  $senha = New-Object Security.SecureString
  foreach ($letra in $plano.imagem.senha.ToCharArray()) { $senha.AppendChar($letra) }
  $conta = New-Object Management.Automation.PSCredential $plano.imagem.conta, $senha
  Remove-PSDrive -Name Z -Force -ErrorAction SilentlyContinue
  try { New-PSDrive -Name Z -PSProvider FileSystem -Root $plano.imagem.pasta -Credential $conta -Persist -Scope Global | Out-Null }
  catch { throw ('a pasta ' + $plano.imagem.pasta + ' nao abriu: ' + $_.Exception.Message) }
  $wim = 'Z:\' + $plano.imagem.arquivo
  if (-not (Test-Path -LiteralPath $wim)) { throw ('falta o arquivo ' + $plano.imagem.arquivo + ' na pasta de imagens') }
  Roda ('ler a imagem de numero ' + $plano.imagem.indice) 'dism.exe' @('/English', '/Get-ImageInfo', ('/ImageFile:' + $wim), ('/Index:' + $plano.imagem.indice))

  Diz 'Buscando os arquivos da ficha...'
  if (Test-Path $Trabalho) { Remove-Item -Recurse -Force $Trabalho }
  New-Item -ItemType Directory $Trabalho | Out-Null
  foreach ($a in $plano.arquivos) {
    $destino = Join-Path $Trabalho $a.nome
    Invoke-RestMethod -Uri ($Servidor + '/api/v1/provision/boot/file/' + $a.nome) -Headers @{ Authorization = 'Bearer ' + $chave } -OutFile $destino -TimeoutSec 300 -UseBasicParsing
    $tamanho = (Get-Item $destino).Length
    if ($tamanho -eq 0 -or ($a.tamanho -gt 0 -and $tamanho -ne $a.tamanho)) { throw ('o arquivo ' + $a.nome + ' nao chegou inteiro') }
  }

  # A permissao de apagar e gasta aqui, uma vez, para este disco. Sem um "pode", nada e tocado.
  $mais = @{ apaga = 'sim'; disco = $disco.id; modelo = $disco.modelo; tamanho = '' + $disco.bytes }
  if ($disco.vazio) { $mais['vazio'] = 'sim' }
  $resposta = Sinal $plano 'comecou' $mais
  if ($resposta -ne 'pode') { throw ('o servidor nao deixou apagar o disco (' + $resposta + ')') }

  Diz ('Preparando o disco ' + $disco.numero + ', ' + $disco.modelo + '...')
  $script:Apagado = $true
  $receita = Join-Path $Trabalho 'disco.txt'
  @("select disk $($disco.numero)", 'clean', 'convert gpt', 'create partition efi size=300', 'format quick fs=fat32 label=System', 'assign letter=S', 'create partition msr size=16',
    'create partition primary', 'shrink minimum=1024', 'format quick fs=ntfs label=Windows', 'assign letter=W', 'create partition primary', 'format quick fs=ntfs label=Recovery',
    'assign letter=R', 'set id=de94bba4-06d1-4d40-a16a-bfd50179d6ac', 'gpt attributes=0x8000000000000001') | Set-Content -Encoding ASCII $receita
  Roda 'preparar o disco' 'diskpart.exe' @('/s', $receita)

  Diz 'Copiando a imagem. Leva alguns minutos: nao desligue.'
  Roda 'copiar a imagem' 'dism.exe' @('/English', '/Apply-Image', ('/ImageFile:' + $wim), ('/Index:' + $plano.imagem.indice), '/ApplyDir:W:\')

  if ($plano.drivers) {
    $pasta = 'Z:\' + $plano.drivers
    if (Test-Path -LiteralPath $pasta) {
      Diz ('Pondo os drivers de ' + $plano.drivers + '...')
      Roda 'por os drivers do modelo' 'dism.exe' @('/English', '/Image:W:\', '/Add-Driver', ('/Driver:' + $pasta), '/Recurse')
    } else { Diz ('Sem drivers para este modelo na pasta: ' + $plano.drivers) }
  }

  Diz 'Gravando as respostas da ficha...'
  New-Item -ItemType Directory -Force 'W:\Windows\Panther' | Out-Null
  # Uma resposta que tenha vindo dentro da imagem valeria antes da desta ficha.
  Remove-Item 'W:\Windows\Panther\Unattend\*.xml' -Force -ErrorAction SilentlyContinue
  Copy-Item (Join-Path $Trabalho 'resposta.xml') 'W:\Windows\Panther\unattend.xml' -Force
  New-Item -ItemType Directory -Force 'W:\patchd' | Out-Null
  # O pacote tem o token deste computador: so o sistema e os administradores o leem.
  Roda 'proteger os arquivos da ficha' 'icacls.exe' @('W:\patchd', '/inheritance:r', '/grant:r', '*S-1-5-18:(OI)(CI)F', '*S-1-5-32-544:(OI)(CI)F')
  foreach ($a in $plano.arquivos) { if ($a.nome -ne 'resposta.xml') { Copy-Item (Join-Path $Trabalho $a.nome) 'W:\patchd\' -Force } }
  'imagem aplicada pela rede, ficha ' + $plano.ficha | Set-Content -Encoding ASCII 'W:\patchd\instalacao.txt'

  Diz 'Preparando a partida...'
  Roda 'preparar a partida' 'W:\Windows\System32\bcdboot.exe' @('W:\Windows', '/s', 'S:', '/f', 'UEFI')
  # O ambiente de recuperacao, quando a imagem o tem, vai para a particao dele. Sem ele, o Windows funciona do mesmo jeito.
  $re = 'W:\Windows\System32\Recovery\Winre.wim'
  if (Test-Path $re) {
    New-Item -ItemType Directory -Force 'R:\Recovery\WindowsRE' | Out-Null
    Copy-Item $re 'R:\Recovery\WindowsRE\' -Force
    & 'W:\Windows\System32\reagentc.exe' /Setreimage /Path 'R:\Recovery\WindowsRE' /Target 'W:\Windows' | Out-Null
  }
  try { Sinal $plano 'copiado' @{} | Out-Null } catch { Diz 'O servidor nao ouviu que terminou. A instalacao segue.' }
  Remove-Item -Recurse -Force $Trabalho

  Titulo ($plano.nome + ': o Windows esta no disco')
  Diz 'TIRE O PEN DRIVE. O computador reinicia sozinho em 20 segundos.'
  Start-Sleep -Seconds 20
  & wpeutil.exe reboot
}

function Atende {
  $eu = Computador
  $sessao = $null
  while (-not $sessao) {
    try { $sessao = Chama '/api/v1/provision/boot/start' $eu $null }
    catch {
      Titulo 'procurando o servidor'
      Diz ('Sem resposta de ' + $Servidor)
      Diz ('' + $_.Exception.Message)
      Write-Host ''
      Diz ('Confira o cabo de rede e a hora: este computador marca ' + (Get-Date -Format 'dd/MM/yyyy HH:mm') + '.')
      Diz 'Tento de novo em 10 segundos.'
      Start-Sleep -Seconds 10
    }
  }
  $antes = $null
  while ($true) {
    $r = $null
    try { $r = Chama '/api/v1/provision/boot/next' @{} $sessao.chave }
    catch { if ((Resposta $_) -in 401, 403, 404) { return } }
    if ($r -and $r.plano) {
      try { Instala $r.plano $sessao.chave; return }
      catch {
        $motivo = '' + $_.Exception.Message
        $etapa = 'parou'
        if ($Apagado) { $etapa = 'falhou' }
        try { Sinal $r.plano $etapa @{ motivo = $motivo } | Out-Null } catch { }
        Write-Host ''
        Diz ('A INSTALACAO PAROU: ' + $motivo)
        if ($Apagado) { Diz 'O DISCO JA FOI APAGADO. Repita a instalacao.' } else { Diz 'NADA FOI APAGADO.' }
        Read-Host '  Enter para pedir outro codigo' | Out-Null
        return
      }
    }
    $agora = 'espera'
    if ($r) { $agora = '' + $r.quem }
    if ($r -and $agora -ne $antes) {
      Titulo 'pronto para instalar este computador'
      Diz ('CODIGO:   ' + $sessao.codigo)
      Write-Host ''
      Diz 'Escreva este codigo no painel, em Provisionamento, ISO:'
      Diz ($Servidor + '/painel/provisionamento/iso')
      Write-Host ''
      Diz ($eu.fabricante + ' ' + $eu.modelo + ', serie ' + $eu.serie)
      if ($r.quem) { Diz ($r.quem + ' esta escolhendo o que instalar...') }
      $antes = $agora
    }
    Start-Sleep -Seconds 5
  }
}

Confia
while ($true) {
  $Apagado = $false
  $Partida = [guid]::NewGuid().ToString()
  Atende
}
`

const bootReadme = `ISO DE INSTALAÇÃO DO PATCHD

Uma ISO só, para todos os computadores. Ela não tem o Windows, nem senha, nem token: só o endereço do servidor.

O que é preciso, num Windows de vocês:
1. O ADK da Microsoft e o complemento do Windows PE, da mesma versão (procure "Download and install the Windows ADK" no site da Microsoft).
2. Esta pasta, extraída num caminho curto e sem acento, como C:\iso.
3. Se a placa de rede ou o disco de algum modelo não aparecer: extraia o driver dele (os arquivos .inf) dentro da pasta drivers.
   É o driver do Windows PE, de 64 bits, do site do fabricante.

Como montar:
1. No menu Iniciar, abra como administrador o "Ambiente de Ferramentas de Implantação e Imagens" (Deployment and Imaging Tools Environment).
2. Rode C:\iso\monta-iso.cmd. No fim, a ISO está em C:\iso\patchd.iso.
   Se um computador com o Secure Boot recusar a ISO, monte outra com: monta-iso.cmd 2023
3. Ponha-a num pen drive ou use-a direto numa máquina virtual.

Quando refazer: se mudar o endereço ou o certificado do servidor, ou se faltar um driver.

Antes de distribuir, passe a ISO no antivírus de vocês e instale um computador de teste.
`

func (b Boot) files() ([]file, error) {
	if !strings.HasPrefix(b.Server, "https://") {
		return nil, errors.New("a ISO só fala com o servidor por https: defina o endereço público dele")
	}
	conf, err := json.Marshal(map[string]string{"servidor": strings.TrimRight(b.Server, "/")})
	if err != nil {
		return nil, err
	}
	files := []file{{"LEIA-ME.txt", []byte("\ufeff" + fill(bootReadme))}, {"monta-iso.cmd", []byte(fill(buildScript))}, {"patchd/startnet.cmd", []byte(fill(startnet))},
		{"patchd/inicio.ps1", []byte(fill(bootScript))}, {"patchd/servidor.json", conf}, {"drivers/ponha-aqui-os-drivers.txt", []byte("Os drivers do Windows PE (.inf), se algum modelo precisar.\r\n")}}
	n := 0
	for rest := b.CA; ; n++ { // um por arquivo: o Windows só lê o primeiro certificado de cada um
		var block *pem.Block
		if block, rest = pem.Decode(rest); block == nil {
			break
		}
		files = append(files, file{fmt.Sprintf("patchd/ca-%d.crt", n+1), pem.EncodeToMemory(&pem.Block{Type: block.Type, Bytes: block.Bytes})})
	}
	if n == 0 && len(b.CA) > 0 {
		return nil, errors.New("o certificado do servidor não se lê")
	}
	return files, nil
}

// Write escreve os arquivos da ISO, um .zip.
func (b Boot) Write(w io.Writer) error {
	files, err := b.files()
	if err != nil {
		return err
	}
	z := zip.NewWriter(w)
	if err := writeFiles(z, "", files, b.At); err != nil {
		return err
	}
	return z.Close()
}
