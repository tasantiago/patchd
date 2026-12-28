package winmedia

import (
	"archive/zip"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"
)

// Bench é um pen drive só para vários computadores com a mesma imagem. Dentro dele, cada ficha tem a pasta que teria num pen drive só dela, com o token, a
// senha e a conferência dela; a resposta da raiz só acha, pela série, qual é a deste computador. Quem não está na lista não passa da conferência.
type Bench struct {
	Kits []Kit // com a série, a mesma imagem e o mesmo modo de escolher o disco; sem o Agent
	At   time.Time
}

const (
	// chosenBase: o escolhe.vbs termina com isto mais o número da ficha. Um erro do cscript termina com um número pequeno, e não se confunde com uma ficha.
	chosenBase = 1000000
	// provisional: o nome do computador até a resposta da ficha dele tomar o lugar da comum. Se o pen drive sair antes da hora, é com ele que fica.
	provisional = "PROVISORIO"
)

const chooseVBS = `' Acha a ficha deste computador pelo numero de serie. Termina com {{BASE}} mais o numero dela.
Option Explicit
Dim wmi, item, ficha, serie
Set wmi = GetObject("winmgmts:\\.\root\cimv2")
ficha = 0
serie = ""

Function FichaDe(s)
  FichaDe = 0
  Select Case s
{{FICHAS}}  End Select
End Function

Sub Procura(valor)
  valor = UCase(Trim(Replace("" & valor, vbTab, " ")))
  Do While InStr(valor, "  ") > 0
    valor = Replace(valor, "  ", " ")
  Loop
  If ficha = 0 Then ficha = FichaDe(valor)
  If serie = "" Then serie = valor
End Sub

For Each item In wmi.ExecQuery("SELECT IdentifyingNumber FROM Win32_ComputerSystemProduct")
  Procura item.IdentifyingNumber
Next
For Each item In wmi.ExecQuery("SELECT SerialNumber FROM Win32_BIOS")
  Procura item.SerialNumber
Next
If ficha > 0 Then WScript.Quit {{BASE}} + ficha
If WScript.Arguments.Count = 0 Then
  If serie = "" Then serie = "nenhuma, o fabricante não gravou"
  Do
    MsgBox "Este computador não está entre os {{QUANTOS}} deste pen drive." & vbCrLf & vbCrLf & "A série dele é: " & serie & vbCrLf & vbCrLf & "Nada foi apagado. Desligue, tire o pen drive e abra uma ficha para ele no painel.", vbCritical + vbSystemModal, "patchd: a instalação parou"
  Loop
End If
WScript.Quit 1
`

const benchCheckScript = `@echo off
rem Um pen drive para varios computadores: acha a ficha deste pela serie, e roda a conferencia dela antes de tocar no disco.
{{DRIVERS}}cscript //nologo %1\patchd\escolhe.vbs
set /a F=%errorlevel%-{{BASE}}
if %F% LEQ 0 goto para
if not exist %1\patchd\fichas\%F%\patchd\confere.cmd goto para
call %1\patchd\fichas\%F%\patchd\confere.cmd %1\patchd\fichas\%F%
exit /b 0
:para
cls
echo.
echo   A INSTALACAO PAROU. NADA FOI APAGADO.
echo.
echo   A ficha deste computador nao esta neste pen drive. Desligue, tire o pen drive e confira no painel.
echo.
:fica
pause >nul
goto fica
`

// benchSetupScript roda com o sistema já no disco. A resposta da ficha toma o lugar da comum, que o Windows guardou em Panther: é ela que cria a conta local.
// O nome já foi lido da comum, e por isso é trocado onde o Windows o guarda, antes da primeira partida.
const benchSetupScript = `@echo off
rem Acha de novo a ficha deste computador pela serie, e troca a resposta comum pela dela.
cscript //nologo %1\patchd\escolhe.vbs calado
set /a F=%errorlevel%-{{BASE}}
if %F% LEQ 0 goto fim
set P=%1\patchd\fichas\%F%
if not exist %P%\patchd\agente.cmd goto fim
copy /y %P%\autounattend.xml %WINDIR%\Panther\unattend.xml >nul
set /p NOME=<%P%\patchd\nome.txt
set C=HKLM\SYSTEM\CurrentControlSet
reg add %C%\Control\ComputerName\ComputerName /v ComputerName /d %NOME% /f >nul
reg add %C%\Services\Tcpip\Parameters /v Hostname /d %NOME% /f >nul
reg add %C%\Services\Tcpip\Parameters /v "NV Hostname" /d %NOME% /f >nul
call %P%\patchd\agente.cmd %P%
exit /b 0
:fim
echo %date% %time% um computador sem ficha chegou ate aqui >> %1\patchd\instalacao.txt
exit /b 0
`

