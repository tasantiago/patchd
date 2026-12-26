package winpkg

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/msi/msitest"
)

var (
	quando = time.Date(2026, 12, 25, 14, 0, 0, 0, time.UTC)
	agente = append([]byte("MZ um agente de mentira "+fileName), bytes.Repeat([]byte{0, 1, 2, 3}, 20_000)...)
	dados  = Setup{Server: "https://patchd.exemplo:8443", Token: "patchd_enr_x", CA: "-----BEGIN CERTIFICATE-----\nx\n-----END CERTIFICATE-----\n", Relay: "203.0.113.10:8443"}
)

func monta(t *testing.T, a Agent, s Setup) *msitest.Package {
	t.Helper()
	var b bytes.Buffer
	if err := Write(&b, a, s, quando); err != nil {
		t.Fatal(err)
	}
	p, err := msitest.Open(b.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestInstalador(t *testing.T) {
	p := monta(t, Agent{Version: "v0.90.1", Arch: "amd64", Data: agente}, dados)
	nomes, l, err := msitest.Cabinet(p.Streams["patchd.cab"])
	if err != nil {
		t.Fatal(err)
	}
	// O agente vai como foi publicado, e os dados, ao lado.
	var s Setup
	if !bytes.Equal(l["agente"], agente) || json.Unmarshal(l["dados"], &s) != nil || s != dados {
		t.Errorf("%v %+v", nomes, s)
	}
	for i, nome := range nomes {
		f := p.Row("File", nome)
		if f == nil || f["Sequence"] != i+1 || f["FileSize"] != len(l[nome]) {
			t.Errorf("%s: %v", nome, f)
		}
	}
	if v := p.Row("File", "agente")["Version"]; v != "0.90.1.0" {
		t.Errorf("versão do arquivo: %v", v)
	}
	if v := p.Row("Signature", "agenteatual")["MinVersion"]; v != "0.90.0.65535" {
		t.Errorf("a versão mínima procurada: %v", v)
	}
	// O serviço nasce com a linha de comando que o install lhe daria, com a CA na pasta de dados.
	svc := p.Row("ServiceInstall", "Instala")
	if svc["Name"] != Service || svc["Arguments"] != `service run -ca-file [CommonAppDataFolder]patchd\ca-servidor.crt` || svc["StartType"] != 2 {
		t.Errorf("%v", svc)
	}
	if a := p.Row("ServiceControl", "Liga")["Arguments"]; a != "[UILevel][~][CLIENTPROCESSID][~][IMAGEM]" {
		t.Errorf("a partida: %v", a)
	}
	resumo := string(p.Streams["\x05SummaryInformation"])
	if !strings.Contains(resumo, "x64;1046") || strings.Contains(resumo, "Arm64") {
		t.Error("o processador do resumo")
	}

	// Sem a CA, valem as do sistema; o ARM pede o Windows Installer 5.
	p = monta(t, Agent{Version: "dev", Arch: "arm64", Data: agente}, Setup{Server: dados.Server, Token: dados.Token})
	if a := p.Row("ServiceInstall", "Instala")["Arguments"]; a != "service run" {
		t.Errorf("sem a CA: %v", a)
	}
	if !strings.Contains(string(p.Streams["\x05SummaryInformation"]), "Arm64;1046") || p.Row("Signature", "agenteatual")["MinVersion"] != nil {
		t.Error("o do ARM, sem versão")
	}
}

// Calado, o instalador só deixa quieto quem já usa a CA que ele traz: trocada a do servidor, é ele que a leva a todos.
func TestInstaladorNotaAOutraCA(t *testing.T) {
	marcas := map[string]bool{}
	for _, ca := range []string{"", dados.CA, dados.CA + "outra"} {
		s := dados
		s.CA = ca
		p := monta(t, Agent{Version: "v0.90.0", Arch: "amd64", Data: agente}, s)
		quieto, _ := p.Row("InstallExecuteSequence", "Pronto")["Condition"].(string)
		if !strings.HasSuffix(quieto, ` AND CADOSERVIDOR="`+CAMark(ca)+`"`) || len(quieto) > 255 {
			t.Errorf("%q: %s", ca, quieto)
		}
		marcas[CAMark(ca)] = true
		if l := p.Row("RegLocator", "cadoservidor"); l["Key"] != ParamsKey || l["Name"] != CAValue {
			t.Errorf("onde o serviço anota: %v", l)
		}
	}
	if len(marcas) != 3 || CAMark("") == "" {
		t.Errorf("as marcas: %v", marcas)
	}
}

// O token só anda dentro do gabinete: fora dele, iria para o registro do Windows Installer. E o produto não é registrado, porque o Windows
// guardaria uma cópia do pacote, com o token, numa pasta que todos leem.
func TestOTokenNaoFicaNoComputador(t *testing.T) {
	p := monta(t, Agent{Version: "v0.90.0", Arch: "amd64", Data: agente}, dados)
	for nome, b := range p.Streams {
		if nome != "patchd.cab" && bytes.Contains(b, []byte(dados.Token)) {
			t.Errorf("o token está em %q", nome)
		}
	}
	for _, r := range p.Tables["InstallExecuteSequence"] {
		if slices.Contains([]string{"RegisterProduct", "PublishProduct", "PublishFeatures", "RegisterUser", "ProcessComponents"}, r[0].(string)) {
			t.Errorf("%v registra o produto", r[0])
		}
	}
	if sd := p.Row("MsiLockPermissionsEx", "SoAdministradores"); sd["LockObject"] != dirSetup || !strings.HasPrefix(sd["SDDLText"].(string), "D:P") {
		t.Errorf("a pasta dos dados: %v", sd)
	}
	// Nada nosso roda durante a instalação: as ações do pacote são as do Windows, e uma que só guarda um valor.
	for _, a := range p.Tables["CustomAction"] {
		if a[1] != 51 {
			t.Errorf("a ação %v executa algo: %v", a[0], a[1])
		}
	}
}

// O que uma tabela cita existe na outra: é o que o Windows confere tarde demais, no meio da instalação.
func TestTabelasCombinam(t *testing.T) {
	p := monta(t, Agent{Version: "v0.90.0", Arch: "amd64", Data: agente}, dados)
	cita := func(tabela, coluna, outra string) {
		i := slices.Index(p.Columns[tabela], coluna)
		if i < 0 || len(p.Tables[tabela]) == 0 {
			t.Fatalf("%s.%s não existe", tabela, coluna)
		}
		for _, r := range p.Tables[tabela] {
			if r[i] != nil && p.Row(outra, r[i]) == nil {
				t.Errorf("%s cita %v, que não está em %s", tabela, r[i], outra)
			}
		}
	}
	for _, c := range [][3]string{{"Component", "Directory_", "Directory"}, {"Directory", "Directory_Parent", "Directory"}, {"FeatureComponents", "Component_", "Component"}, {"FeatureComponents", "Feature_", "Feature"},
		{"File", "Component_", "Component"}, {"Component", "KeyPath", "File"}, {"CreateFolder", "Directory_", "Directory"}, {"CreateFolder", "Component_", "Component"}, {"ServiceInstall", "Component_", "Component"},
		{"ServiceControl", "Component_", "Component"}, {"MsiServiceConfig", "Component_", "Component"}, {"MsiLockPermissionsEx", "LockObject", "CreateFolder"}} {
		cita(c[0], c[1], c[2])
	}
	for _, r := range p.Tables["AppSearch"] {
		if p.Row("RegLocator", r[1]) == nil && (p.Row("DrLocator", r[1]) == nil || p.Row("Signature", r[1]) == nil) {
			t.Errorf("%v procura %v, que ninguém descreve", r[0], r[1])
		}
	}
	guid := regexp.MustCompile(`^\{[0-9A-F]{8}(-[0-9A-F]{4}){3}-[0-9A-F]{12}\}$`)
	for _, v := range []any{p.Row("Property", "ProductCode")["Value"], p.Row("Property", "UpgradeCode")["Value"], p.Row("Component", pkgService)["ComponentId"]} {
		if !guid.MatchString(v.(string)) {
			t.Errorf("%v não é um GUID em maiúsculas", v)
		}
	}
	outro := monta(t, Agent{Version: "v0.90.0", Arch: "amd64", Data: agente}, dados)
	if outro.Row("Property", "ProductCode")["Value"] == p.Row("Property", "ProductCode")["Value"] || outro.Row("Property", "UpgradeCode")["Value"] != p.Row("Property", "UpgradeCode")["Value"] {
		t.Error("a identidade do pacote")
	}
}

func TestVersaoAntes(t *testing.T) {
	for v, quer := range map[[4]uint16]string{{0, 90, 1, 0}: "0.90.0.65535", {0, 90, 0, 0}: "0.89.65535.65535", {1, 0, 0, 0}: "0.65535.65535.65535", {}: ""} {
		if got := before(v); got != quer {
			t.Errorf("%v: %q", v, got)
		}
	}
}

func TestInstaladorRecusa(t *testing.T) {
	bom := Agent{Version: "v0.90.0", Arch: "amd64", Data: agente}
	for nome, c := range map[string]struct {
		a Agent
		s Setup
	}{
		"sem servidor":         {bom, Setup{Token: "x"}},
		"sem token":            {bom, Setup{Server: "https://x"}},
		"agente vazio":         {Agent{Version: "v0.90.0", Arch: "amd64"}, dados},
		"outro processador":    {Agent{Version: "v0.90.0", Arch: "386", Data: agente}, dados},
		"dados grandes demais": {bom, Setup{Server: "https://x", Token: "x", CA: strings.Repeat("a", maxSetup)}},
	} {
		if err := Write(&bytes.Buffer{}, c.a, c.s, quando); err == nil {
			t.Errorf("%s: passou", nome)
		}
	}
	if !Supported(agente) || Supported([]byte("MZ um agente antigo")) {
		t.Error("quem sabe ler o que o instalador deixa")
	}
}

// O serviço lê o que o instalador deixou e apaga.
func TestOQueOInstaladorDeixa(t *testing.T) {
	dir := t.TempDir()
	if s, err := Take(dir); s != nil || err != nil || Left(dir) {
		t.Fatalf("pasta vazia: %v %v", s, err)
	}
	poe := func(texto string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Join(dir, folder), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, folder, fileName), []byte(texto), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	b, _ := json.Marshal(dados)
	poe(string(b))
	if s, err := Take(dir); err != nil || *s != dados || !Left(dir) {
		t.Errorf("%+v %v", s, err)
	}
	if err := Forget(dir); err != nil || Left(dir) {
		t.Errorf("apagar: %v", err)
	}
	for _, ruim := range []string{"", "{", `{"server":"https://x"}`} {
		poe(ruim)
		if s, err := Take(dir); err == nil {
			t.Errorf("%q: %+v", ruim, s)
		}
	}
}

// O .msi com os agentes de um build de verdade, para os antivírus do CI olharem (scripts/antivirus.sh). Fora dele, não há o que escrever.
func TestInstaladoresParaOsAntivirus(t *testing.T) {
	de, para := os.Getenv("PATCHD_TEST_AGENTES"), os.Getenv("PATCHD_TEST_MSI")
	if de == "" || para == "" {
		t.Skip("só pelo scripts/antivirus.sh")
	}
	for _, arch := range []string{"amd64", "arm64"} {
		exe, err := os.ReadFile(filepath.Join(de, "patchd-agent-windows-"+arch+".exe"))
		if err != nil {
			t.Fatal(err)
		}
		if !Supported(exe) {
			t.Errorf("o agente deste build não lê o que o instalador deixa: %s", arch)
		}
		var b bytes.Buffer
		if err := Write(&b, Agent{Version: "v0.0.0-dev", Arch: arch, Data: exe}, dados, time.Now()); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(para, "patchd-agente-"+arch+".msi"), b.Bytes(), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}
