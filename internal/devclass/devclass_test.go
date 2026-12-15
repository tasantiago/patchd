package devclass

import (
	"strings"
	"testing"
)

func TestFabricante(t *testing.T) {
	for mac, quer := range map[string]string{
		"00:50:04:aa:bb:cc": "3COM",                 // os APs 3Com espalhados pela rede
		"08-00-4E-11-22-33": "3COM EUROPE",          // com hífen e maiúsculas
		"04a9.5911.2233":    "New H3C Technologies", // o fabricante da linha 3Com depois
		"00:15:5d:01:02:03": "Microsoft",            // Hyper-V
		"00:0c:29:01:02:03": "VMware",
		"3c:2e:ff:01:02:03": "Apple",
		"da:a1:19:01:02:03": "", // aleatório
		"zz:zz:zz:01:02:03": "",
		"":                  "",
	} {
		if got := Vendor(mac); got != quer {
			t.Errorf("%q: %q, quer %q", mac, got, quer)
		}
	}
	if !Randomized("da:a1:19:01:02:03") || !Randomized("52:54:00:12:34:56") || Randomized("00:50:04:aa:bb:cc") || Randomized("03:00:00:00:00:01") {
		t.Error("MAC aleatório")
	}
	if n := len(ouiTable()); n < 30000 {
		t.Errorf("só %d fabricantes na tabela", n)
	}
}

func TestPalpites(t *testing.T) {
	for nome, c := range map[string]struct {
		in    Input
		kind  Kind
		conf  string
		razao string
	}{
		"AP 3Com só pelo MAC (agente antigo)":     {Input{MAC: "00:50:04:aa:bb:cc"}, Network, "média", "fabricante 3COM"},
		"AP 3Com pelo título da página":           {Input{MAC: "00:50:04:aa:bb:cc", Ports: []int{80, 23}, Banners: map[string]string{"http": "3Com Wireless 7760 11a/b/g PoE Access Point"}}, AP, "alta", "página web diz"},
		"switch H3C pelo SSH":                     {Input{MAC: "04:a9:59:00:00:01", Ports: []int{22}, Banners: map[string]string{"ssh": "SSH-2.0-Comware-7.1.064"}}, Network, "alta", "SSH é de equipamento de rede"},
		"impressora HP pela porta 9100":           {Input{MAC: "f4:ce:46:00:00:01", Ports: []int{80, 443, 9100, 631}}, Printer, "alta", "9100"},
		"impressora pelo mDNS":                    {Input{Services: []string{"_ipp._tcp"}}, Printer, "média", "anuncia impressão"},
		"impressora Brother só pelo MAC":          {Input{MAC: "00:1b:a9:00:00:01"}, Printer, "média", "fabricante Brother"},
		"Windows Dell":                            {Input{MAC: "f8:bc:12:00:00:01", Ports: []int{135, 445, 3389}, NetBIOS: "PC-EXEMPLO01"}, Windows, "alta", "NetBIOS"},
		"Windows só pela 445":                     {Input{Ports: []int{445}}, Windows, "baixa", "445"},
		"Linux Ubuntu pelo SSH":                   {Input{Ports: []int{22}, Banners: map[string]string{"ssh": "SSH-2.0-OpenSSH_9.6p1 Ubuntu-3ubuntu13.5"}}, Linux, "média", "o SSH diz o sistema"},
		"Mac pelo modelo":                         {Input{MAC: "3c:2e:ff:01:02:03", Model: "MacBookPro18,1", Ports: []int{22, 5900}}, Mac, "alta", "MacBookPro18,1"},
		"iPhone pela porta 62078":                 {Input{MAC: "3c:2e:ff:01:02:03", Ports: []int{62078}}, Mobile, "alta", "62078"},
		"Apple sem mais sinal":                    {Input{MAC: "3c:2e:ff:01:02:03"}, Apple, "baixa", "Apple"},
		"celular com MAC aleatório":               {Input{MAC: "da:a1:19:01:02:03"}, Mobile, "baixa", "aleatório"},
		"VM KVM":                                  {Input{MAC: "52:54:00:12:34:56", Ports: []int{22}}, Linux, "média", "KVM"},
		"câmera Hikvision":                        {Input{MAC: "bc:ad:28:00:00:01", Ports: []int{80, 554}}, Camera, "alta", "RTSP"},
		"AP pelo nome":                            {Input{Name: "ap-2andar-01.exemplo.local"}, AP, "baixa", "parece de access point"},
		"impressora pelo nome":                    {Input{Name: "imp-predio-teste.exemplo.local"}, Printer, "baixa", "parece de impressora"},
		"só interface web":                        {Input{Ports: []int{80}}, Network, "baixa", "interface web"},
		"nada":                                    {Input{}, Unknown, "", ""},
		"Windows com SSH do Windows":              {Input{Ports: []int{22}, Banners: map[string]string{"ssh": "SSH-2.0-OpenSSH_for_Windows_9.5"}}, Windows, "média", "Windows"},
		"telefone Yealink":                        {Input{MAC: "80:5e:c0:00:00:01", Ports: []int{80}}, Phone, "média", "YEALINK"},
		"switch pelo título apesar do fabricante": {Input{MAC: "f4:ce:46:00:00:01", Banners: map[string]string{"http": "HPE OfficeConnect Switch 1820"}}, Network, "média", "OfficeConnect"},
	} {
		r := Classify(c.in)
		if r.Kind != c.kind || r.Confidence != c.conf || (c.razao != "" && !strings.Contains(strings.Join(r.Reasons, " | "), c.razao)) {
			t.Errorf("%s: %q (%s) %v, quer %q (%s) com %q", nome, r.Kind, r.Confidence, r.Reasons, c.kind, c.conf, c.razao)
		}
	}
}

func TestInstalavelERotulos(t *testing.T) {
	for _, k := range Kinds {
		if Label(k) == "" || !Valid(k) {
			t.Errorf("%q sem rótulo", k)
		}
	}
	for k, quer := range map[Kind]bool{Windows: true, Linux: true, Mac: true, Unknown: true, Computer: true, Apple: true,
		Printer: false, AP: false, Network: false, Camera: false, Phone: false, Mobile: false} {
		if Installable(k) != quer {
			t.Errorf("%q instalável=%v", k, !quer)
		}
	}
	if Valid("servidor") {
		t.Error("tipo inventado aceito")
	}
}
