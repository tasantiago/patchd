package devclass

import (
	"cmp"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/tasantiago/patchd/internal/protocol"
)

// Kind: o tipo do equipamento.
type Kind string

const (
	Unknown  Kind = ""
	Windows  Kind = "windows"
	Linux    Kind = "linux"
	Mac      Kind = "mac"
	Apple    Kind = "apple"      // Apple sem mais sinal: Mac, iPhone ou iPad
	Computer Kind = "computador" // computador, sistema não identificado
	Printer  Kind = "impressora"
	AP       Kind = "ap"
	Network  Kind = "rede" // switch, roteador, firewall ou AP (sem mais sinal)
	Camera   Kind = "camera"
	Phone    Kind = "telefone" // telefone IP
	Mobile   Kind = "celular"  // celular ou tablet
)

// Kinds: todos, na ordem dos filtros do painel.
var Kinds = []Kind{Windows, Linux, Mac, Apple, Computer, Printer, AP, Network, Camera, Phone, Mobile, Unknown}

// Label: o nome do tipo no painel.
func Label(k Kind) string {
	switch k {
	case Windows:
		return "Computador Windows"
	case Linux:
		return "Linux / Unix"
	case Mac:
		return "Mac"
	case Apple:
		return "Apple (Mac, iPhone ou iPad)"
	case Computer:
		return "Computador (sistema não identificado)"
	case Printer:
		return "Impressora"
	case AP:
		return "Access point (Wi-Fi)"
	case Network:
		return "Equipamento de rede (switch, roteador ou AP)"
	case Camera:
		return "Câmera ou gravador"
	case Phone:
		return "Telefone IP"
	case Mobile:
		return "Celular ou tablet"
	}
	return "Não identificado"
}

// Valid: o tipo é conhecido (para a etiqueta manual).
func Valid(k Kind) bool { return slices.Contains(Kinds, k) }

// Installable: o agente do patchd faz sentido nesse tipo. Impressora, rede, câmera, telefone e
// celular saem da lista de instalação; o não identificado fica (pode ser uma estação com o
// firewall fechado).
func Installable(k Kind) bool {
	switch k {
	case Printer, AP, Network, Camera, Phone, Mobile:
		return false
	}
	return true
}

// Input: o que se sabe do endereço.
type Input struct {
	MAC      string
	Name     string // DNS reverso
	Ports    []int
	Banners  map[string]string // ssh, telnet, http, https, cert
	Services []string          // tipos anunciados no mDNS (_ipp._tcp...)
	Model    string            // o modelo anunciado no mDNS (_device-info)
	NetBIOS  string
	TTL      int // o da resposta ao ping com o sistema ligado; 0: não se sabe
}

// Result: o palpite.
type Result struct {
	Kind       Kind
	Vendor     string   // o fabricante pelo MAC
	Detail     string   // o que se leu do próprio equipamento (o sistema, o modelo)
	Reasons    []string // por que este tipo
	Confidence string   // alta, média, baixa ou "" (não identificado)
}

// Label: o tipo, para o painel.
func (r Result) Label() string { return Label(r.Kind) }

// Installable: o tipo aceita o agente.
func (r Result) Installable() bool { return Installable(r.Kind) }

type evidence struct {
	kind   Kind
	weight int
	reason string
}

// Os fabricantes por tipo (o nome do IEEE, em minúsculas, contém um destes). A ordem importa
// só para o motivo; um fabricante de vários tipos (HP, Samsung, Huawei) não está aqui.
var vendorKinds = []struct {
	kind  Kind
	words []string
}{
	{AP, []string{"ubiquiti", "ruckus", "aerohive", "cambium", "meraki", "aruba"}},
	{Network, []string{"3com", "h3c", "cisco", "mikrotik", "routerboard", "tp-link", "d-link", "juniper", "fortinet", "extreme networks",
		"netgear", "zyxel", "allied telesis", "edgecore", "edge-core", "ruijie", "datacom", "furukawa", "mercusys", "tenda", "linksys",
		"brocade", "arista", "palo alto", "sonicwall", "watchguard", "sophos", "enterasys", "nortel", "alcatel-lucent enterprise",
		"hewlett packard enterprise", "procurve"}},
	{Printer, []string{"brother", "seiko epson", "lexmark", "ricoh", "kyocera", "xerox", "canon", "konica", "zebra technologies",
		"oki data", "oki electric", "toshiba tec", "pantum", "sharp corporation", "elgin"}},
	{Camera, []string{"hikvision", "dahua", "axis communications", "uniview", "hanwha", "vivotek", "mobotix"}},
	{Phone, []string{"yealink", "polycom", "grandstream", "avaya", "snom", "fanvil", "mitel", "khomp"}},
	{Mobile, []string{"xiaomi", "motorola mobility", "oneplus", "oppo", "vivo mobile", "realme", "huawei device", "honor device"}},
	{Computer, []string{"dell", "lenovo", "intel corporate", "asustek", "giga-byte", "micro-star", "acer", "positivo", "vmware",
		"parallels", "xensource", "microsoft", "realtek", "super micro", "fujitsu", "toshiba client"}},
}

