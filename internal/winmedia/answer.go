// Package winmedia monta os arquivos que vão no pen drive de instalação do Windows (docs/provisionamento.md): a resposta do instalador da Microsoft
// (autounattend.xml, documentada por ela), o instalador do agente e um passo que o roda. O pen drive em si é o oficial, feito com a ferramenta da Microsoft
// ou com a ISO: daqui saem só os arquivos que se copiam para a raiz dele.
package winmedia

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"text/template"
)

// Answer é o que se responde ao instalador. O que fica vazio, ele pergunta.
type Answer struct {
	Arch     string // amd64 ou arm64
	Computer string // o nome na rede
	Language string // o idioma da mídia ("pt-BR"): se não for o dela, o instalador pergunta
	Region   string // o formato de datas e números; vazio: o do idioma
	Keyboard string // "0416:00010416"
	TimeZone string // o nome do Windows ("SA Western Standard Time")
	Edition  string // o nome da edição dentro da mídia ("Windows 11 Pro")
	Index    int    // a imagem pelo número dentro do .wim, e não pelo nome; zero: pelo nome
	Key      string // a chave do produto
	Owner    string // a organização
	Account  string // a conta local de administrador; vazio: o instalador pede para criar uma
	Password string
	// WipeDisk0 apaga o primeiro disco inteiro, sem perguntar. Falso: a pessoa escolhe o disco na tela.
	WipeDisk0 bool
	// Check é o comando que confere o computador antes de tudo; Setup, o que guarda o agente, com o sistema já no disco; First, o da primeira entrada.
	Check, Setup, First string
	// Many: a resposta comum de um pen drive para vários computadores. Só vai até o disco: o resto é da ficha de cada um (bench.go).
	Many bool
	// Applied: a resposta que já vai no disco, com a imagem aplicada sem o instalador (own.go). Sem a fase dele; a chave do produto entra na seguinte.
	Applied bool
}

// Languages: os idiomas que a tela oferece. O instalador só aceita o da própria mídia.
var Languages = []struct{ ID, Label string }{{"pt-BR", "Português (Brasil)"}, {"en-US", "Inglês (Estados Unidos)"}, {"es-ES", "Espanhol (Espanha)"}, {"es-MX", "Espanhol (México)"}, {"pt-PT", "Português (Portugal)"}}

// Keyboards: os teclados que a tela oferece.
var Keyboards = []struct{ ID, Label string }{{"0416:00010416", "Português (Brasil ABNT2)"}, {"0416:00000416", "Português (Brasil ABNT)"}, {"0409:00020409", "Estados Unidos (Internacional)"}, {"0409:00000409", "Estados Unidos"}}

// kmsKeys são as chaves de cliente KMS que a Microsoft publica (learn.microsoft.com, "KMS client activation keys"): instalam a edição, e a ativação vem do
// servidor KMS, do Active Directory ou da licença digital do computador. Não são segredo e não ativam nada sozinhas.
var kmsKeys = map[string]string{
	"pro": "W269N-WFGWX-YVC9B-4J6C9-T83GX", "pro n": "MH37W-N47XK-V7XM9-C7227-GCQG9", "pro education": "6TP4R-GNPTD-KYYHQ-7B7DP-J447Y",
	"pro for workstations": "NRG8B-VKK3Q-CXVCJ-9G2XF-6Q84J", "education": "NW6C2-QMPVW-D7KKK-3GKT6-VCFB2", "enterprise": "NPPR9-FWDCX-D2C8J-H872K-2YT43",
	"enterprise ltsc": "M7XTQ-FN8P6-TTKYV-9D4CC-J462D",
}

// KMSKey é a chave pública da edição ("Windows 11 Pro"), para quem ativa por volume. ok falso: a edição não tem uma conhecida.
func KMSKey(edition string) (string, bool) {
	e := strings.ToLower(strings.Join(strings.Fields(edition), " "))
	for _, v := range []string{"windows 11 ", "windows 10 "} {
		if rest, ok := strings.CutPrefix(e, v); ok {
			if strings.HasPrefix(rest, "enterprise ltsc") {
				rest = "enterprise ltsc"
			}
			k, ok := kmsKeys[rest]
			return k, ok
		}
	}
	return "", false
}

