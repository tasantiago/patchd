package winmedia

import (
	"archive/zip"
	"bytes"
	"encoding/base64"
	"encoding/xml"
	"errors"
	"fmt"
	"github.com/tasantiago/patchd/internal/credential"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf16"
)

func resposta() Answer {
	return Answer{Arch: "amd64", Computer: "PC-041200", Language: "pt-BR", Region: "pt-BR", Keyboard: "0416:00010416", TimeZone: "SA Western Standard Time", Edition: "Windows 11 Pro",
		Account: "suporte", Password: `a<b&"c'`}
}

// valores lê o XML inteiro (um erro de forma reprova) e devolve os textos de cada elemento, pelo caminho desde o "settings".
func valores(t *testing.T, doc []byte) map[string][]string {
	t.Helper()
	d := xml.NewDecoder(bytes.NewReader(doc))
	out := map[string][]string{}
	var pilha []string
	for {
		tk, err := d.Token()
		if errors.Is(err, io.EOF) {
			return out
		}
		if err != nil {
			t.Fatalf("XML malformado: %v\n%s", err, doc)
		}
		switch v := tk.(type) {
		case xml.StartElement:
			nome := v.Name.Local
			for _, a := range v.Attr {
				if a.Name.Local == "pass" || nome == "component" && a.Name.Local == "name" {
					nome = strings.TrimPrefix(a.Value, "Microsoft-Windows-")
				}
			}
			pilha = append(pilha, nome)
		case xml.EndElement:
			pilha = pilha[:len(pilha)-1]
		case xml.CharData:
			if s := strings.TrimSpace(string(v)); s != "" {
				p := strings.Join(pilha[1:], "/")
				out[p] = append(out[p], s)
			}
		}
	}
}

func TestRespostaDoInstalador(t *testing.T) {
	a := resposta()
	doc, err := a.XML()
	if err != nil {
		t.Fatal(err)
	}
	v := valores(t, doc)
	for caminho, quer := range map[string]string{
		"windowsPE/International-Core-WinPE/SetupUILanguage/UILanguage":                 "pt-BR",
		"windowsPE/International-Core-WinPE/InputLocale":                                "0416:00010416",
		"windowsPE/Setup/ImageInstall/OSImage/InstallFrom/MetaData/Value":               "Windows 11 Pro",
		"specialize/Shell-Setup/ComputerName":                                           "PC-041200",
		"specialize/Shell-Setup/TimeZone":                                               "SA Western Standard Time",
		"oobeSystem/Shell-Setup/UserAccounts/LocalAccounts/LocalAccount/Name":           "suporte",
		"oobeSystem/Shell-Setup/UserAccounts/LocalAccounts/LocalAccount/Password/Value": `a<b&"c'`,
	} {
		if g := strings.Join(v[caminho], "|"); g != quer {
			t.Errorf("%s = %q, quero %q", caminho, g, quer)
		}
	}
	// Sem o pedido, nada diz o que fazer com o disco: o instalador pergunta.
	for _, proibido := range []string{"DiskConfiguration", "WillWipeDisk", "InstallTo", "<Key>W", "RunSynchronous"} {
		if bytes.Contains(doc, []byte(proibido)) {
			t.Errorf("a resposta sem apagar o disco tem %q", proibido)
		}
	}

	a.WipeDisk0, a.Key = true, "W269N-WFGWX-YVC9B-4J6C9-T83GX"
	if doc, err = a.XML(); err != nil {
		t.Fatal(err)
	}
	v = valores(t, doc)
	if g := strings.Join(v["windowsPE/Setup/DiskConfiguration/Disk/DiskID"], "|") + "/" + strings.Join(v["windowsPE/Setup/ImageInstall/OSImage/InstallTo/PartitionID"], "|"); g != "0/3" {
		t.Errorf("o disco a apagar: %q", g)
	}
	if g := v["windowsPE/Setup/UserData/ProductKey/Key"]; len(g) != 1 || g[0] != a.Key {
		t.Errorf("a chave: %q", g)
	}

	// Sem conta, o instalador pede para criar uma.
	a = resposta()
	a.Account, a.Password = "", ""
	if doc, err = a.XML(); err != nil || bytes.Contains(doc, []byte("LocalAccount")) || bytes.Contains(doc, []byte("HideOnlineAccountScreens")) {
		t.Errorf("sem conta: %v\n%s", err, doc)
	}
}