var (
	reMacModel    = regexp.MustCompile(`(?i)^(macbook|imac|macmini|macpro|macstudio|mac\d)`)
	reIOSModel    = regexp.MustCompile(`(?i)^(iphone|ipad|ipod)`)
	reLinuxSSH    = regexp.MustCompile(`(?i)(ubuntu|debian|raspbian|el\d|red ?hat|centos|fedora|suse|alpine|freebsd|openbsd|netbsd|arch)`)
	reNetSSH      = regexp.MustCompile(`(?i)(cisco|comware|h3c|huawei|romsshell|mocana|lancom|rosssh|fortissh|netscreen|zyxel|allegro|3com|hpe?-|procurve|ubnt|edgeos)`)
	rePrinterText = regexp.MustCompile(`(?i)(laserjet|officejet|deskjet|pagewide|designjet|brother|epson|kyocera|ricoh|lexmark|xerox|canon|imagerunner|konica|bizhub|samsung (m|c|x)|printer|impressora|jetdirect|web ?image monitor|embedded web server|syncthru|pantum)`)
	reAPText      = regexp.MustCompile(`(?i)(wireless|access ?point|\bwlan\b|\bwap\d|\bap ?\d|unifi|aruba|\bmesh\b|airmax|airos|omada|instant on)`)
	reSwitchText  = regexp.MustCompile(`(?i)(switch|baseline|officeconnect|catalyst|procurve|comware|routeros|mikrotik|edgeswitch|fortigate|firewall|router|roteador|gateway)`)
	reCameraText  = regexp.MustCompile(`(?i)(hikvision|dahua|ip camera|ipcam|network camera|webcam|\bdvr\b|\bnvr\b|axis|intelbras vip)`)
	reWindowsText = regexp.MustCompile(`(?i)(microsoft-iis|microsoft-httpapi|windows)`)
	reNameAP      = regexp.MustCompile(`(?i)(^|[-_.])(ap|wap|wifi|wlan)[-_]?\d*([-_.]|$)`)
	reNamePrinter = regexp.MustCompile(`(?i)(^|[-_.])(imp|impressora|prn|printer|mfp)[-_]?\d*([-_.]|$)`)
	reNameSwitch  = regexp.MustCompile(`(?i)(^|[-_.])(sw|switch|rt|router|fw)[-_]?\d*([-_.]|$)`)
)