// zones: o fuso do painel para o nome que o Windows usa. Só os do Brasil e os que se tocam: outro fica por conta do instalador.
var zones = map[string]string{
	"America/Sao_Paulo": "E. South America Standard Time", "America/Bahia": "Bahia Standard Time", "America/Fortaleza": "SA Eastern Standard Time", "America/Recife": "SA Eastern Standard Time",
	"America/Maceio": "SA Eastern Standard Time", "America/Belem": "SA Eastern Standard Time", "America/Santarem": "SA Eastern Standard Time", "America/Araguaina": "Tocantins Standard Time",
	"America/Manaus": "SA Western Standard Time", "America/Porto_Velho": "SA Western Standard Time", "America/Boa_Vista": "SA Western Standard Time", "America/Campo_Grande": "Central Brazilian Standard Time",
	"America/Cuiaba": "Central Brazilian Standard Time", "America/Rio_Branco": "SA Pacific Standard Time", "America/Eirunepe": "SA Pacific Standard Time", "America/Noronha": "UTC-02",
	"Europe/Lisbon": "GMT Standard Time", "America/New_York": "Eastern Standard Time", "America/Buenos_Aires": "Argentina Standard Time", "UTC": "UTC",
}

// TimeZone traduz o fuso do painel ("America/Porto_Velho"). Vazio: não se sabe.
func TimeZone(iana string) string { return zones[iana] }

var (
	computerName = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9-]{0,13}[A-Za-z0-9])?$`)
	accountName  = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,19}$`)
	keyboardID   = regexp.MustCompile(`^[0-9a-f]{4}:[0-9a-f]{8}$`)
	languageID   = regexp.MustCompile(`^[a-z]{2,3}(-[A-Za-z]{2,8})?$`)
	productKey   = regexp.MustCompile(`^([A-Z0-9]{5}-){4}[A-Z0-9]{5}$`)
	// reserved: contas que o Windows já tem.
	reserved = []string{"administrator", "administrador", "guest", "convidado", "defaultaccount", "system", "sistema"}
)

// CheckAccount confere o nome da conta local. Vazio serve: o instalador pergunta.
func CheckAccount(name string) error {
	switch {
	case name == "":
		return nil
	case !accountName.MatchString(name):
		return errors.New("a conta local tem até 20 letras sem acento, números, ponto, hífen ou sublinhado")
	case slices.Contains(reserved, strings.ToLower(name)):
		return fmt.Errorf("o Windows já tem uma conta %q: escolha outro nome", name)
	}
	return nil
}

// Validate confere o que vai no arquivo: um engano aqui só apareceria com o computador já apagado.
func (a Answer) Validate() error {
	switch {
	case a.Arch != "amd64" && a.Arch != "arm64":
		return errors.New("arquitetura desconhecida")
	case !computerName.MatchString(a.Computer):
		return errors.New("o nome do computador não serve para o Windows")
	case !languageID.MatchString(a.Language):
		return errors.New("idioma da mídia inválido")
	case a.Region != "" && !languageID.MatchString(a.Region):
		return errors.New("região inválida")
	case !keyboardID.MatchString(a.Keyboard):
		return errors.New("teclado inválido")
	case a.Index < 0:
		return errors.New("o número da imagem não pode ser negativo")
	case a.Key != "" && !productKey.MatchString(a.Key):
		return errors.New("chave do produto fora do formato")
	case a.Account != "" && a.Password == "":
		return errors.New("a conta local precisa de uma senha")
	}
	for what, cmd := range map[string]string{"a conferência": a.Check, "o passo do agente": a.Setup, "a primeira entrada": a.First} {
		if len(cmd) > 259 { // o limite do RunSynchronousCommand/Path
			return fmt.Errorf("%s: comando longo demais para o instalador", what)
		}
	}
	return CheckAccount(a.Account)
}