func TestRespostaRecusaOQueNaoServe(t *testing.T) {
	for nome, muda := range map[string]func(*Answer){
		"arquitetura":         func(a *Answer) { a.Arch = "386" },
		"nome comprido":       func(a *Answer) { a.Computer = "UM-NOME-COMPRIDO-DEMAIS" },
		"nome com espaço":     func(a *Answer) { a.Computer = "PC 1" },
		"idioma":              func(a *Answer) { a.Language = "português" },
		"região":              func(a *Answer) { a.Region = "Brasil" },
		"teclado":             func(a *Answer) { a.Keyboard = "abnt2" },
		"chave":               func(a *Answer) { a.Key = "1234" },
		"conta sem senha":     func(a *Answer) { a.Password = "" },
		"conta do Windows":    func(a *Answer) { a.Account = "Administrador" },
		"conta com espaço":    func(a *Answer) { a.Account = "conta local" },
		"comando comprido":    func(a *Answer) { a.Setup = strings.Repeat("x", 260) },
		"conferência extensa": func(a *Answer) { a.Check = strings.Repeat("x", 260) },
	} {
		a := resposta()
		muda(&a)
		if _, err := a.XML(); err == nil {
			t.Errorf("%s: aceitou", nome)
		}
	}
}

func TestChaveDaEdicao(t *testing.T) {
	for edicao, quer := range map[string]string{"Windows 11 Pro": "W269N", "windows  10 pro": "W269N", "Windows 11 Enterprise LTSC 2024": "M7XTQ", "Windows 11 Home": "", "Windows Server 2022": "", "": ""} {
		if g, ok := KMSKey(edicao); ok != (quer != "") || !strings.HasPrefix(g, quer) {
			t.Errorf("%q: %q %v", edicao, g, ok)
		}
	}
	for ed, k := range kmsKeys {
		if !productKey.MatchString(k) {
			t.Errorf("%s: chave fora do formato", ed)
		}
	}
	if TimeZone("America/Porto_Velho") != "SA Western Standard Time" || TimeZone("Asia/Tokyo") != "" {
		t.Error("fuso errado")
	}
	for _, k := range Keyboards {
		if !keyboardID.MatchString(k.ID) {
			t.Errorf("teclado %q", k.ID)
		}
	}
	for _, l := range Languages {
		if !languageID.MatchString(l.ID) {
			t.Errorf("idioma %q", l.ID)
		}
	}
}

func pacote(t *testing.T, k Kit) map[string]string {
	t.Helper()
	var b bytes.Buffer
	if err := k.Write(&b); err != nil {
		t.Fatal(err)
	}
	return abre(t, b.Bytes())
}

func abre(t *testing.T, dados []byte) map[string]string {
	t.Helper()
	z, err := zip.NewReader(bytes.NewReader(dados), int64(len(dados)))
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, f := range z.File {
		r, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		d, err := io.ReadAll(r)
		if err != nil {
			t.Fatal(err)
		}
		out[f.Name] = string(d)
	}
	return out
}

func deUTF16(t *testing.T, s string) string {
	t.Helper()
	b := []byte(s)
	if len(b) < 2 || len(b)%2 != 0 || b[0] != 0xff || b[1] != 0xfe {
		t.Fatalf("não é UTF-16: %q", s[:min(len(s), 20)])
	}
	var u []uint16
	for i := 2; i < len(b); i += 2 {
		u = append(u, uint16(b[i])|uint16(b[i+1])<<8)
	}
	return string(utf16.Decode(u))
}

