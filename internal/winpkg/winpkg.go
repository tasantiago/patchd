// Package winpkg monta o instalador do agente para o Windows (docs/instalar-no-windows.md): um .msi, com o agente publicado, sem mudar um byte, e
// os dados do registro ao lado: o endereço do servidor, a CA dele, o token e, se for o caso, o relé.
//
// Quem instala é o próprio Windows: ele põe o arquivo no lugar, cria o serviço e o inicia. Nenhum programa nosso roda durante a instalação, e
// nada é montado no computador: é assim que o antivírus espera ver um serviço chegar. O registro é a primeira coisa que o serviço faz.
package winpkg

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/msi"
	"github.com/tasantiago/patchd/internal/winres"
)

// Setup é o que o serviço precisa saber para registrar o computador.
type Setup struct {
	Server string `json:"server"` // https://patchd.exemplo:8443
	Token  string `json:"token"`
	CA     string `json:"ca,omitempty"`    // em PEM; vazia: as do sistema
	Relay  string `json:"relay,omitempty"` // host:porta
}

// Agent é o agente publicado.
type Agent struct {
	Version string // v0.90.0
	Arch    string // amd64 ou arm64
	Data    []byte
}

const (
	// Product é o nome que aparece na janela do Windows durante a instalação.
	Product = "Agente da equipe de TI"
	// Service é o nome do serviço.
	Service = "patchd-agent"
	// FullUI: do UILevel 4 em diante, alguém abriu o instalador com dois cliques. Abaixo disso (/qn, /qb), ninguém espera uma janela.
	FullUI = 4

	// Os dados do registro ficam numa pasta que só o sistema e os administradores abrem, até o serviço os ler.
	folder   = "registro"
	fileName = "patchd-registro.json"

	maxSetup = 256 << 10
)

// CAFile é onde o agente guarda a CA do servidor, na pasta de dados: o serviço já nasce apontando para lá.
const CAFile = "ca-servidor.crt"