// Classify dá o palpite.
func Classify(in Input) Result {
	r := Result{Vendor: Vendor(in.MAC)}
	var ev []evidence
	add := func(k Kind, w int, format string, a ...any) {
		ev = append(ev, evidence{k, w, fmt.Sprintf(format, a...)})
	}

	// O que o próprio equipamento diz (o mais forte).
	if m := strings.TrimSpace(in.Model); m != "" {
		switch {
		case reMacModel.MatchString(m):
			add(Mac, 8, "anuncia o modelo %s (mDNS)", m)
			r.Detail = m
		case reIOSModel.MatchString(m):
			add(Mobile, 8, "anuncia o modelo %s (mDNS)", m)
			r.Detail = m
		}
	}
	for _, s := range in.Services {
		switch s {
		case "_ipp._tcp", "_ipps._tcp", "_printer._tcp", "_pdl-datastream._tcp", "_scanner._tcp", "_uscan._tcp":
			add(Printer, 7, "anuncia impressão na rede (%s)", s)
		case "_ssh._tcp", "_sftp-ssh._tcp":
			add(Linux, 1, "anuncia SSH (%s)", s)
		case "_smb._tcp", "_afpovertcp._tcp":
			add(Computer, 1, "anuncia compartilhamento de arquivos (%s)", s)
		case "_airplay._tcp", "_raop._tcp", "_companion-link._tcp":
			add(Apple, 2, "anuncia serviço da Apple (%s)", s)
		}
	}
	if b := in.Banners["ssh"]; b != "" {
		switch {
		case strings.Contains(strings.ToLower(b), "for_windows"):
			add(Windows, 7, "o SSH se apresenta como do Windows (%s)", b)
			r.Detail = b
		case reNetSSH.MatchString(b):
			add(Network, 6, "o SSH é de equipamento de rede (%s)", b)
			r.Detail = b
		case reLinuxSSH.MatchString(b):
			add(Linux, 7, "o SSH diz o sistema (%s)", b)
			r.Detail = b
		case strings.Contains(strings.ToLower(b), "dropbear"):
			add(Network, 3, "SSH de equipamento embarcado (%s)", b)
		default:
			add(Linux, 2, "atende SSH (%s)", b)
		}
	}
	if b := in.Banners["telnet"]; b != "" {
		textKinds(b, "o telnet se apresenta", add, &r)
	}
	for _, key := range []string{"http", "https", "cert"} {
		if b := in.Banners[key]; b != "" {
			what := map[string]string{"http": "a página web", "https": "a página web (HTTPS)", "cert": "o certificado HTTPS"}[key]
			textKinds(b, what+" diz", add, &r)
		}
	}
	if in.NetBIOS != "" {
		add(Windows, 4, "responde pelo NetBIOS como %s", in.NetBIOS)
	}

	// As portas.
	has := func(p int) bool { return slices.Contains(in.Ports, p) }
	switch {
	case has(135) || has(3389):
		add(Windows, 5, "portas do Windows abertas (%s)", portsText(in.Ports, 135, 3389, 445))
	case has(5985) || has(5986):
		add(Windows, 4, "WinRM aberto")
	case has(445):
		add(Windows, 3, "compartilhamento de arquivos (445) aberto")
	}
	if has(9100) {
		add(Printer, 6, "porta de impressão 9100 (JetDirect) aberta")
	}
	if has(631) || has(515) {
		add(Printer, 2, "porta de impressão aberta (%s)", portsText(in.Ports, 631, 515))
	}
	if has(62078) {
		add(Mobile, 7, "porta de sincronização do iPhone/iPad (62078) aberta")
	}
	if has(548) {
		add(Mac, 4, "compartilhamento da Apple (548, AFP) aberto")
	}
	if has(5900) {
		add(Mac, 1, "compartilhamento de tela (5900) aberto")
	}
	if has(554) {
		add(Camera, 4, "porta de vídeo RTSP (554) aberta")
	}
	if has(23) {
		add(Network, 3, "telnet (23) aberto, comum em equipamento de rede")
	}
	if has(22) && in.Banners["ssh"] == "" {
		add(Linux, 2, "SSH (22) aberto")
	}
	if (has(80) || has(443)) && len(ev) == 0 {
		add(Network, 1, "só a interface web (80/443) responde")
	}

	// O fabricante.
	vendor := strings.ToLower(r.Vendor)
	switch {
	case r.Vendor == "":
		if strings.HasPrefix(Prefix(in.MAC), "525400") {
			add(Computer, 3, "MAC de máquina virtual (KVM/QEMU)")
		} else if Randomized(in.MAC) {
			add(Mobile, 3, "MAC aleatório (privacidade do Wi-Fi): celular, tablet ou notebook")
		}
	case strings.Contains(vendor, "apple"):
		add(Apple, 3, "fabricante Apple")
	default:
		for _, vk := range vendorKinds {
			if slices.ContainsFunc(vk.words, func(w string) bool { return strings.Contains(vendor, w) }) {
				w := 4
				if vk.kind == Computer {
					w = 2
				}
				add(vk.kind, w, "fabricante %s", r.Vendor)
				break
			}
		}
	}

	// O ping. O TTL do Windows é quase só dele; o do Linux é também o de celular, TV e câmera, e só confirma o que já se sabe.
	some := func(kinds ...Kind) bool {
		return slices.ContainsFunc(ev, func(e evidence) bool { return slices.Contains(kinds, e.kind) })
	}
	switch {
	case in.TTL >= protocol.TTLCard:
	case in.TTL > protocol.TTLWindows:
		add(Windows, 3, "responde ao ping como o Windows (TTL %d)", in.TTL)
	case in.TTL > protocol.TTLUnix && some(Mac, Apple):
		add(Apple, 1, "responde ao ping como o macOS (TTL %d)", in.TTL)
	case in.TTL > protocol.TTLUnix && some(Windows): // a 445 aberta é do Samba
		add(Linux, 8, "responde ao ping como o Linux (TTL %d), e não como o Windows", in.TTL)
	case in.TTL > protocol.TTLUnix && some(Computer, Linux):
		add(Linux, 1, "responde ao ping como o Linux (TTL %d)", in.TTL)
	}

	// O nome (DNS reverso), fraco: depende do padrão da instituição.
	if n := in.Name; n != "" {
		first, _, _ := strings.Cut(n, ".")
		switch {
		case reNameAP.MatchString(first):
			add(AP, 2, "o nome %s parece de access point", first)
		case reNamePrinter.MatchString(first):
			add(Printer, 2, "o nome %s parece de impressora", first)
		case reNameSwitch.MatchString(first):
			add(Network, 2, "o nome %s parece de equipamento de rede", first)
		}
	}

	return decide(r, ev)
}

