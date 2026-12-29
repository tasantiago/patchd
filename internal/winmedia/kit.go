package winmedia

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"
	"unicode/utf16"
)

// Kit são os arquivos que se copiam para a raiz do pen drive oficial de instalação do Windows.
type Kit struct {
	Answer Answer
	Order  int64
	Tombo  string
	Serial string // vazio: o pen drive não confere o computador
	Image  string
	Source string // onde está a ISO, para as instruções
	SHA256 string
	Own    bool   // a imagem é a da casa: um .wim no lugar do da Microsoft
	Expiry string // até quando a autorização vale, por extenso
	// Until é o mesmo prazo, na hora local: a conferência o compara com o relógio do computador. Zero: sem prazo.
	Until time.Time
	Agent []byte // o .msi, com o token da ficha
	// Disks: os modelos dos discos que o parque conhecia no computador. Para apagar sem perguntar um que não está aqui, a conferência pergunta. Vazio: não se conhece.
	Disks []string
	At    time.Time
	// Join é o arquivo do djoin deste computador, e Domain, o domínio em que ele entra. Vazios: o domínio fica por conta do técnico.
	Join   []byte
	Domain string
	// O sinal que o pen drive dá ao servidor quando o sistema já está no disco: o endereço (vazio: nenhum), o token da ficha e a CA do servidor.
	Signal, Token string
	CA            []byte
}

const (
	folder = "patchd"
	// letters: as letras em que o pen drive pode aparecer. No instalador, a X: é a memória; no Windows recém-posto, a C: é o disco.
	letters = "D E F G H I J K L M N O P Q R S T U V W Y Z C"
)

// onStick acha o pen drive pela pasta e roda o arquivo dele, com a letra como argumento.
func onStick(file string) string {
	return fmt.Sprintf(`cmd /q /c for %%d in (%s) do if exist %%d:\%s\%s call %%d:\%s\%s %%d:`, letters, folder, file, folder, file)
}

// checkOnStick é como o onStick, para a conferência: se o arquivo sumiu, a instalação para em vez de seguir sem conferir.
func checkOnStick(file string) string {
	return fmt.Sprintf(`cmd /q /c (for %%d in (%s) do if exist %%d:\%s\%s (call %%d:\%s\%s %%d:&exit))&echo Falta o %s. Nada foi apagado.&for /l %%i in (0,0,1) do pause>nul`,
		letters, folder, file, folder, file, file)
}

// checkScript roda a conferência e só deixa o instalador seguir se ela disser, com um número próprio, que está tudo certo. Sem o cscript, sem o arquivo ou com
// um erro nele, a instalação para: na dúvida, ninguém toca no disco.
const checkScript = `@echo off
rem Confere se este e o computador da ficha {{FICHA}}, antes de tocar no disco.
{{ARQUIVOS}}rem Como o computador ligou: 0x1 e o modo antigo (BIOS), 0x2 e UEFI.
set MODO=
wpeutil UpdateBootInfo >nul 2>&1
reg query HKLM\SYSTEM\CurrentControlSet\Control /v PEFirmwareType 2>nul | find "0x1" >nul && set MODO=bios
rem O registro que o passo do agente escreve: este pen drive ja instalou este computador uma vez.
set FEITO=
set MOTIVO=a conferencia do computador nao deu certo.
if exist %1\patchd\inicio.txt set FEITO=inicio
if exist %1\patchd\instalacao.txt set FEITO=feito
cscript //nologo %1\patchd\confere.vbs %MODO% %FEITO%
{{MARCA}}{{SEGUE}}:parou
cls
echo.
echo   A INSTALACAO PAROU. NADA FOI APAGADO.
echo.
echo   Este pen drive e do {{NOME}}, da ficha {{FICHA}}: %MOTIVO%
echo   Desligue, tire o pen drive e confira a ficha.
echo.
:fica
pause >nul
goto fica
`