func esc(s string) (string, error) {
	var b bytes.Buffer
	err := xml.EscapeText(&b, []byte(s))
	return b.String(), err
}

var answerXML = template.Must(template.New("autounattend").Funcs(template.FuncMap{"x": esc}).Parse(`<?xml version="1.0" encoding="utf-8"?>
<!-- Feito pelo patchd. A Microsoft documenta cada campo em learn.microsoft.com/windows-hardware/customize/desktop/unattend -->
<unattend xmlns="urn:schemas-microsoft-com:unattend" xmlns:wcm="http://schemas.microsoft.com/WMIConfig/2002/State">
{{- if not .Applied}}
  <settings pass="windowsPE">
    <component name="Microsoft-Windows-International-Core-WinPE" processorArchitecture="{{.Arch}}" publicKeyToken="31bf3856ad364e35" language="neutral" versionScope="nonSxS">
      <SetupUILanguage>
        <UILanguage>{{x .Language}}</UILanguage>
      </SetupUILanguage>
      <InputLocale>{{x .Keyboard}}</InputLocale>
      <SystemLocale>{{x .Region}}</SystemLocale>
      <UILanguage>{{x .Language}}</UILanguage>
      <UserLocale>{{x .Region}}</UserLocale>
    </component>
    <component name="Microsoft-Windows-Setup" processorArchitecture="{{.Arch}}" publicKeyToken="31bf3856ad364e35" language="neutral" versionScope="nonSxS">
{{- if .Check}}
      <RunSynchronous>
        <RunSynchronousCommand wcm:action="add">
          <Order>1</Order>
          <Description>Confere se este e o computador da ficha</Description>
          <Path>{{x .Check}}</Path>
        </RunSynchronousCommand>
      </RunSynchronous>
{{- end}}
{{- if .WipeDisk0}}
      <DiskConfiguration>
        <WillShowUI>OnError</WillShowUI>
        <Disk wcm:action="add">
          <DiskID>0</DiskID>
          <WillWipeDisk>true</WillWipeDisk>
          <CreatePartitions>
            <CreatePartition wcm:action="add">
              <Order>1</Order>
              <Type>EFI</Type>
              <Size>300</Size>
            </CreatePartition>
            <CreatePartition wcm:action="add">
              <Order>2</Order>
              <Type>MSR</Type>
              <Size>16</Size>
            </CreatePartition>
            <CreatePartition wcm:action="add">
              <Order>3</Order>
              <Type>Primary</Type>
              <Extend>true</Extend>
            </CreatePartition>
          </CreatePartitions>
          <ModifyPartitions>
            <ModifyPartition wcm:action="add">
              <Order>1</Order>
              <PartitionID>1</PartitionID>
              <Format>FAT32</Format>
              <Label>System</Label>
            </ModifyPartition>
            <ModifyPartition wcm:action="add">
              <Order>2</Order>
              <PartitionID>3</PartitionID>
              <Format>NTFS</Format>
              <Label>Windows</Label>
            </ModifyPartition>
          </ModifyPartitions>
        </Disk>
      </DiskConfiguration>
{{- end}}
{{- if or .Edition .Index .WipeDisk0}}
      <ImageInstall>
        <OSImage>
{{- if or .Index .Edition}}
          <InstallFrom>
            <MetaData wcm:action="add">
{{- if .Index}}
              <Key>/IMAGE/INDEX</Key>
              <Value>{{.Index}}</Value>
{{- else}}
              <Key>/IMAGE/NAME</Key>
              <Value>{{x .Edition}}</Value>
{{- end}}
            </MetaData>
          </InstallFrom>
{{- end}}
{{- if .WipeDisk0}}
          <InstallTo>
            <DiskID>0</DiskID>
            <PartitionID>3</PartitionID>
          </InstallTo>
{{- end}}
        </OSImage>
      </ImageInstall>
{{- end}}
      <UserData>
        <AcceptEula>true</AcceptEula>
{{- if .Owner}}
        <Organization>{{x .Owner}}</Organization>
{{- end}}
        <ProductKey>
{{- if .Key}}
          <Key>{{x .Key}}</Key>
{{- end}}
          <WillShowUI>OnError</WillShowUI>
        </ProductKey>
      </UserData>
    </component>
  </settings>
{{- end}}
{{- if not .Many}}
  <settings pass="specialize">
    <component name="Microsoft-Windows-Shell-Setup" processorArchitecture="{{.Arch}}" publicKeyToken="31bf3856ad364e35" language="neutral" versionScope="nonSxS">
      <ComputerName>{{x .Computer}}</ComputerName>
{{- if and .Applied .Key}}
      <ProductKey>{{x .Key}}</ProductKey>
{{- end}}
{{- if .TimeZone}}
      <TimeZone>{{x .TimeZone}}</TimeZone>
{{- end}}
    </component>
{{- if .Setup}}
    <component name="Microsoft-Windows-Deployment" processorArchitecture="{{.Arch}}" publicKeyToken="31bf3856ad364e35" language="neutral" versionScope="nonSxS">
      <RunSynchronous>
        <RunSynchronousCommand wcm:action="add">
          <Order>1</Order>
          <Description>Guarda o agente do patchd para o fim</Description>
          <Path>{{x .Setup}}</Path>
        </RunSynchronousCommand>
      </RunSynchronous>
    </component>
{{- end}}
  </settings>
  <settings pass="oobeSystem">
    <component name="Microsoft-Windows-International-Core" processorArchitecture="{{.Arch}}" publicKeyToken="31bf3856ad364e35" language="neutral" versionScope="nonSxS">
      <InputLocale>{{x .Keyboard}}</InputLocale>
      <SystemLocale>{{x .Region}}</SystemLocale>
      <UILanguage>{{x .Language}}</UILanguage>
      <UserLocale>{{x .Region}}</UserLocale>
    </component>
    <component name="Microsoft-Windows-Shell-Setup" processorArchitecture="{{.Arch}}" publicKeyToken="31bf3856ad364e35" language="neutral" versionScope="nonSxS">
      <OOBE>
        <HideEULAPage>true</HideEULAPage>
        <HideOEMRegistrationScreen>true</HideOEMRegistrationScreen>
{{- if .Account}}
        <HideOnlineAccountScreens>true</HideOnlineAccountScreens>
{{- end}}
        <HideWirelessSetupInOOBE>true</HideWirelessSetupInOOBE>
        <ProtectYourPC>3</ProtectYourPC>
      </OOBE>
{{- if .Account}}
      <UserAccounts>
        <LocalAccounts>
          <LocalAccount wcm:action="add">
            <Name>{{x .Account}}</Name>
            <Group>Administrators</Group>
            <Password>
              <Value>{{x .Password}}</Value>
              <PlainText>true</PlainText>
            </Password>
          </LocalAccount>
        </LocalAccounts>
      </UserAccounts>
{{- end}}
{{- if .First}}
      <FirstLogonCommands>
        <SynchronousCommand wcm:action="add">
          <Order>1</Order>
          <Description>Instala o agente do patchd, se ainda faltar</Description>
          <CommandLine>{{x .First}}</CommandLine>
        </SynchronousCommand>
      </FirstLogonCommands>
{{- end}}
    </component>
  </settings>
{{- end}}
</unattend>
`))

// XML é o autounattend.xml.
func (a Answer) XML() ([]byte, error) {
	if a.Region == "" {
		a.Region = a.Language
	}
	if err := a.Validate(); err != nil {
		return nil, err
	}
	var b bytes.Buffer
	if err := answerXML.Execute(&b, a); err != nil {
		return nil, err
	}
	return bytes.ReplaceAll(b.Bytes(), []byte("\n"), []byte("\r\n")), nil
}