// Check confere tudo o que dá para conferir antes de escrever.
func (b Bench) Check() error {
	if len(b.Kits) == 0 {
		return errors.New("escolha pelo menos um computador")
	}
	first := b.Kits[0].Answer
	var serials, names []string
	for _, k := range b.Kits {
		a := k.Answer
		switch {
		case k.Serial == "":
			return fmt.Errorf("%s: sem o número de série na ficha, o pen drive não sabe qual é o computador", a.Computer)
		case slices.Contains(serials, k.Serial):
			return fmt.Errorf("%s: outra ficha escolhida tem a mesma série, %s", a.Computer, k.Serial)
		case slices.Contains(names, strings.ToUpper(a.Computer)):
			return fmt.Errorf("duas fichas escolhidas dão o nome %s", a.Computer)
		case k.Order <= 0 || k.Order > 1<<30:
			return fmt.Errorf("%s: número de ficha fora do esperado", a.Computer)
		}
		serials, names = append(serials, k.Serial), append(names, strings.ToUpper(a.Computer))
		if a.Arch != first.Arch || a.Language != first.Language || a.Region != first.Region || a.Keyboard != first.Keyboard || a.TimeZone != first.TimeZone || a.Edition != first.Edition || a.Key != first.Key || a.WipeDisk0 != first.WipeDisk0 {
			return errors.New("um pen drive para vários computadores leva uma imagem só, e um modo só de escolher o disco")
		}
		k.Agent = []byte("x") // o de verdade só é montado na hora de escrever
		if _, err := k.files(); err != nil {
			return fmt.Errorf("%s: %w", a.Computer, err)
		}
	}
	return nil
}

// Write escreve o pacote. O agente de cada computador é montado na vez dele: juntos, na memória, seriam centenas de MB.
func (b Bench) Write(w io.Writer, agent func(i int) ([]byte, error)) error {
	if err := b.Check(); err != nil {
		return err
	}
	common := b.Kits[0].Answer
	common.Computer, common.Account, common.Password = provisional, "", ""
	common.Check, common.Setup, common.First = checkOnStick("confere.cmd"), onStick("agente.cmd"), ""
	answer, err := common.XML()
	if err != nil {
		return err
	}
	var cases strings.Builder
	for _, k := range b.Kits {
		fmt.Fprintf(&cases, "    Case \"%s\" FichaDe = %d\n", k.Serial, k.Order)
	}
	pairs := []string{"{{DRIVERS}}", driverStep, "{{BASE}}", fmt.Sprint(chosenBase), "{{QUANTOS}}", fmt.Sprint(len(b.Kits)), "{{FICHAS}}", cases.String()}
	root := []file{{"autounattend.xml", answer}, {folder + "/LEIA-ME.txt", append([]byte("\ufeff"), b.readme()...)}, {folder + "/escolhe.vbs", utf16le(fill(chooseVBS, pairs...))},
		{folder + "/confere.cmd", []byte(fill(benchCheckScript, pairs...))}, {folder + "/agente.cmd", []byte(fill(benchSetupScript, pairs...))}}
	z := zip.NewWriter(w)
	if err := writeFiles(z, "", root, b.At); err != nil {
		return err
	}
	for i, k := range b.Kits {
		if k.Agent, err = agent(i); err != nil {
			return err
		}
		files, err := k.files()
		if err != nil {
			return err
		}
		files = append(files, file{folder + "/nome.txt", []byte(k.Answer.Computer + "\r\n")})
		if err := writeFiles(z, fmt.Sprintf("%s/fichas/%d/", folder, k.Order), files, b.At); err != nil {
			return err
		}
	}
	return z.Close()
}

func (b Bench) readme() string {
	var s strings.Builder
	p := func(format string, args ...any) { fmt.Fprintf(&s, format+"\n", args...) }
	k := b.Kits[0]
	p("PEN DRIVE DE INSTALAÇÃO PARA %d COMPUTADORES", len(b.Kits))
	p("")
	p("Este pacote NÃO tem o Windows dentro. Ele responde às perguntas do instalador e põe o agente do patchd.")
	p("Cada computador acha a própria ficha pelo número de série. Quem não está na lista abaixo para antes de tocar no disco.")
	p("")
	p("1. Faça o pen drive de instalação do Windows com a ferramenta da Microsoft (Media Creation Tool) ou com a ISO:")
	p("   %s", k.Image)
	if k.Source != "" {
		p("   Onde está: %s", k.Source)
	}
	if k.SHA256 != "" {
		p("   SHA-256 da ISO: %s", k.SHA256)
	}
	p("2. Copie para a RAIZ dele o arquivo autounattend.xml e a pasta patchd, que estão neste pacote.")
	p("3. Ligue um computador por ele de cada vez. Para fazer vários ao mesmo tempo, copie o mesmo pacote para outros pen drives.")
	if k.Answer.WipeDisk0 {
		p("   ATENÇÃO: o disco interno é APAGADO INTEIRO, sem perguntar. Com mais de um disco, a instalação para e avisa.")
	} else {
		p("   Escolha na tela o disco e a partição. O que estiver nela é apagado.")
	}
	p("4. NÃO TIRE o pen drive no primeiro reinício: é depois dele que o computador recebe o nome, a conta e o agente. Tire quando aparecer a tela de entrada, ou")
	p("   quando a ficha disser que o sistema está no disco. Tirado antes da hora, o computador fica com o nome %s: refaça a instalação.", provisional)
	p("")
	p("OS COMPUTADORES. A senha da conta local de cada um está em patchd\\fichas\\<ficha>\\patchd\\LEIA-ME.txt.")
	p("")
	p("%-8s %-16s %-12s %s", "FICHA", "NOME", "TOMBO", "SÉRIE")
	for _, k := range b.Kits {
		p("%-8d %-16s %-12s %s", k.Order, k.Answer.Computer, or(k.Tombo, "-"), k.Serial)
	}
	p("")
	p("GUARDE ESTE PEN DRIVE COMO UMA SENHA: ele tem o token e a senha local de todos eles. Terminou, apague o autounattend.xml e a pasta patchd.")
	return strings.ReplaceAll(s.String(), "\n", "\r\n")
}