func TestPacoteDoPenDrive(t *testing.T) {
	k := Kit{Answer: resposta(), Order: 7, Tombo: "41200", Serial: "ABC1200", Image: "Windows 11 Pro 25H2", Source: `\\arquivos.exemplo.local\iso`, SHA256: strings.Repeat("a", 64), Expiry: "28/12 às 18:00", Until: time.Date(2026, 12, 30, 18, 5, 0, 0, time.UTC), Agent: []byte("msi"), At: time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)}
	k.Answer.WipeDisk0 = true
	f := pacote(t, k)
	if len(f) != 7 || f["patchd/patchd-agente.msi"] != "msi" {
		t.Fatalf("os arquivos: %v", len(f))
	}
	v := valores(t, []byte(f["autounattend.xml"]))
	// A conferência vem antes de tudo, e o comando cabe no limite do instalador.
	for p, arq := range map[string]string{"windowsPE/Setup": "confere.cmd", "specialize/Deployment": "agente.cmd"} {
		c := v[p+"/RunSynchronous/RunSynchronousCommand/Path"]
		if len(c) != 1 || !strings.Contains(c[0], `%d:\patchd\`+arq) || len(c[0]) > 259 {
			t.Errorf("%s: %q", p, c)
		}
	}
	if c := v["oobeSystem/Shell-Setup/FirstLogonCommands/SynchronousCommand/CommandLine"]; len(c) != 1 || !strings.Contains(c[0], `%WINDIR%\Setup\Scripts\patchd.cmd`) {
		t.Errorf("a primeira entrada: %q", c)
	}
	// A identidade que a imagem da casa tiver trazido sai antes de o agente deste computador entrar.
	// O que decide é qualquer um dos três: o agente instalado na imagem sem rede só tem o pedido de entrada guardado.
	for _, x := range []string{") do if exist ", ") do del /f /q "} {
		if s := "for %%f in (" + credential.FileName + " " + credential.BoxKeyFile + " offline-enrollment.json" + x; !strings.Contains(f["patchd/agente.cmd"], s) {
			t.Errorf("a imagem com o agente: falta %q", s)
		}
	}
	if c := f["patchd/agente.cmd"]; !strings.Contains(c, `"%%~dp0patchd.cmd">> "%D%\SetupComplete.cmd"`) || !strings.Contains(c, "/inheritance:r") || strings.Contains(c, "msiexec") {
		t.Errorf("o passo do agente: %s", c)
	}
	if c := f["patchd/no-fim.cmd"]; !strings.Contains(c, `del /f /q "%WINDIR%\Panther\unattend-original.xml"`) || !strings.Contains(c, `msiexec /i "%~dp0patchd-agente.msi" /qn`) || !strings.Contains(c, `del /q "%~dp0patchd-agente.msi"`) || strings.Contains(c, "{{") {
		t.Errorf("o fim: %s", c)
	}
	doc := f["autounattend.xml"]
	if strings.Index(doc, "confere.cmd") > strings.Index(doc, "<DiskConfiguration>") {
		t.Error("a conferência vem depois do disco")
	}
	if c := f["patchd/confere.cmd"]; !strings.Contains(c, "if %errorlevel%==77 exit /b 0") || strings.Contains(c, "{{") || !strings.Contains(c, "goto fica") ||
		!strings.Contains(c, `/v PEFirmwareType 2>nul | find "0x1" >nul && set MODO=bios`) || !strings.Contains(c, "confere.vbs %MODO% %FEITO%") || !strings.Contains(c, `if exist %1\patchd\instalacao.txt set FEITO=feito`) ||
		strings.Contains(c, "drvload") {
		t.Errorf("a conferência: %s", c)
	}
	vbs := deUTF16(t, f["patchd/confere.vbs"])
	for _, q := range []string{`certa = "ABC1200"`, "limite = DateSerial(2026, 12, 30) + TimeSerial(18, 5, 0)", "FROM Win32_ComputerSystemProduct", "FROM Win32_BIOS", "If Not confere Then", "If True Then", "If bios Then Para", "If feito Then", "WScript.Quit 77", "Este não é o computador da ficha 7.", "If internos = 0 Then Para", "If internos > 1 Then Para", "If Not primeiro Then Para", "$WinPEDriver$ na raiz do pen drive"} {
		if !strings.Contains(vbs, q) {
			t.Errorf("a conferência não tem %q", q)
		}
	}
	if strings.Contains(vbs, "{{") || strings.Count(vbs, "\n") != strings.Count(vbs, "\r\n") {
		t.Errorf("a conferência: %s", vbs)
	}
	for nome, d := range f {
		if strings.HasSuffix(nome, ".cmd") || strings.HasSuffix(nome, ".txt") || strings.HasSuffix(nome, ".xml") {
			if strings.Count(d, "\n") != strings.Count(d, "\r\n") {
				t.Errorf("%s tem linha sem CRLF", nome)
			}
		}
		// O que o cmd do instalador lê não pode ter acento: a página de código dele é outra.
		if strings.HasSuffix(nome, ".cmd") {
			for _, r := range d {
				if r > '~' {
					t.Errorf("%s tem %q", nome, r)
				}
			}
		}
	}
	for _, q := range []string{"APAGADO INTEIRO", "ficha nº 7", "série ABC1200", "suporte", k.Answer.Password, "28/12 às 18:00", k.Source, k.SHA256} {
		if !strings.Contains(f["patchd/LEIA-ME.txt"], q) {
			t.Errorf("o LEIA-ME não diz %q", q)
		}
	}

	// O sinal vai num arquivo do curl, e não na linha de comando.
	k.Signal, k.Token, k.CA = "https://patchd.exemplo:8443/api/v1/provision/stage", "patchd_enr_teste", []byte("ca")
	f = pacote(t, k)
	if c := f["patchd/sinal.txt"]; !strings.Contains(c, `header = "Authorization: Bearer patchd_enr_teste"`) || !strings.Contains(c, `url = "https://patchd.exemplo:8443/api/v1/provision/stage"`) || f["patchd/ca.crt"] != "ca" {
		t.Errorf("o sinal: %s", c)
	}
	if c := f["patchd/agente.cmd"]; !strings.Contains(c, `curl.exe -K %1\patchd\sinal.txt --cacert %1\patchd\ca.crt`) || strings.Contains(c, "patchd_enr_") || strings.Contains(c, "{{") {
		t.Errorf("o passo do agente: %s", c)
	}
	k.Signal = `https://x"`
	if err := k.Write(io.Discard); err == nil {
		t.Error("endereço com aspas")
	}
	k.Signal = ""
	// Sem a série não há conferência, e por isso não se apaga nada sem perguntar.
	k.Serial = ""
	if err := k.Write(io.Discard); err == nil {
		t.Error("apagaria o disco sem conferir o computador")
	}
	k.Answer.WipeDisk0 = false
	k.Serial, k.Until = "ABC1200", time.Time{}
	if v := deUTF16(t, pacote(t, k)["patchd/confere.vbs"]); !strings.Contains(v, "If False Then") || !strings.Contains(v, "DateSerial(2999, 1, 1)") {
		t.Errorf("sem apagar e sem prazo: %s", v)
	}
	k.Serial = ""
	if f = pacote(t, k); len(f) != 5 || strings.Contains(f["autounattend.xml"], "confere") {
		t.Errorf("sem série: %d arquivos", len(f))
	}
	for _, s := range []string{`A"B`, "A&B", "%PATH%", "A=B", "SÉRIE", "A\nB", "A)B"} {
		k.Serial = s
		if err := k.Write(io.Discard); err == nil {
			t.Errorf("aceitou a série %q dentro do .cmd", s)
		}
	}
	k.Serial, k.Agent = "ABC1200", nil
	if err := k.Write(io.Discard); err == nil {
		t.Error("pacote sem o agente")
	}
}

// Para o scripts/antivirus.sh: os arquivos do pen drive, soltos numa pasta.
// O confere.cmd confere primeiro o tamanho de cada arquivo que o instalador vai usar. Quem o roda de verdade é o TestConferenciaDecideQuemSegue, no Windows.
func TestPenDriveInteiroNoWindows(t *testing.T) {
	com := Kit{Answer: resposta(), Order: 7, Tombo: "41200", Serial: "ABC1200", Image: "Windows 11", Agent: []byte("um agente"), Domain: "exemplo.local", Join: arquivoDoDjoin("PC-041200", "exemplo.local")}
	com.Answer.Computer = "PC-041200"
	propria := com
	propria.Own, propria.Answer.Index, propria.Serial = true, 1, ""
	for _, k := range []Kit{com, propria} {
		p := pacote(t, k)
		c := p["patchd/confere.cmd"]
		for n, d := range p {
			linha := fmt.Sprintf(`for %%%%f in (%%1\%s) do if not "%%%%~zf"=="%d" set RUIM=`, strings.ReplaceAll(n, "/", `\`), len(d))
			// O do domínio sai do pen drive depois de usado; o LEIA-ME é para as pessoas; e os dois da conferência não conferem a si mesmos.
			fora := slices.Contains([]string{"patchd/dominio.txt", "patchd/LEIA-ME.txt", "patchd/confere.cmd", "patchd/confere.vbs"}, n)
			if strings.Contains(c, linha) == fora {
				t.Errorf("%s: conferido=%v", n, !fora)
			}
		}
		if i, j := strings.Index(c, "goto parou"), strings.Index(c, "cscript"); i < 0 || j < i || !strings.Contains(c, "\r\n:parou\r\n") || strings.Contains(c, "{{") {
			t.Errorf("a ordem:\n%s", c)
		}
	}
}

func TestPenDriveParaOsAntivirus(t *testing.T) {
	dir := os.Getenv("PATCHD_TEST_PENDRIVE")
	if dir == "" {
		t.Skip("PATCHD_TEST_PENDRIVE não definido: é do scripts/antivirus.sh")
	}
	k := Kit{Answer: resposta(), Order: 7, Tombo: "41200", Serial: "ABC1200", Image: "Windows 11 Pro", Agent: []byte("o .msi passa à parte"), At: time.Now(), Until: time.Now().Add(72 * time.Hour),
		Signal: "https://patchd.exemplo/api/v1/provision/stage", Token: "patchd_enr_exemplo", CA: []byte("ca"), Domain: "exemplo.local", Join: arquivoDoDjoin(resposta().Computer, "exemplo.local")}
	k.Answer.WipeDisk0 = true
	tudo := pacote(t, k)
	var varios bytes.Buffer
	if err := bancada().Write(&varios, func(int) ([]byte, error) { return []byte("o .msi passa à parte"), nil }); err != nil {
		t.Fatal(err)
	}
	for nome, d := range abre(t, varios.Bytes()) {
		tudo["varios/"+nome] = d
	}
	// A imagem da casa: o aplica.cmd particiona o disco, e é o que mais se parece com o que um antivírus procura.
	for nome, apaga := range map[string]bool{"casa/": true, "casa-escolhe/": false} {
		k.Own, k.Answer.Index, k.Answer.WipeDisk0 = true, 1, apaga
		for arq, d := range pacote(t, k) {
			tudo[nome+arq] = d
		}
	}
	for nome, d := range pacoteISO(t, Boot{Server: "https://patchd.exemplo"}) {
		tudo["iso/"+nome] = d
	}
	for nome, d := range tudo {
		p := filepath.Join(dir, "windows", filepath.FromSlash(nome))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(d), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

// arquivoDoDjoin imita o que o djoin grava: base64 em UTF-16, com os nomes em UTF-16 no meio de outros dados.
func arquivoDoDjoin(computador, dominio string) []byte {
	raw := bytes.Repeat([]byte{1, 0x10, 8, 0}, 40)
	for _, s := range []string{dominio, computador, "senha-ficticia"} {
		raw = append(append(raw, utf16le(s)[2:]...), 0, 0)
	}
	return append(utf16le(base64.StdEncoding.EncodeToString(raw)), 0, 0)
}

func TestEntradaNoDominio(t *testing.T) {
	for _, c := range []struct {
		dominio, ou string
		serve       bool
	}{
		{"", "", true}, {"exemplo.local", "", true}, {"ad.exemplo.local", "OU=Computadores,DC=exemplo,DC=local", true}, {"exemplo.local", "OU=Sala São João,DC=exemplo,DC=local", true},
		{"", "OU=X", false}, {"EXEMPLO", "", false}, {"exemplo", "", false}, {"Exemplo.local", "", false}, {"exemplo.local & del", "", false}, {"-a.local", "", false},
		{"exemplo.local", "Computadores", false}, {"exemplo.local", `OU=X" & del`, false}, {"exemplo.local", "OU=%PATH%", false}, {"exemplo.local", "OU=X,", false},
	} {
		if err := CheckDomain(c.dominio, c.ou); (err == nil) != c.serve {
			t.Errorf("%q %q: %v", c.dominio, c.ou, err)
		}
	}
	if s := JoinCommand("exemplo.local", "", "PC-041200"); s != "djoin /provision /domain exemplo.local /machine PC-041200 /reuse /savefile PC-041200.txt" {
		t.Error(s)
	}
	if s := JoinCommand("exemplo.local", "OU=Sala 1,DC=exemplo,DC=local", "PC-1"); !strings.Contains(s, `/machineou "OU=Sala 1,DC=exemplo,DC=local" /reuse`) {
		t.Error(s)
	}
	bom := arquivoDoDjoin("PC-041200", "exemplo.local")
	semUTF16 := []byte(deUTF16(t, string(bom[:len(bom)-2])) + "\r\n")
	for nome, c := range map[string]struct {
		dados               []byte
		computador, dominio string
		erro                string
	}{
		"o que o djoin grava": {bom, "PC-041200", "exemplo.local", ""}, "em maiúsculas": {bom, "pc-041200", "EXEMPLO.LOCAL", ""}, "salvo de novo em texto comum": {semUTF16, "PC-041200", "exemplo.local", ""},
		"o começo de outro nome": {bom, "PC-04120", "exemplo.local", "de outro computador"}, "outro domínio": {bom, "PC-041200", "outro.local", "de outro domínio"},
		"vazio": {nil, "PC-041200", "exemplo.local", "não é o que o djoin grava"}, "texto": {[]byte("isto não é base64"), "PC-041200", "exemplo.local", "não é o que o djoin grava"},
		"só a marca": {[]byte{0xff, 0xfe}, "PC-041200", "", "não é o que o djoin grava"}, "ímpar": {bom[:41], "PC-041200", "", "não é o que o djoin grava"},
		"grande": {bytes.Repeat([]byte("A"), MaxJoinFile+1), "PC-041200", "", "grande demais"},
	} {
		if err := CheckJoinFile(c.dados, c.computador, c.dominio); (err == nil) != (c.erro == "") || err != nil && !strings.Contains(err.Error(), c.erro) {
			t.Errorf("%s: %v", nome, err)
		}
	}

	k := Kit{Answer: resposta(), Order: 7, Serial: "ABC1200", Image: "Windows 11 Pro", Agent: []byte("msi"), At: time.Now(), Domain: "exemplo.local"}
	if f := pacote(t, k); f["patchd/dominio.txt"] != "" || strings.Contains(f["patchd/agente.cmd"]+f["patchd/no-fim.cmd"], "djoin") || strings.Contains(f["patchd/no-fim.cmd"], "nltest") {
		t.Error("sem o arquivo, o pen drive mexe no domínio")
	}
	k.Join = arquivoDoDjoin(k.Answer.Computer, k.Domain)
	f := pacote(t, k)
	c := f["patchd/agente.cmd"]
	if f["patchd/dominio.txt"] != string(k.Join) || !strings.Contains(c, `djoin.exe /requestodj /loadfile %1\patchd\dominio.txt /windowspath %WINDIR% /localos`) ||
		!strings.Contains(c, `(del /f /q %1\patchd\dominio.txt`) || strings.Index(c, "djoin.exe") < strings.Index(c, "SetupComplete.cmd") || strings.Contains(c, "{{") {
		t.Errorf("a entrada no domínio: %s", c)
	}
	// A troca da senha não depende do agente: vem antes de tudo o que pode encerrar o script.
	if c := f["patchd/no-fim.cmd"]; !strings.Contains(c, "nltest.exe /sc_change_pwd:exemplo.local") || strings.Index(c, "nltest") > strings.Index(c, "if not exist") || strings.Contains(c, "{{") {
		t.Errorf("a troca da senha: %s", c)
	}
	if !strings.Contains(f["patchd/LEIA-ME.txt"], "domínio exemplo.local") || !strings.Contains(f["patchd/LEIA-ME.txt"], `.\suporte`) || strings.Contains(f["autounattend.xml"], "AccountData") {
		t.Error("o LEIA-ME não diz o domínio, ou o arquivo foi para a resposta, que fica no disco")
	}
	k.Join = arquivoDoDjoin("OUTRO-PC", k.Domain)
	if err := k.Write(io.Discard); err == nil {
		t.Error("o arquivo de outro computador")
	}
}

// Com a imagem da casa, quem a põe no disco é o aplica.cmd, e não o instalador: ele desiste de imagem capturada. A resposta da raiz só chama a conferência; a da
// ficha vai para o disco. Com a imagem da Microsoft, nada disso existe.
func TestImagemDaCasaVaiPeloDISM(t *testing.T) {
	marca := regexp.MustCompile(`\{\{|\}\}|[^\r]\n`)
	for _, c := range []struct {
		serie string
		apaga bool
	}{{"ABC1200", true}, {"ABC1200", false}, {"", false}} {
		k := Kit{Answer: resposta(), Order: 7, Tombo: "41200", Serial: c.serie, Image: "Windows 11 da casa", Own: true, Agent: []byte("msi")}
		k.Answer.Index, k.Answer.WipeDisk0 = 2, c.apaga
		if c.serie == "" {
			k.Answer.Key, _ = KMSKey("Windows 11 Pro")
		}
		f := pacote(t, k)
		cmd, vbs, aplica := f["patchd/confere.cmd"], deUTF16(t, f["patchd/confere.vbs"]), f["patchd/aplica.cmd"]
		if s := marca.FindString(cmd + vbs + aplica); s != "" {
			t.Errorf("%+v: sobrou %q", c, s)
		}
		if !strings.Contains(cmd, `call %1\patchd\aplica.cmd %1 %DISCO%`) || strings.Contains(cmd, "77 exit /b 0") {
			t.Errorf("%+v: a conferência não passa para o aplica.cmd:\n%s", c, cmd)
		}
		// Quem não deixou apagar sem perguntar escolhe o disco, e confirma.
		if escolhe := strings.Contains(vbs, "InputBox(") && strings.Contains(vbs, "WScript.Quit 100 + CInt(resposta)"); escolhe == c.apaga {
			t.Errorf("%+v: escolher o disco: %v", c, escolhe)
		}
		// Nada é apagado antes de a imagem abrir; e nada segue depois de um erro.
		ordem := []string{"/Get-ImageInfo", "/Index:2 >nul || goto semindice", "select disk %2", "diskpart /s %RECEITA% > %RECEITA%.log 2>&1 || (type %RECEITA%.log & goto falhou)", "/Apply-Image", "/Index:2 /ApplyDir:W:\\ || goto falhou",
			`resposta.xml W:\Windows\Panther\unattend.xml >nul || goto falhou`, "/f UEFI || goto falhou", "wpeutil reboot"}
		at := 0
		for _, s := range ordem {
			j := strings.Index(aplica[at:], s)
			if j < 0 {
				t.Fatalf("%+v: falta %q, ou está fora de ordem", c, s)
			}
			at += j
		}
		raiz, ficha := f["autounattend.xml"], f["patchd/resposta.xml"]
		if v := valores(t, []byte(raiz)); len(v["windowsPE/Setup/RunSynchronous/RunSynchronousCommand/Path"]) != 1 || strings.Contains(raiz, "DiskConfiguration") || strings.Contains(raiz, "ImageInstall") ||
			strings.Contains(raiz, k.Answer.Password) || strings.Contains(raiz, "specialize") {
			t.Errorf("%+v: a resposta da raiz só chama a conferência:\n%s", c, raiz)
		}
		v := valores(t, []byte(ficha))
		if strings.Contains(ficha, "windowsPE") || len(v["specialize/Shell-Setup/ComputerName"]) != 1 || len(v["oobeSystem/Shell-Setup/UserAccounts/LocalAccounts/LocalAccount/Name"]) != 1 ||
			len(v["specialize/Deployment/RunSynchronous/RunSynchronousCommand/Path"]) != 1 {
			t.Errorf("%+v: a resposta da ficha:\n%s", c, ficha)
		}
		if g := v["specialize/Shell-Setup/ProductKey"]; (k.Answer.Key != "") != (len(g) == 1) {
			t.Errorf("%+v: a chave: %q", c, g)
		}
		if l := f["patchd/LEIA-ME.txt"]; !strings.Contains(l, k.Answer.Password) || !strings.Contains(l, map[bool]string{true: "sem perguntar", false: "não dá para escolher só uma partição"}[c.apaga]) {
			t.Errorf("%+v: o LEIA-ME:\n%s", c, l)
		}
	}
	k := Kit{Answer: resposta(), Order: 7, Tombo: "41200", Serial: "ABC1200", Image: "Windows 11 Pro", Agent: []byte("msi")}
	f := pacote(t, k)
	if _, tem := f["patchd/aplica.cmd"]; tem || f["patchd/resposta.xml"] != "" || !strings.Contains(f["patchd/confere.cmd"], "77 exit /b 0") || strings.Contains(deUTF16(t, f["patchd/confere.vbs"]), "InputBox") {
		t.Error("com a imagem da Microsoft, quem segue é o instalador")
	}
}

// Antes de apagar sem perguntar, o pen drive escreve nele mesmo que vai fazer isso; na partida seguinte, quem decide é uma pessoa. O TestConferenciaDecideQuemSegue roda o
// arquivo no cmd de verdade; aqui se confere a ordem, e que quem escolhe o disco na tela não passa por isso.
func TestApagarSemPerguntarDeixaMarca(t *testing.T) {
	for _, propria := range []bool{false, true} {
		k := Kit{Answer: resposta(), Order: 7, Tombo: "41200", Serial: "ABC1200", Image: "Windows 11", Agent: []byte("msi"), Own: propria}
		segue := "exit /b 0"
		if propria {
			k.Answer.Index, segue = 1, "aplica.cmd"
		}
		if s := pacote(t, k)["patchd/confere.cmd"]; strings.Contains(s, `>> %1\patchd\inicio.txt`) {
			t.Errorf("quem escolhe o disco na tela deixou marca:\n%s", s)
		}
		k.Answer.WipeDisk0 = true
		p := pacote(t, k)
		s := p["patchd/confere.cmd"]
		pergunta, marca, segueEm := strings.Index(s, "cscript"), strings.Index(s, `>> %1\patchd\inicio.txt`), strings.LastIndex(s, segue)
		if pergunta < 0 || marca < pergunta || segueEm < marca {
			t.Errorf("a ordem (%d, %d, %d):\n%s", pergunta, marca, segueEm, s)
		}
		vbs := deUTF16(t, p["patchd/confere.vbs"])
		if i, j := strings.Index(vbs, "If inicio Then"), strings.Index(vbs, "If True Then"); i < 0 || j < i || !strings.Contains(vbs[i:j], "vbDefaultButton2") {
			t.Errorf("a pergunta da segunda vez (%d, %d):\n%s", i, j, vbs)
		}
		if !strings.Contains(vbs, `In Array("")`) {
			t.Error("sem conhecer os discos, a conferência perguntaria sempre")
		}
		k.Disks = []string{"NVMe SAMSUNG MZVL-1", `KING"STON & <x> %1 {{SERIE}}`}
		if vbs = deUTF16(t, pacote(t, k)["patchd/confere.vbs"]); !strings.Contains(vbs, `In Array("NVMe SAMSUNG MZVL-1", "KINGSTON  x 1 SERIE")`) || !strings.Contains(vbs, "O conhecido: NVMe SAMSUNG MZVL-1; KINGSTON") {
			t.Errorf("os discos conhecidos:\n%s", vbs)
		}
	}
}