// textKinds procura o tipo num texto que o equipamento mandou (telnet, título da página,
// certificado).
func textKinds(text, what string, add func(Kind, int, string, ...any), r *Result) {
	t := strings.TrimSpace(text)
	matched := true
	switch {
	case rePrinterText.MatchString(t):
		add(Printer, 7, "%s %q", what, t)
	case reCameraText.MatchString(t):
		add(Camera, 7, "%s %q", what, t)
	case reAPText.MatchString(t):
		add(AP, 7, "%s %q", what, t)
	case reSwitchText.MatchString(t):
		add(Network, 6, "%s %q", what, t)
	case reWindowsText.MatchString(t):
		add(Windows, 3, "%s %q", what, t)
	default:
		matched = false
	}
	if matched && r.Detail == "" {
		r.Detail = t
	}
}

func portsText(ports []int, want ...int) string {
	var s []string
	for _, p := range want {
		if slices.Contains(ports, p) {
			s = append(s, fmt.Sprint(p))
		}
	}
	return strings.Join(s, ", ")
}

// decide soma os pesos por tipo. Rede e AP se ajudam (o AP é um equipamento de rede), e o
// computador genérico cede ao sistema quando há (Dell com portas do Windows: Windows).
func decide(r Result, ev []evidence) Result {
	if len(ev) == 0 {
		return r
	}
	score := map[Kind]int{}
	for _, e := range ev {
		score[e.kind] += e.weight
	}
	if score[AP] > 0 && score[Network] > 0 {
		score[AP] += score[Network]
	}
	for _, os := range []Kind{Windows, Linux, Mac} {
		if score[os] > 0 && score[Computer] > 0 {
			score[os] += score[Computer]
		}
	}
	if score[Apple] > 0 {
		for _, k := range []Kind{Mac, Mobile} {
			if score[k] > 0 {
				score[k] += score[Apple]
			}
		}
	}
	best := Unknown
	for _, k := range Kinds {
		if k != Unknown && score[k] > score[best] {
			best = k
		}
	}
	r.Kind = best
	related := map[Kind][]Kind{AP: {AP, Network}, Windows: {Windows, Computer}, Linux: {Linux, Computer}, Mac: {Mac, Computer, Apple},
		Mobile: {Mobile, Apple}}
	use := related[best]
	if use == nil {
		use = []Kind{best}
	}
	slices.SortStableFunc(ev, func(a, b evidence) int { return cmp.Compare(b.weight, a.weight) })
	for _, e := range ev {
		if slices.Contains(use, e.kind) {
			r.Reasons = append(r.Reasons, e.reason)
		}
	}
	switch s := score[best]; {
	case s >= 8:
		r.Confidence = "alta"
	case s >= 4:
		r.Confidence = "média"
	default:
		r.Confidence = "baixa"
	}
	return r
}
