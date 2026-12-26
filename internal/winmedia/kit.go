package winmedia

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"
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
	Expiry string // até quando a autorização vale, por extenso
	Agent  []byte // o .msi, com o token da ficha
	At     time.Time
}

const (
	folder = "patchd"
	// letters: as letras em que o pen drive pode aparecer. No instalador, a X: é a memória; no Windows recém-posto, a C: é o disco.
	letters = "D E F G H I J K L M N O P Q R S T U V W Y Z C"
)

// onStick acha o pen drive pela pasta e roda o arquivo dele, com a letra como argumento.
func onStick(file string) string {
	return fmt.Sprintf(`cmd /c for %%d in (%s) do if exist %%d:\%s\%s call %%d:\%s\%s %%d:`, letters, folder, file, folder, file)
}

// checkScript confere o número de série antes de qualquer coisa no disco. Se não for o computador da ficha, avisa e desliga: nada foi apagado.
const checkScript = `@echo off
rem Confere se este e o computador da ficha, antes de tocar no disco.
set CERTO=
for /f "tokens=2 delims==" %%s in ('cscript //nologo %1\patchd\serie.vbs') do if /i "%%s"=="{{SERIE}}" set CERTO=1
if defined CERTO exit /b 0
cls
echo.
echo   ESTE NAO E O COMPUTADOR DA FICHA {{FICHA}}.
echo.
echo   A ficha e do {{NOME}}, de serie {{SERIE}}.
echo   Este computador diz:
cscript //nologo %1\patchd\serie.vbs
echo.
echo   Nada foi apagado. Desligue, tire o pen drive e confira a etiqueta.
echo.
:fica
pause >nul
goto fica
`

const serialScript = `' Escreve o numero de serie deste computador, como o fabricante o gravou.
Dim wmi, item, serie
Set wmi = GetObject("winmgmts:\\.\root\cimv2")
For Each item In wmi.ExecQuery("SELECT SerialNumber FROM Win32_BIOS")
  serie = UCase(Trim("" & item.SerialNumber))
  Do While InStr(serie, "  ") > 0
    serie = Replace(serie, "  ", " ")
  Loop
  WScript.Echo "serie=" & serie
Next
`

// setupScript instala o agente antes da primeira entrada. O que ele faz fica escrito ao lado, no pen drive.
const setupScript = `@echo off
rem Instala o agente do patchd neste computador, antes da primeira entrada. O registro sai ao lado, em instalacao.txt.
echo %date% %time% instalando o agente >> %1\patchd\instalacao.txt
msiexec /i %1\patchd\{{MSI}} /qn
echo %date% %time% msiexec terminou com %errorlevel% (0 e instalado) >> %1\patchd\instalacao.txt
exit /b 0
`

func fill(s string, pairs ...string) string {
	return strings.ReplaceAll(strings.NewReplacer(pairs...).Replace(s), "\n", "\r\n")
}

// safeInCmd: o que vai para dentro de um .cmd não pode ter o que o cmd interpreta.
func safeInCmd(s string) bool {
	return !strings.ContainsAny(s, "%\"&|<>^!()=\r\n") && strings.IndexFunc(s, func(r rune) bool { return r < ' ' || r > '~' }) < 0
}

func (k Kit) readme() string {
	var b strings.Builder
	p := func(format string, args ...any) { fmt.Fprintf(&b, format+"\n", args...) }
	p("PEN DRIVE DE INSTALAÇÃO: %s (ficha nº %d)", k.Answer.Computer, k.Order)
	p("")
	p("Este pacote NÃO tem o Windows dentro. Ele responde às perguntas do instalador e põe o agente do patchd.")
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
	p("3. Confira o equipamento: tombo %s, série %s.", or(k.Tombo, "não informado"), or(k.Serial, "não informada"))
	p("4. Ligue o computador pelo pen drive.")
	if k.Serial != "" {
		p("   Se não for o computador da ficha, o instalador para antes de tocar no disco e avisa.")
	}
	if k.Answer.WipeDisk0 {
		p("   ATENÇÃO: o primeiro disco é APAGADO INTEIRO, sem perguntar.")
	} else {
		p("   Escolha na tela o disco e a partição. O que estiver nela é apagado.")
	}
	p("5. Espere. O computador volta com o nome %s, e a ficha percebe sozinha quando ele falar com o servidor.", k.Answer.Computer)
	p("")
	if k.Answer.Account != "" {
		p("Conta local de administrador: %s", k.Answer.Account)
		p("Senha: %s", k.Answer.Password)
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

// Write escreve o pacote, um .zip.
func (k Kit) Write(w io.Writer) error {
	if len(k.Agent) == 0 {
		return errors.New("o pacote precisa do instalador do agente")
	}
	const msi = "patchd-agente.msi"
	files := []struct {
		name string
		data []byte
	}{{folder + "/" + msi, k.Agent}, {folder + "/agente.cmd", []byte(fill(setupScript, "{{MSI}}", msi))}}
	k.Answer.Setup = onStick("agente.cmd")
	if k.Serial != "" {
		if !safeInCmd(k.Serial) || !safeInCmd(k.Answer.Computer) {
			return errors.New("o número de série tem um caractere que o instalador não entende")
		}
		k.Answer.Check = onStick("confere.cmd")
		files = append(files, []struct {
			name string
			data []byte
		}{{folder + "/confere.cmd", []byte(fill(checkScript, "{{SERIE}}", k.Serial, "{{NOME}}", k.Answer.Computer, "{{FICHA}}", fmt.Sprint(k.Order)))}, {folder + "/serie.vbs", []byte(fill(serialScript))}}...)
	} else if k.Answer.WipeDisk0 {
		return errors.New("sem o número de série, o pen drive não confere o computador, e não pode apagar o disco sem perguntar")
	}
	answer, err := k.Answer.XML()
	if err != nil {
		return err
	}
	files = append(files, []struct {
		name string
		data []byte
	}{{"autounattend.xml", answer}, {folder + "/LEIA-ME.txt", append([]byte("\ufeff"), k.readme()...)}}...)
	z := zip.NewWriter(w)
	for _, f := range files {
		h := &zip.FileHeader{Name: f.name, Method: zip.Deflate, Modified: k.At}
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
	return z.Close()
}