// wholeStep confere o tamanho de cada arquivo antes de tudo: a cópia pela metade para aqui, com o disco como estava. O instalador do Windows não traz com que
// conferir o conteúdo. O arquivo do domínio fica de fora, porque sai do pen drive depois de usado.
func wholeStep(files []file) string {
	var b strings.Builder
	b.WriteString("rem Confere se os arquivos deste pacote chegaram inteiros ao pen drive.\nset RUIM=\n")
	for _, f := range files {
		if f.name != folder+"/dominio.txt" {
			name := strings.ReplaceAll(f.name, "/", `\`)
			fmt.Fprintf(&b, "for %%%%f in (%%1\\%s) do if not \"%%%%~zf\"==\"%d\" set RUIM=%s\n", name, len(f.data), name)
		}
	}
	b.WriteString("if defined RUIM set MOTIVO=o arquivo %RUIM% falta, ou nao esta inteiro. Copie os arquivos de novo.\nif defined RUIM goto parou\n")
	return b.String()
}

// markStep escreve no pen drive, antes de o disco ser tocado, que ele vai ser apagado sem perguntar. Se a energia cair no meio, a partida seguinte encontra o
// registro, e quem decide é uma pessoa. Sem conseguir escrever, ele não apaga. O 77 da conferência é posto de volta: o instalador só segue com ele.
const markStep = `if not %errorlevel%==77 goto decide
echo %date% %time% vai apagar o disco do {{NOME}}, ficha {{FICHA}} >> %1\patchd\inicio.txt
if exist %1\patchd\inicio.txt (cmd /c exit 77) else (set MOTIVO=ele esta protegido contra gravacao, e assim nao apaga o disco sozinho.& cmd /c exit 1)
:decide
`

// checkVBS é a conferência: o número de série, o prazo da autorização pelo relógio do computador (o instalador ainda não tem rede para perguntar) e, para apagar
// sem perguntar, o computador ligado em UEFI e um disco interno só, que seja o primeiro. O aviso fica por cima da janela do instalador.
const checkVBS = `' Confere se este e o computador da ficha, antes de tocar no disco. Termina com 77 quando esta tudo certo.
Option Explicit
Dim certa, wmi, item, serie, confere, disco, internos, primeiro, qual, tamanho, cheio, conhecido, limite, vez, bios, feito, inicio
certa = "{{SERIE}}"
Set wmi = GetObject("winmgmts:\\.\root\cimv2")
bios = False
feito = False
inicio = False
For Each item In WScript.Arguments
  If item = "bios" Then bios = True
  If item = "feito" Then feito = True
  If item = "inicio" Then inicio = True
Next

Sub Para(motivo)
  Do
    MsgBox motivo & vbCrLf & vbCrLf & "Nada foi apagado. Desligue o computador, tire o pen drive e confira a ficha {{FICHA}}.", vbCritical + vbSystemModal, "patchd: a instalação parou"
  Loop
End Sub

Sub Compara(valor)
  valor = UCase(Trim(Replace("" & valor, vbTab, " ")))
  Do While InStr(valor, "  ") > 0
    valor = Replace(valor, "  ", " ")
  Loop
  If valor = certa Then confere = True
  If serie = "" Then serie = valor
End Sub

Function Letras(valor)
  Dim i, c
  Letras = ""
  valor = UCase("" & valor)
  For i = 1 To Len(valor)
    c = Mid(valor, i, 1)
    If (c >= "0" And c <= "9") Or (c >= "A" And c <= "Z") Then Letras = Letras & c
  Next
  If Left(Letras, 4) = "NVME" Then Letras = Mid(Letras, 5)
End Function

' Cada sistema corta o nome do disco num lugar. Nome curto demais nao prova que e outro.
Function Parecidos(um, outro)
  Dim a, b
  a = Letras(um)
  b = Letras(outro)
  Parecidos = Len(a) < 4 Or Len(b) < 4
  If Not Parecidos Then Parecidos = InStr(a, b) > 0 Or InStr(b, a) > 0
End Function

' A serie que o agente informa, e a que o fabricante chama de serie do BIOS: em geral sao a mesma.
serie = ""
confere = False
For Each item In wmi.ExecQuery("SELECT IdentifyingNumber FROM Win32_ComputerSystemProduct")
  Compara item.IdentifyingNumber
Next
For Each item In wmi.ExecQuery("SELECT SerialNumber FROM Win32_BIOS")
  Compara item.SerialNumber
Next
If Not confere Then
  If serie = "" Then serie = "nenhuma, o fabricante não gravou"
  Para "Este não é o computador da ficha {{FICHA}}." & vbCrLf & vbCrLf & "A ficha é do {{NOME}}, de série " & certa & "." & vbCrLf & "A série deste computador é: " & serie
End If

' Um relogio parado no passado nao conta; um dia de folga, pelo fuso e pelo acerto.
limite = {{LIMITE}}
If Now() > limite + 1 Then Para "A autorização para formatar o {{NOME}} venceu em " & FormatDateTime(limite, 2) & ", e o relógio deste computador marca " & FormatDateTime(Now(), 2) & "." & vbCrLf & "Se ele está certo, peça outra na ficha e baixe os arquivos de novo; se não, acerte a data na BIOS."

' O computador que da a partida pelo pen drive primeiro volta para ca no meio da instalacao: sem perguntar, ela recomecaria do zero.
If feito Then
  If MsgBox("Este pen drive já instalou o Windows neste computador. Instalar de novo?" & vbCrLf & vbCrLf & "Se ele só reiniciou e voltou para cá, responda Não.", vbYesNo + vbQuestion + vbDefaultButton2 + vbSystemModal, "patchd: ficha {{FICHA}}") <> vbYes Then Para "A instalação não foi refeita."
End If

' O registro de que ele ia apagar, sem o de que terminou: faltou energia, ou o computador reiniciou e voltou para o pen drive.
If inicio Then
  If MsgBox("Este pen drive já começou a apagar este computador uma vez, e a instalação não chegou ao fim. Apagar e instalar de novo?" & vbCrLf & vbCrLf & "Se ele só reiniciou e voltou para cá, responda Não, tire o pen drive e ligue de novo.", vbYesNo + vbQuestion + vbDefaultButton2 + vbSystemModal, "patchd: ficha {{FICHA}}") <> vbYes Then Para "A instalação não foi refeita."
End If

If {{APAGA}} Then
  ' As particoes da resposta sao as do UEFI. No modo antigo, o Windows 11 so diz que falta o Secure Boot; aqui se diz o que fazer.
  If bios Then Para "Este computador ligou no modo antigo (BIOS ou Legacy), e o pen drive só apaga sem perguntar em UEFI." & vbCrLf & "Na configuração da placa, mude para UEFI e desligue o CSM; ou ligue de novo escolhendo a linha do pen drive que diz UEFI."
  ' Quem carrega o driver que esta no pen drive e o instalador da Microsoft: carrega-lo aqui tambem faz o instalador falhar com 0x80070103.
  For vez = 1 To 5
    internos = 0
    primeiro = False
    For Each disco In wmi.ExecQuery("SELECT Index, InterfaceType, MediaType, Size, Model, Partitions FROM Win32_DiskDrive")
      If "" & disco.InterfaceType <> "USB" And InStr(1, "" & disco.MediaType, "removable", 1) = 0 And InStr(1, "" & disco.MediaType, "external", 1) = 0 And "" & disco.Size <> "" Then
        internos = internos + 1
        If disco.Index = 0 Then primeiro = True
        qual = "" & disco.Model
        cheio = "" & disco.Partitions <> "0"
        tamanho = Int(CDbl(disco.Size) / 1000000000)
      End If
    Next
    If internos > 0 Then Exit For
    WScript.Sleep 3000
  Next
  If internos = 0 Then Para "O instalador não enxerga nenhum disco interno neste computador. Quase sempre falta o driver do controlador do disco." & vbCrLf & vbCrLf & "Na configuração da placa, procure VMD, RST ou RAID e mude para AHCI (ou NVMe)." & vbCrLf & vbCrLf & "Ou baixe os arquivos de novo, com o disco escolhido na tela, e ponha a pasta do driver do fabricante, extraída, dentro de uma pasta chamada $WinPEDriver$ na raiz do pen drive."
  If internos > 1 Then Para "Este computador tem " & internos & " discos internos, e o pen drive só apaga sem perguntar quando há um só." & vbCrLf & "Baixe os arquivos de novo, com o disco escolhido na tela."
  ' O disco que so aparece com o driver do pen drive e numerado depois dele: o numero 0, que a resposta apaga, seria o proprio pen drive.
  If Not primeiro Then Para "O disco interno deste computador só aparece com o driver que está no pen drive, e o Windows o numera depois do próprio pen drive. Por segurança, ele não é apagado sem perguntar." & vbCrLf & "Baixe os arquivos de novo, com o disco escolhido na tela."
  ' O disco e um dos que o patchd conhecia neste computador? Vazio, nao ha o que perder.
  conhecido = Not cheio
  For Each item In Array({{MODELOS}})
    If Parecidos(item, qual) Then conhecido = True
  Next
  If Not conhecido Then
    If MsgBox("O disco deste computador não é o que o patchd conhecia nele. Apagar mesmo assim?" & vbCrLf & vbCrLf & "Este é: " & qual & ", " & tamanho & " GB" & vbCrLf & "O conhecido: {{CONHECIDO}}" & vbCrLf & vbCrLf & "Se ninguém trocou o disco, responda Não e confira se é o computador da ficha {{FICHA}}.", vbYesNo + vbQuestion + vbDefaultButton2 + vbSystemModal, "patchd: ficha {{FICHA}}") <> vbYes Then Para "O disco não foi apagado."
  End If
End If
{{DISCO}}WScript.Quit 77
`

// setupScript roda no meio da instalação, com o sistema já no disco: ali o Windows Installer ainda não funciona. Ele guarda o pacote no lugar em que o Windows
// procura o que rodar no fim (%WINDIR%\Setup\Scripts\SetupComplete.cmd, documentado pela Microsoft), e soma a chamada ao que a imagem já tiver lá.
const setupScript = `@echo off
rem Guarda o agente do patchd para o fim da instalacao. O registro sai ao lado, em instalacao.txt.
set D=%WINDIR%\Setup\Scripts
rem A imagem da casa pode ter vindo com o agente ja registrado. Aquela identidade e de outro computador: sai, e este ganha a dele.
set ANTES=%ProgramData%\patchd
set VEIO=
for %%f in (credential.json chave-cifragem.key offline-enrollment.json) do if exist "%ANTES%\%%f" set VEIO=1
if defined VEIO (
  sc stop patchd-agent >nul 2>&1
  for %%f in (credential.json chave-cifragem.key offline-enrollment.json) do del /f /q "%ANTES%\%%f" 2>nul
  echo %date% %time% a imagem tinha o agente de outro computador: a identidade dele saiu >> %1\patchd\instalacao.txt
)
if exist %1\patchd\sinal.txt curl.exe -K %1\patchd\sinal.txt{{CA}} >nul 2>&1
md "%D%" 2>nul
copy /y %1\patchd\{{MSI}} "%D%\" >nul
rem O pacote tem o token deste computador: so o sistema e os administradores o leem.
icacls "%D%\{{MSI}}" /inheritance:r /grant:r *S-1-5-18:F *S-1-5-32-544:F >nul
copy /y %1\patchd\no-fim.cmd "%D%\patchd.cmd" >nul
echo.>> "%D%\SetupComplete.cmd"
echo if exist "%%~dp0patchd.cmd" call "%%~dp0patchd.cmd">> "%D%\SetupComplete.cmd"
echo %date% %time% agente guardado para o fim da instalacao >> %1\patchd\instalacao.txt
{{DOMINIO}}{{FIM}}`

// joinStep põe o computador no domínio com o arquivo do djoin, que sai do pen drive depois de usado: refazer a instalação pede outro.
const joinStep = `rem Entra no dominio {{NOMEDOMINIO}} com o arquivo que o djoin gravou para este computador. Vale na proxima partida.
if not exist %1\patchd\dominio.txt exit /b 0
djoin.exe /requestodj /loadfile %1\patchd\dominio.txt /windowspath %WINDIR% /localos >nul
if %errorlevel%==0 (del /f /q %1\patchd\dominio.txt & echo %date% %time% no dominio {{NOMEDOMINIO}} >> %1\patchd\instalacao.txt) else echo %date% %time% o dominio recusou o arquivo, erro %errorlevel% >> %1\patchd\instalacao.txt
`

// rotateStep troca a senha da conta do computador no domínio: a que veio no arquivo do djoin perde o valor. Sem o controlador por perto, o Windows a troca
// sozinho, em até 30 dias.
const rotateStep = `rem O computador troca a senha dele no dominio: a que veio no pen drive deixa de valer.
nltest.exe /sc_change_pwd:{{NOMEDOMINIO}} >nul 2>&1
`

// lastScript instala o agente no fim, e some. O Windows com a chave do fabricante ignora o SetupComplete.cmd: por isso a primeira entrada também o chama.
const lastScript = `@echo off
rem Instala o agente do patchd, uma vez, no fim da instalacao do Windows ou na primeira entrada.
rem O instalador do Windows guarda uma copia das respostas com a senha da conta local as claras.
del /f /q "%WINDIR%\Panther\unattend-original.xml" 2>nul
{{DOMINIO}}if not exist "%~dp0{{MSI}}" exit /b 0
msiexec /i "%~dp0{{MSI}}" /qn /norestart
if not %errorlevel%==0 if not %errorlevel%==3010 exit /b 0
del /q "%~dp0{{MSI}}"
(goto) 2>nul & del /q "%~f0"
`

// firstLogon é o que a primeira entrada roda.
const firstLogon = `cmd /c if exist "%WINDIR%\Setup\Scripts\patchd.cmd" call "%WINDIR%\Setup\Scripts\patchd.cmd"`

// signalConfig é o que o curl do Windows lê: o sinal de que o sistema já está no disco. Sem rede, ele desiste, e a instalação segue.
const signalConfig = `url = "{{SINAL}}"
header = "Authorization: Bearer {{TOKEN}}"
data = "etapa=copiado"
silent
ssl-no-revoke
connect-timeout = 5
max-time = 15
`

func fill(s string, pairs ...string) string {
	return strings.ReplaceAll(strings.NewReplacer(pairs...).Replace(s), "\n", "\r\n")
}

// safeInCmd: o que vai para dentro de um .cmd não pode ter o que o cmd interpreta.
func safeInCmd(s string) bool {
	return !strings.ContainsAny(s, "%\"&|<>^!()=\r\n") && strings.IndexFunc(s, func(r rune) bool { return r < ' ' || r > '~' }) < 0
}

// splitMB: o tamanho de cada parte do .wim dividido. O pen drive que liga em UEFI é FAT32, e um arquivo dele não passa de 4 GB.
const splitMB = 3800

// mediaSteps: como fazer o pen drive, antes de pôr os arquivos deste pacote nele.
func (k Kit) mediaSteps(p func(string, ...any)) {
	what := "da ISO"
	if k.Own {
		what = "do .wim"
		p("1. Faça o pen drive de instalação do Windows com a ferramenta da Microsoft (Media Creation Tool), e troque a imagem dele pela de vocês:")
	} else {
		p("1. Faça o pen drive de instalação do Windows com a ferramenta da Microsoft (Media Creation Tool) ou com a ISO:")
	}
	p("   %s", k.Image)
	if k.Source != "" {
		p("   Onde está: %s", k.Source)
	}
	if k.SHA256 != "" {
		p("   SHA-256 %s: %s", what, k.SHA256)
	}
	if k.Own {
		p("   a) Na pasta sources do pen drive, apague o install.esd ou o install.wim que veio da Microsoft.")
		p("   b) Copie o de vocês para lá, com o nome install.wim. Se ele passa de 4 GB, não cabe inteiro: num Prompt de administrador, divida-o com")
		p(`      dism /Split-Image /ImageFile:C:\imagens\install.wim /SWMFile:E:\sources\install.swm /FileSize:%d`, splitMB)
		p("      trocando C:\\imagens pela pasta em que ele está, e E: pela letra do pen drive. O instalador acha as partes sozinho.")
		p("   O pen drive fica pronto para os próximos: da outra vez, basta o passo 2.")
	}
}

func (k Kit) readme() string {
	var b strings.Builder
	p := func(format string, args ...any) { fmt.Fprintf(&b, format+"\n", args...) }
	p("PEN DRIVE DE INSTALAÇÃO: %s (ficha nº %d)", k.Answer.Computer, k.Order)
	p("")
	p("Este pacote NÃO tem o Windows dentro. Ele responde às perguntas do instalador e põe o agente do patchd.")
	p("")
	k.mediaSteps(p)
	p("2. Copie para a RAIZ dele o arquivo autounattend.xml e a pasta patchd, que estão neste pacote.")
	p("3. Confira o equipamento: tombo %s, série %s.", or(k.Tombo, "não informado"), or(k.Serial, "não informada"))
	p("4. Ligue o computador pelo pen drive.")
	if k.Serial != "" {
		p("   Se não for o computador da ficha, o instalador para antes de tocar no disco e avisa.")
	}
	switch {
	case k.Answer.WipeDisk0:
		p("   ATENÇÃO: o disco interno é APAGADO INTEIRO, sem perguntar. Com mais de um disco, a instalação para e avisa.")
		p("   Se ela for interrompida, da próxima vez ele pergunta antes de apagar de novo. Se o disco não for o que o patchd conhecia, também.")
	case k.Own:
		p("   A tela mostra os discos. O que você escolher é APAGADO INTEIRO: com a imagem de vocês, não dá para escolher só uma partição.")
	default:
		p("   Escolha na tela o disco e a partição. O que estiver nela é apagado.")
	}
	p("   Se nenhum disco aparecer, falta o driver do controlador dele. Na configuração da placa, procure VMD, RST ou RAID e mude para AHCI (ou NVMe);")
	p("   ou baixe o driver no site do fabricante, extraia, e ponha a pasta dele dentro de uma pasta chamada $WinPEDriver$ na raiz do pen drive.")
	p("5. Espere. O computador volta com o nome %s, e a ficha percebe sozinha quando ele falar com o servidor.", k.Answer.Computer)
	p("")
	if len(k.Join) > 0 {
		p("Ele já entra no domínio %s. O arquivo do domínio serve uma vez: para refazer a instalação, rode o djoin de novo e baixe outro pacote.", k.Domain)
		p("")
	}
	if k.Answer.Account != "" {
		p("Conta local de administrador: %s", k.Answer.Account)
		p("Senha: %s", k.Answer.Password)
		if len(k.Join) > 0 {
			p(`Com o computador no domínio, escreva a conta local assim: .\%s`, k.Answer.Account)
		}
		p("")
		p("GUARDE ESTE PEN DRIVE COMO UMA SENHA: ele tem a senha acima e o token que registra este computador.")
	} else {
		p("O instalador vai pedir para criar a primeira conta.")
		p("")
		p("GUARDE ESTE PEN DRIVE COMO UMA SENHA: ele tem o token que registra este computador.")
	}
	if k.Expiry != "" {
		p("A autorização para formatar vale até %s.", k.Expiry)
	}
	p("Depois de usar, apague o autounattend.xml e a pasta patchd: com eles, o pen drive só serve para este computador.")
	return strings.ReplaceAll(b.String(), "\n", "\r\n")
}

func or(s, other string) string {
	if s == "" {
		return other
	}
	return s
}

type file struct {
	name string
	data []byte
}

// utf16le: como o cscript lê um arquivo com acento.
func utf16le(s string) []byte {
	out := []byte{0xff, 0xfe}
	for _, u := range utf16.Encode([]rune(s)) {
		out = binary.LittleEndian.AppendUint16(out, u)
	}
	return out
}

// vbsText: o nome do disco veio do computador, e vai para dentro de um texto do VBScript.
func vbsText(s string) string {
	return strings.Map(func(r rune) rune {
		if r < ' ' || r > '~' || strings.ContainsRune("\"'%&|<>^{}", r) {
			return -1
		}
		return r
	}, s)
}

// agentFiles: o agente, os dois passos que o põem e o arquivo do domínio. end: como o primeiro passo termina.
func (k Kit) agentFiles(ca, end string) ([]file, error) {
	const msi = "patchd-agente.msi"
	join, rotate := "", ""
	if len(k.Join) > 0 {
		if err := errors.Join(CheckDomain(k.Domain, ""), CheckJoinFile(k.Join, k.Answer.Computer, k.Domain)); err != nil {
			return nil, err
		}
		if k.Domain == "" {
			return nil, errors.New("diga o domínio da imagem")
		}
		named := strings.NewReplacer("{{NOMEDOMINIO}}", k.Domain)
		join, rotate = named.Replace(joinStep), named.Replace(rotateStep)
	}
	files := []file{{folder + "/" + msi, k.Agent}, {folder + "/agente.cmd", []byte(fill(setupScript, "{{DOMINIO}}", join, "{{FIM}}", end, "{{MSI}}", msi, "{{CA}}", ca))},
		{folder + "/no-fim.cmd", []byte(fill(lastScript, "{{DOMINIO}}", rotate, "{{MSI}}", msi))}}
	if len(k.Join) > 0 {
		files = append(files, file{folder + "/dominio.txt", k.Join})
	}
	return files, nil
}

// files são os arquivos do pacote.
func (k Kit) files() ([]file, error) {
	if len(k.Agent) == 0 {
		return nil, errors.New("o pacote precisa do instalador do agente")
	}
	wipes, ca := k.Answer.WipeDisk0, ""
	if len(k.CA) > 0 {
		ca = ` --cacert %1\patchd\ca.crt`
	}
	files, err := k.agentFiles(ca, "exit /b 0\n")
	if err != nil {
		return nil, err
	}
	k.Answer.Setup, k.Answer.First = onStick("agente.cmd"), firstLogon
	if k.Signal != "" {
		if strings.ContainsAny(k.Signal+k.Token, "\"\\\r\n") {
			return nil, errors.New("o endereço do servidor tem um caractere que o instalador não entende")
		}
		files = append(files, file{folder + "/sinal.txt", []byte(fill(signalConfig, "{{SINAL}}", k.Signal, "{{TOKEN}}", k.Token))})
		if len(k.CA) > 0 {
			files = append(files, file{folder + "/ca.crt", k.CA})
		}
	}
	readme := append([]byte("\ufeff"), k.readme()...)
	follow, choose := followSetup, ""
	if k.Own {
		follow = applyOwn
		if !k.Answer.WipeDisk0 {
			choose = strings.ReplaceAll(chooseDisk, "{{FICHA}}", fmt.Sprint(k.Order))
		}
		// A resposta da ficha vai para o disco pela mão do aplica.cmd; a da raiz só serve para o instalador chamar a conferência.
		ficha := k.Answer
		ficha.Applied, ficha.Check = true, ""
		answer, err := ficha.XML()
		if err != nil {
			return nil, err
		}
		files = append(files, file{folder + "/resposta.xml", answer}, file{folder + "/aplica.cmd", []byte(fill(applyScript, "{{FICHA}}", fmt.Sprint(k.Order), "{{NOME}}", k.Answer.Computer, "{{INDICE}}", fmt.Sprint(k.Answer.Index)))})
		k.Answer.Many, k.Answer.WipeDisk0, k.Answer.Edition, k.Answer.Index, k.Answer.Account, k.Answer.Password = true, false, "", 0, "", ""
	}
	check, checkVB, pairs := "", "", []string(nil)
	switch {
	case k.Serial != "":
		if !safeInCmd(k.Serial) || !safeInCmd(k.Answer.Computer) {
			return nil, errors.New("o número de série tem um caractere que o instalador não entende")
		}
		limit := "DateSerial(2999, 1, 1)"
		if u := k.Until; !u.IsZero() {
			limit = fmt.Sprintf("DateSerial(%d, %d, %d) + TimeSerial(%d, %d, 0)", u.Year(), u.Month(), u.Day(), u.Hour(), u.Minute())
		}
		// Um nome vazio parece com qualquer um: sem conhecer os discos, não se pergunta.
		models := `""`
		if len(k.Disks) > 0 {
			l := make([]string, len(k.Disks))
			for i, m := range k.Disks {
				l[i] = `"` + vbsText(m) + `"`
			}
			models = strings.Join(l, ", ")
		}
		wipe, mark := "False", ""
		if wipes {
			wipe, mark = "True", strings.NewReplacer("{{NOME}}", k.Answer.Computer, "{{FICHA}}", fmt.Sprint(k.Order)).Replace(markStep)
		}
		pairs = []string{"{{SERIE}}", k.Serial, "{{NOME}}", k.Answer.Computer, "{{FICHA}}", fmt.Sprint(k.Order), "{{LIMITE}}", limit, "{{APAGA}}", wipe}
		pairs = append(pairs, "{{MARCA}}", mark, "{{SEGUE}}", follow, "{{DISCO}}", choose, "{{MODELOS}}", models, "{{CONHECIDO}}", vbsText(strings.Join(k.Disks, "; ")))
		check, checkVB = checkScript, checkVBS
	case wipes:
		return nil, errors.New("sem o número de série, o pen drive não confere o computador, e não pode apagar o disco sem perguntar")
	case k.Own:
		pairs = []string{"{{SEGUE}}", follow, "{{DISCO}}", choose, "{{FICHA}}", fmt.Sprint(k.Order)}
		check, checkVB = onlyDisk, onlyDiskVBS
	}
	if check != "" {
		k.Answer.Check = checkOnStick("confere.cmd")
	}
	answer, err := k.Answer.XML()
	if err != nil {
		return nil, err
	}
	files = append(files, file{"autounattend.xml", answer})
	if check != "" {
		pairs = append(pairs, "{{ARQUIVOS}}", wholeStep(files))
		files = append(files, file{folder + "/confere.cmd", []byte(fill(check, pairs...))}, file{folder + "/confere.vbs", utf16le(fill(checkVB, pairs...))})
	}
	files = append(files, file{folder + "/LEIA-ME.txt", readme})
	return files, nil
}

// Put põe o agente no pacote.
func (k *Kit) Put(agent []byte) { k.Agent = agent }

// Preview devolve os arquivos do pacote em texto, para se ler antes de gerar. O agente fica de fora.
func (k Kit) Preview() (out [][2]string, err error) {
	k.Agent = []byte("-")
	files, err := k.files()
	for _, f := range files {
		if strings.HasSuffix(f.name, ".msi") {
			continue
		}
		s := string(f.data)
		if bytes.HasPrefix(f.data, []byte{0xff, 0xfe}) { // o VBScript vai em UTF-16
			u := make([]uint16, len(f.data)/2-1)
			for i := range u {
				u[i] = binary.LittleEndian.Uint16(f.data[2+2*i:])
			}
			s = string(utf16.Decode(u))
		}
		out = append(out, [2]string{f.name, strings.ReplaceAll(strings.TrimPrefix(s, "\ufeff"), "\r\n", "\n")})
	}
	return out, err
}

// Write escreve o pacote, um .zip.
func (k Kit) Write(w io.Writer) error {
	files, err := k.files()
	if err != nil {
		return err
	}
	z := zip.NewWriter(w)
	if err := writeFiles(z, "", files, k.At); err != nil {
		return err
	}
	return z.Close()
}

func writeFiles(z *zip.Writer, dir string, files []file, at time.Time) error {
	for _, f := range files {
		h := &zip.FileHeader{Name: dir + f.name, Method: zip.Deflate, Modified: at}
		if strings.HasSuffix(f.name, ".msi") {
			h.Method = zip.Store // já vem comprimido
		}
		e, err := z.CreateHeader(h)
		if err != nil {
			return err
		}
		if _, err := io.Copy(e, bytes.NewReader(f.data)); err != nil {
			return err
		}
	}
	return nil
}