// Na chave dele no registro do Windows (ParamsKey, valor CAValue), o serviço anota a marca da CA que usa. É como o instalador seguinte, calado, sabe
// que traz outra, e só então mexe em quem já está registrado.
const (
	serviceKey = `SYSTEM\CurrentControlSet\Services\` + Service
	ParamsKey  = serviceKey + `\Parameters`
	CAValue    = "CA"
)

// CAMark é a marca de uma CA do servidor. Vazia, valem as do sistema.
func CAMark(pem string) string {
	if pem == "" {
		return "sistema"
	}
	sum := sha256.Sum256([]byte(pem))
	return hex.EncodeToString(sum[:])
}

// Supported diz se este agente sabe ler o que o instalador deixa. O anterior a ele não sabe, e o serviço não registraria o computador.
func Supported(agent []byte) bool { return bytes.Contains(agent, []byte(fileName)) }

// Left diz se há algo do instalador na pasta do agente, por ler.
func Left(dir string) bool {
	_, err := os.Lstat(filepath.Join(dir, folder, fileName))
	return err == nil
}

// Take lê o que o instalador deixou na pasta do agente. nil: nada.
func Take(dir string) (*Setup, error) {
	data, err := os.ReadFile(filepath.Join(dir, folder, fileName)) // #nosec G304 -- nome fixo, na pasta do programa
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	s := &Setup{}
	if err := json.Unmarshal(data, s); err != nil || s.Server == "" || s.Token == "" {
		return nil, errors.New("os dados do instalador não se leem: baixe o instalador de novo")
	}
	return s, nil
}

// Forget apaga o que o instalador deixou, com o token.
func Forget(dir string) error { return os.RemoveAll(filepath.Join(dir, folder)) }

// Os nomes de dentro do pacote.
const (
	pkgService = "Servico" // o agente e o serviço
	pkgSetup   = "Registro"
	pkgStart   = "Partida"
	dirAgent   = "PASTA"
	dirSetup   = "REGISTRO"
	cabinet    = "patchd.cab"
	// ready: já está tudo no lugar, e ninguém está olhando: não há o que fazer.
	ready = "PRONTO"
	// image: IMAGEM=1 na linha de comando prepara a imagem padrão.
	image = "IMAGEM"
)

// A identidade do pacote, sempre a mesma.
const (
	upgradeCode   = "{38B12DD5-7122-47AD-BE08-C397BADBE82F}"
	componentMain = "{FE216096-9906-452D-B70A-D929335388C2}"
	componentData = "{268A991E-CA2D-4FDB-86F5-3ADD5BC3003D}"
	componentRun  = "{D26AA7C7-1C65-41A6-A225-DE3197F7E35E}"
)

// Write escreve o instalador.
func Write(w io.Writer, a Agent, s Setup, at time.Time) error {
	if s.Server == "" || s.Token == "" {
		return errors.New("o instalador precisa do endereço do servidor e do token")
	}
	if len(a.Data) == 0 {
		return errors.New("o agente publicado está vazio")
	}
	template, schema := "x64", 200
	switch a.Arch {
	case "amd64":
	case "arm64":
		template, schema = "Arm64", 500
	default:
		return fmt.Errorf("processador sem instalador: %q", a.Arch)
	}
	data, err := json.Marshal(s)
	if err != nil {
		return err
	}
	if len(data) > maxSetup {
		return errors.New("os dados do instalador são grandes demais")
	}
	// Os nomes são os da tabela File, na ordem dela.
	cab, err := msi.Cabinet(at, msi.File{Name: "agente", Data: a.Data}, msi.File{Name: "dados", Data: data})
	if err != nil {
		return err
	}
	return msi.Package{
		Summary: msi.Summary{Title: Product, Subject: Product + " " + a.Version, Author: "patchd", Template: template + ";1046", Package: guid(), Schema: schema, At: at},
		Tables:  tables(a, len(data), s.CA), Cabinets: map[string][]byte{cabinet: cab},
	}.Write(w)
}

// guid: um identificador novo, em maiúsculas, como o Windows Installer pede.
func guid() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6], b[8] = b[6]&0x0F|0x40, b[8]&0x3F|0x80
	return strings.ToUpper(fmt.Sprintf("{%x-%x-%x-%x-%x}", b[:4], b[4:6], b[6:8], b[8:10], b[10:]))
}

// before: a versão logo antes desta. A procura do Windows Installer ora inclui a mínima, ora não; com a anterior, tanto faz.
func before(v [4]uint16) string {
	if v == [4]uint16{} {
		return ""
	}
	for i := 3; i >= 0; i-- {
		v[i]--
		if v[i] != 0xFFFF {
			break
		}
	}
	return dotted(v)
}

func dotted(v [4]uint16) string { return fmt.Sprintf("%d.%d.%d.%d", v[0], v[1], v[2], v[3]) }

// tables: o que o Windows deve fazer, nas tabelas dele. O produto não é registrado de propósito (faltam RegisterProduct, PublishProduct e
// companhia): se fosse, o Windows guardaria uma cópia deste arquivo, com o token dentro, numa pasta que qualquer usuário lê.
func tables(a Agent, setupSize int, ca string) []msi.Table {
	id, name := msi.Text(72), msi.Text(255)
	version := winres.Numbers(a.Version)
	run := "service run"
	if ca != "" {
		run += ` -ca-file [CommonAppDataFolder]patchd\` + CAFile
	}
	const missing = "NOT " + ready
	// Quem abriu com dois cliques (UILevel 5) quer ver o resultado, mesmo onde já estava tudo pronto. O serviço parado de propósito volta a ligar com o Windows.
	allSet := fmt.Sprintf(`UILevel < %d AND NOT `, FullUI) + image + ` AND LIGA="#2" AND AGENTEATUAL AND REGISTRADO AND CADOSERVIDOR="` + CAMark(ca) + `"`
	const settled = `NOT (LIGA="#2")` // o serviço que já existe fica com as opções que alguém deu a ele

	return []msi.Table{
		{Name: "Property", Columns: []msi.Column{{Name: "Property", Type: id.Key()}, {Name: "Value", Type: msi.Shown(0)}}, Rows: [][]any{
			{"Manufacturer", "patchd"},
			{"ProductName", Product},
			{"ProductVersion", fmt.Sprintf("%d.%d.%d", version[0], version[1], version[2])},
			{"ProductLanguage", "1046"},
			{"ProductCode", guid()},
			{"UpgradeCode", upgradeCode},
			{"ALLUSERS", "1"},
			{"REBOOT", "ReallySuppress"}, // sem isto, um /qn com arquivo em uso reiniciaria o computador sem perguntar
			{"REINSTALLMODE", "emus"},    // a versão mais nova fica; a mesma é posta de novo
			// Sem isto, os dois cliques onde o agente já roda abririam uma pergunta sobre o programa em uso, que é o serviço, e ele é parado logo depois.
			{"MSIRESTARTMANAGERCONTROL", "Disable"},
			{"SecureCustomProperties", image},
		}},
		{Name: "Directory", Columns: []msi.Column{{Name: "Directory", Type: id.Key()}, {Name: "Directory_Parent", Type: id.Null()}, {Name: "DefaultDir", Type: msi.Shown(255)}}, Rows: [][]any{
			{"TARGETDIR", nil, "SourceDir"},
			{"ProgramFiles64Folder", "TARGETDIR", "."},
			{dirAgent, "ProgramFiles64Folder", "patchd"},
			{dirSetup, dirAgent, folder},
		}},
		{Name: "Component", Columns: []msi.Column{{Name: "Component", Type: id.Key()}, {Name: "ComponentId", Type: msi.Text(38).Null()}, {Name: "Directory_", Type: id}, {Name: "Attributes", Type: msi.Short},
			{Name: "Condition", Type: name.Null()}, {Name: "KeyPath", Type: id.Null()}}, Rows: [][]any{
			{pkgService, componentMain, dirAgent, 256, missing, "agente"}, // 256: de 64 bits
			{pkgSetup, componentData, dirSetup, 256, missing, "dados"},
			{pkgStart, componentRun, dirAgent, 256, nil, nil},
		}},
		{Name: "Feature", Columns: []msi.Column{{Name: "Feature", Type: msi.Text(38).Key()}, {Name: "Feature_Parent", Type: msi.Text(38).Null()}, {Name: "Title", Type: msi.Shown(64).Null()},
			{Name: "Description", Type: msi.Shown(255).Null()}, {Name: "Display", Type: msi.Short.Null()}, {Name: "Level", Type: msi.Short}, {Name: "Directory_", Type: id.Null()}, {Name: "Attributes", Type: msi.Short}}, Rows: [][]any{
			{"Agente", nil, Product, nil, 1, 1, nil, 0},
		}},
		{Name: "FeatureComponents", Columns: []msi.Column{{Name: "Feature_", Type: msi.Text(38).Key()}, {Name: "Component_", Type: id.Key()}}, Rows: [][]any{
			{"Agente", pkgService}, {"Agente", pkgSetup}, {"Agente", pkgStart},
		}},
		{Name: "File", Columns: []msi.Column{{Name: "File", Type: id.Key()}, {Name: "Component_", Type: id}, {Name: "FileName", Type: msi.Shown(255)}, {Name: "FileSize", Type: msi.Long}, {Name: "Version", Type: id.Null()},
			{Name: "Language", Type: msi.Text(20).Null()}, {Name: "Attributes", Type: msi.Short.Null()}, {Name: "Sequence", Type: msi.Short}}, Rows: [][]any{ // 512: sem ele, a instalação para
			{"agente", pkgService, "PATCHDAG.EXE|patchd-agent.exe", len(a.Data), dotted(version), "1046", 512, 1},
			// A versão é inventada: o arquivo que tem uma sempre toma o lugar do que não tem, e um que tenha ficado de outra vez não segura o novo.
			{"dados", pkgSetup, "PATCHDRE.JSO|" + fileName, setupSize, "65535.65535.65535.65535", "0", 512, 2},
		}},
		{Name: "Media", Columns: []msi.Column{{Name: "DiskId", Type: msi.Short.Key()}, {Name: "LastSequence", Type: msi.Short}, {Name: "DiskPrompt", Type: msi.Shown(64).Null()}, {Name: "Cabinet", Type: name.Null()},
			{Name: "VolumeLabel", Type: msi.Text(32).Null()}, {Name: "Source", Type: id.Null()}}, Rows: [][]any{
			{1, 2, nil, "#" + cabinet, nil, nil},
		}},

		// A pasta com o token já nasce fechada: o sistema e os administradores, e o que se cria dentro herda.
		{Name: "CreateFolder", Columns: []msi.Column{{Name: "Directory_", Type: id.Key()}, {Name: "Component_", Type: id.Key()}}, Rows: [][]any{
			{dirSetup, pkgSetup}, {dirAgent, pkgStart},
		}},
		{Name: "MsiLockPermissionsEx", Columns: []msi.Column{{Name: "MsiLockPermissionsEx", Type: id.Key()}, {Name: "LockObject", Type: id}, {Name: "Table", Type: msi.Text(32)}, {Name: "SDDLText", Type: msi.Text(0)}, {Name: "Condition", Type: name.Null()}}, Rows: [][]any{
			{"SoAdministradores", dirSetup, "CreateFolder", "D:PAI(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)", nil},
		}},

		{Name: "ServiceInstall", Columns: []msi.Column{{Name: "ServiceInstall", Type: id.Key()}, {Name: "Name", Type: name}, {Name: "DisplayName", Type: msi.Shown(255).Null()}, {Name: "ServiceType", Type: msi.Long}, {Name: "StartType", Type: msi.Long},
			{Name: "ErrorControl", Type: msi.Long}, {Name: "LoadOrderGroup", Type: name.Null()}, {Name: "Dependencies", Type: name.Null()}, {Name: "StartName", Type: name.Null()}, {Name: "Password", Type: name.Null()}, {Name: "Arguments", Type: name.Null()},
			{Name: "Component_", Type: id}, {Name: "Description", Type: msi.Shown(255).Null()}}, Rows: [][]any{
			{"Instala", Service, "patchd agent", 0x10, 2, 1 | 0x8000, nil, nil, nil, nil, run, pkgService, "Coleta inventário e atualizações faltantes e envia ao patchd-server."},
		}},
		{Name: "MsiServiceConfig", Columns: []msi.Column{{Name: "MsiServiceConfig", Type: id.Key()}, {Name: "Name", Type: name}, {Name: "Event", Type: msi.Short}, {Name: "ConfigType", Type: msi.Long}, {Name: "Argument", Type: name.Null()}, {Name: "Component_", Type: id}}, Rows: [][]any{
			// Começa depois dos serviços essenciais: não pesa no boot. O que fazer quando ele cai é o serviço que configura: a tabela do Windows Installer
			// para isso (MsiServiceConfigFailureActions) falha sempre, com o erro 1939.
			{"Atraso", Service, 1, 3, "1", pkgService},
		}},
		{Name: "ServiceControl", Columns: []msi.Column{{Name: "ServiceControl", Type: id.Key()}, {Name: "Name", Type: msi.Shown(255)}, {Name: "Event", Type: msi.Short}, {Name: "Arguments", Type: name.Null()}, {Name: "Wait", Type: msi.Short.Null()}, {Name: "Component_", Type: id}}, Rows: [][]any{
			{"Para", Service, 2, nil, 1, pkgService},
			{"Liga", Service, 1, "[UILevel][~][CLIENTPROCESSID][~][" + image + "]", 1, pkgStart}, // quem instalou, para o serviço contar a ele como foi (started.go)
		}},

		// O que já há no computador.
		{Name: "AppSearch", Columns: []msi.Column{{Name: "Property", Type: id.Key()}, {Name: "Signature_", Type: id.Key()}}, Rows: [][]any{
			{"LIGA", "liga"}, {"AGENTEATUAL", "agenteatual"}, {"REGISTRADO", "registrado"}, {"CADOSERVIDOR", "cadoservidor"},
		}},
		{Name: "RegLocator", Columns: []msi.Column{{Name: "Signature_", Type: id.Key()}, {Name: "Root", Type: msi.Short}, {Name: "Key", Type: name}, {Name: "Name", Type: name.Null()}, {Name: "Type", Type: msi.Short.Null()}}, Rows: [][]any{
			{"liga", 2, serviceKey, "Start", 2 | 16},
			{"cadoservidor", 2, ParamsKey, CAValue, 2 | 16},
		}},
		{Name: "Signature", Columns: []msi.Column{{Name: "Signature", Type: id.Key()}, {Name: "FileName", Type: name}, {Name: "MinVersion", Type: msi.Text(20).Null()}, {Name: "MaxVersion", Type: msi.Text(20).Null()}, {Name: "MinSize", Type: msi.Long.Null()},
			{Name: "MaxSize", Type: msi.Long.Null()}, {Name: "MinDate", Type: msi.Long.Null()}, {Name: "MaxDate", Type: msi.Long.Null()}, {Name: "Languages", Type: name.Null()}}, Rows: [][]any{
			{"agenteatual", "patchd-agent.exe", before(version), nil, nil, nil, nil, nil, nil},
			{"registrado", "credential.json", nil, nil, nil, nil, nil, nil, nil},
		}},
		{Name: "DrLocator", Columns: []msi.Column{{Name: "Signature_", Type: id.Key()}, {Name: "Parent", Type: id.Key().Null()}, {Name: "Path", Type: name.Key().Null()}, {Name: "Depth", Type: msi.Short.Null()}}, Rows: [][]any{
			{"agenteatual", nil, "[ProgramFiles64Folder]patchd", 0},
			{"registrado", nil, "[CommonAppDataFolder]patchd", 0},
		}},
		{Name: "CustomAction", Columns: []msi.Column{{Name: "Action", Type: id.Key()}, {Name: "Type", Type: msi.Short}, {Name: "Source", Type: id.Null()}, {Name: "Target", Type: name.Null()}, {Name: "ExtendedType", Type: msi.Long.Null()}}, Rows: [][]any{
			{"Pronto", 51, ready, "1", nil}, // só guarda um valor: nada é executado
		}},
		{Name: "Error", Columns: []msi.Column{{Name: "Error", Type: msi.Short.Key()}, {Name: "Message", Type: msi.Shown(0).Null()}}, Rows: [][]any{
			{1920, "O serviço do agente não iniciou, e nada foi instalado. Veja se o antivírus segurou o arquivo patchd-agent.exe e tente de novo."},
		}},

		{Name: "InstallUISequence", Columns: sequence, Rows: [][]any{
			{"CostInitialize", nil, 800}, {"FileCost", nil, 900}, {"CostFinalize", nil, 1000}, {"ExecuteAction", nil, 1300},
		}},
		{Name: "InstallExecuteSequence", Columns: sequence, Rows: [][]any{
			{"AppSearch", nil, 50},
			{"Pronto", allSet, 60},
			{"CostInitialize", nil, 800},
			{"FileCost", nil, 900},
			{"CostFinalize", nil, 1000},
			{"InstallValidate", nil, 1400},
			{"InstallInitialize", nil, 1500},
			{"StopServices", nil, 1900},
			{"CreateFolders", nil, 3700},
			{"InstallFiles", nil, 4000},
			{"InstallServices", settled, 5800},
			{"MsiConfigureServices", settled, 5850},
			{"StartServices", nil, 5900},
			{"InstallFinalize", nil, 6600},
		}},
	}
}

var sequence = []msi.Column{{Name: "Action", Type: msi.Text(72).Key()}, {Name: "Condition", Type: msi.Text(255).Null()}, {Name: "Sequence", Type: msi.Short.Null()}}
