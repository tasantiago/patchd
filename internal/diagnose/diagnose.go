// Package diagnose lê o diagnóstico que o agente mandou (protocol.Diagnosis, só fatos) e diz,
// em português e na ordem do que importa, o que está errado e o que fazer (docs/diagnostico.md).
// É puro: sem banco e sem rede. A regra fica no servidor para mudar sem atualizar o agente.
package diagnose

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/certs"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/protocol"
)

// Níveis de um achado, do pior para o melhor.
const (
	LevelError = "erro"    // explica um chamado, ou vai virar um
	LevelWarn  = "atencao" // vale olhar
	LevelInfo  = "info"    // contexto
	LevelOK    = "ok"      // conferido e bem
)

// Finding é uma conclusão. Do: o próximo passo de quem atende. Fix: a correção rápida que
// resolve (internal/jobs, QuickFix*), quando há uma; vazio: não há.
type Finding struct {
	Level  string
	Area   string
	Title  string
	Detail string
	Do     string
	Fix    string
}

// Correções rápidas sugeridas pelos achados (o catálogo do job correcao).
const (
	FixDNS     = jobs.QuickFixDNS
	FixPrint   = jobs.QuickFixPrint
	FixClock   = jobs.QuickFixClock
	FixService = jobs.QuickFixServices
	// Só no Linux.
	FixPackages = jobs.QuickFixPackages
	FixDomain   = jobs.QuickFixDomainLogin
	FixUnlock   = jobs.QuickFixUnlockAccount
)

// Context é o que o servidor já sabia da máquina e entra na leitura.
type Context struct {
	Now           time.Time
	Disks         []protocol.Disk // do último check-in
	RebootPending bool
	OS            string // windows, linux ou darwin
}

// Limites das regras.
const (
	skewWarn     = 60  // s: o login no domínio (Kerberos) aceita até 5 min
	skewError    = 290 // s
	slowMillis   = 300.0
	slowPing     = 50.0
	uptimeDays   = 14
	diskFreeWarn = 10.0 // %
	diskFreeErr  = 5.0
	diskMinGB    = 5
	queueMinutes = 15
	cpuHigh      = 85.0
	memHigh      = 90.0
	procHigh     = 40.0
	batteryBad   = 50
	batteryWarn  = 70
	wearWarn     = 90
	tempWarn     = 65
	wifiWeak     = 40
	passwordSoon = 3 * 24 * time.Hour
	certSoon     = 30 * 24 * time.Hour
)

// importantServices: os serviços do Windows cuja parada, sozinha, explica um chamado, e o que
// quem usa a máquina sente.
var importantServices = map[string]string{
	"spooler": "não imprime", "dhcp": "fica sem endereço de rede", "dnscache": "a rede falha ou demora para achar os nomes",
	"lanmanworkstation": "não abre pastas da rede", "lanmanserver": "as pastas compartilhadas por ela não abrem",
	"netlogon": "o login no domínio falha", "eventlog": "o Windows não registra eventos",
	"w32time": "o relógio sai do lugar", "windefend": "fica sem o antivírus do Windows",
	"mpssvc": "fica sem o firewall do Windows", "winmgmt": "as ferramentas de gestão falham", "audiosrv": "fica sem som",
	"themes": "o visual do Windows fica quebrado", "profsvc": "ninguém consegue entrar", "nlasvc": "o Windows diz que não há internet",
	"wlansvc": "fica sem Wi-Fi",
}

// quietExit: códigos de saída de serviço que não são falha: 0 (parou direito; é o normal dos
// que iniciam por gatilho) e 1077 (não foi preciso iniciar desde o boot).
func quietExit(code int64) bool { return code == 0 || code == 1077 }

// Judge devolve os achados, os piores primeiro.
func Judge(d protocol.Diagnosis, c Context) []Finding {
	var out []Finding
	add := func(level, area, title, detail, do string, fix ...string) {
		f := Finding{Level: level, Area: area, Title: title, Detail: detail, Do: do}
		if len(fix) > 0 {
			f.Fix = fix[0]
		}
		out = append(out, f)
	}
	judgeNetwork(d, c, add)
	judgeServer(d, add)
	judgeDomain(d, add)
	judgeAccounts(d, c, add)
	judgeCerts(d, c, add)
	judgeDisks(d, c, add)
	judgeLinux(d, add)
	judgeCrashes(d, c, add)
	judgeServices(d, c, add)
	judgePrinting(d, add)
	judgeShares(d, add)
	judgeLoad(d, add)
	judgeUptime(d, c, add)
	judgeBoot(d, add)
	judgeBattery(d, add)
	slices.SortStableFunc(out, func(a, b Finding) int { return cmp.Compare(rank(a.Level), rank(b.Level)) })
	return out
}

func rank(level string) int {
	return slices.Index([]string{LevelError, LevelWarn, LevelInfo, LevelOK}, level)
}

// Summary: a frase do topo e quantos achados pedem atenção.
func Summary(list []Finding) (text, level string) {
	n := map[string]int{}
	for _, f := range list {
		n[f.Level]++
	}
	switch {
	case n[LevelError] > 0 && n[LevelWarn] > 0:
		return fmt.Sprintf("%s e %s", plural(n[LevelError], "problema", "problemas"), plural(n[LevelWarn], "ponto de atenção", "pontos de atenção")), LevelError
	case n[LevelError] > 0:
		return plural(n[LevelError], "problema", "problemas"), LevelError
	case n[LevelWarn] > 0:
		return plural(n[LevelWarn], "ponto de atenção", "pontos de atenção"), LevelWarn
	}
	return "nada de errado no que o agente conferiu", LevelOK
}

func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}

type adder = func(level, area, title, detail, do string, fix ...string)

func judgeNetwork(d protocol.Diagnosis, c Context, add adder) {
	n := d.Network
	if n == nil {
		return
	}
	const area = "Rede"
	switch {
	case n.Gateway == "":
		add(LevelWarn, area, "Sem rota padrão (gateway)", "a máquina só alcança a própria rede", "Confira o DHCP ou o endereço fixo da placa. Atrás de VPN ou proxy pode ser normal.")
	case n.Ping != nil && !n.Ping.OK:
		add(LevelInfo, area, "O roteador não respondeu ao ping", n.Gateway, "Muitos roteadores não respondem; só importa se a rede também estiver falhando.")
	case n.Ping != nil && n.Ping.Millis > slowPing:
		add(LevelWarn, area, fmt.Sprintf("Roteador lento: %.0f ms", n.Ping.Millis), n.Gateway+"; o normal na rede local é menos de 5 ms", "Troque o cabo ou a porta do switch; no Wi-Fi, aproxime do ponto de acesso.")
	case n.Ping != nil:
		add(LevelOK, area, "Roteador responde", fmt.Sprintf("%s em %.1f ms", n.Gateway, n.Ping.Millis), "")
	}
	var good, bad []string
	silent, tested := 0, 0
	for _, s := range n.DNS {
		if s.OK && s.Error != "" {
			continue // não testado
		}
		tested++
		if s.OK {
			good = append(good, fmt.Sprintf("%s (%.0f ms)", s.Addr, s.Millis))
			if s.Millis > slowMillis {
				add(LevelWarn, "DNS", fmt.Sprintf("DNS lento: %.0f ms", s.Millis), s.Addr, "Cada página e cada pasta de rede espera por ele: avise quem cuida do DNS.")
			}
			continue
		}
		if s.Error == "não respondeu" {
			silent++
		}
		bad = append(bad, s.Addr+": "+s.Error)
	}
	switch {
	case tested == 0:
	case len(good) == 0:
		add(LevelError, "DNS", "Nenhum DNS da máquina responde pelo nome do servidor", strings.Join(bad, "; "),
			"Confira os DNS da placa (DHCP ou fixo). Se estiverem certos, limpe o cache de DNS e teste de novo.", FixDNS)
	case silent > 0:
		add(LevelWarn, "DNS", "Um dos DNS da máquina não responde", strings.Join(bad, "; "),
			"O Windows espera por ele antes de tentar o outro: a rede parece lenta. Tire-o do DHCP ou da placa.")
	case len(bad) > 0:
		add(LevelWarn, "DNS", "Um dos DNS não conhece os nomes internos", strings.Join(bad, "; "),
			"Parece um DNS de fora da instituição na lista: às vezes o nome interno resolve, às vezes não. Deixe só os DNS internos.")
	default:
		add(LevelOK, "DNS", "DNS responde", strings.Join(good, ", "), "")
	}
	switch n.Internet {
	case protocol.DiagInternetPortal:
		add(LevelInfo, area, "A rede pede uma confirmação antes de liberar a internet", "é o que o próprio sistema acha: rede de hotel ou de visitantes, ou o firewall à espera de a pessoa entrar",
			"Peça para abrir um site qualquer no navegador e confirmar na página que aparece no lugar dele.")
	case protocol.DiagInternetNone:
		add(LevelInfo, area, "O próprio sistema não acha a saída para a internet", "", "Os sites de fora abrem? Então é só o teste dele que o firewall barra. Não abrem? Veja a saída do prédio.")
	case protocol.DiagInternetOK:
		add(LevelOK, area, "O sistema acha a saída para a internet", "", "")
	}
	if w := n.WiFi; w != nil {
		name := w.SSID
		if name == "" {
			name = "rede sem fio"
		}
		if w.Signal < wifiWeak {
			add(LevelWarn, area, fmt.Sprintf("Wi-Fi fraco: %d%%", w.Signal), name, "Aproxime do ponto de acesso ou use o cabo.")
		} else {
			add(LevelInfo, area, fmt.Sprintf("No Wi-Fi, sinal de %d%%", w.Signal), name, "")
		}
	}
	switch m := n.LinkMbps; {
	case m == 0:
	case m <= 10:
		add(LevelWarn, area, fmt.Sprintf("Cabo a %d Mbps", m), "o normal de hoje é 1.000 Mbps", "Troque o cabo. Continua? Teste outra tomada e outra porta do switch: é quase sempre um par rompido.")
	case m < 1000:
		add(LevelInfo, area, fmt.Sprintf("Cabo a %d Mbps", m), "o normal de hoje é 1.000 Mbps", "Se os vizinhos estão a 1.000, é sinal de cabo com defeito, ou de um telefone IP ou switch antigo no meio.")
	default:
		add(LevelOK, area, "Cabo a "+gbps(m), "", "")
	}
	if n.Drops != nil {
		days := protocol.DiagDropDays
		switch k := n.Drops.Count; {
		case k >= ManyDrops:
			add(LevelWarn, area, fmt.Sprintf("A rede caiu e voltou %d vezes em %d dias", k, days), dropTimes(n.Drops.List, c.Now.Location()),
				"No cabo: troque-o, e teste outra tomada e outra porta do switch. No Wi-Fi: veja o sinal e o ponto de acesso. Os vizinhos caem nas mesmas horas? Então é o switch, e não este computador.")
		case k > 0:
			add(LevelInfo, area, fmt.Sprintf("A rede caiu e voltou %s em %d dias", plural(k, "vez", "vezes"), days), dropTimes(n.Drops.List, c.Now.Location()), "")
		default:
			add(LevelOK, area, fmt.Sprintf("A rede não caiu em %d dias", days), "", "")
		}
	}
	if n.Proxy != "" {
		add(LevelInfo, area, "Proxy do sistema configurado", n.Proxy, "")
	}
}

// ManyDrops: a partir de quantas quedas em uma semana vale mexer no cabo.
const ManyDrops = 3

func gbps(mbps int) string {
	return strings.TrimSuffix(strings.Replace(fmt.Sprintf("%.1f", float64(mbps)/1000), ".", ",", 1), ",0") + " Gbps"
}

// dropTimes: as horas das últimas quedas, para comparar com os vizinhos e com o que a pessoa contou.
func dropTimes(l []protocol.DiagDrop, loc *time.Location) string {
	const show = 6
	var out []string
	for _, x := range l[:min(len(l), show)] {
		s := x.At.In(loc).Format("02/01 15:04") + " (" + span(x.Seconds)
		if x.Name != "" {
			s += ", " + x.Name
		}
		out = append(out, s+")")
	}
	if n := len(l) - show; n > 0 {
		out = append(out, fmt.Sprintf("e mais %d", n))
	}
	return strings.Join(out, "; ")
}

func span(sec int) string {
	if sec < 120 {
		return fmt.Sprintf("%d s", sec)
	}
	return fmt.Sprintf("%d min", sec/60)
}

func judgeServer(d protocol.Diagnosis, add adder) {
	s := d.Server
	if s == nil {
		return
	}
	const area = "Servidor do patchd"
	switch {
	case !s.OK:
		add(LevelWarn, area, "O servidor não respondeu durante o diagnóstico", s.Error, "O resultado chegou, então foi passageiro. Se repetir, a rede da máquina está oscilando.")
	case s.Relay:
		add(LevelInfo, area, "Fora da rede da instituição", fmt.Sprintf("falando pelo relé, em %.0f ms", s.Millis), "")
	case s.Millis > 1000:
		add(LevelWarn, area, fmt.Sprintf("Resposta lenta: %.0f ms", s.Millis), "", "Se só esta máquina estiver lenta, o problema é a rede dela.")
	default:
		add(LevelOK, area, "Responde", fmt.Sprintf("em %.0f ms", s.Millis), "")
	}
	if s.SkewSeconds == nil {
		return
	}
	skew := *s.SkewSeconds
	abs := max(skew, -skew)
	side := "adiantado"
	if skew < 0 {
		side = "atrasado"
	}
	switch {
	case abs >= skewError:
		add(LevelError, "Relógio", "Relógio "+side+" "+duration(time.Duration(abs)*time.Second), "o login no domínio aceita no máximo 5 minutos de diferença, e os sites dão erro de certificado",
			"Acerte o relógio. Se voltar a errar depois de desligar, troque a bateria da placa-mãe.", FixClock)
	case abs >= skewWarn:
		add(LevelWarn, "Relógio", "Relógio "+side+" "+duration(time.Duration(abs)*time.Second), "", "Acerte o relógio antes de passar de 5 minutos (aí o login no domínio para).", FixClock)
	default:
		add(LevelOK, "Relógio", "Na hora certa", "", "")
	}
}

func judgeDomain(d protocol.Diagnosis, add adder) {
	m := d.Domain
	if m == nil {
		return
	}
	const area = "Domínio"
	switch {
	case !m.Joined:
		add(LevelInfo, area, "Fora de domínio", "", "")
	case m.SecureChannel == nil:
		add(LevelInfo, area, "No domínio "+m.Name, "o canal seguro com o controlador não foi conferido", "")
	case !*m.SecureChannel:
		detail := m.Name
		if m.Detail != "" {
			detail += " (" + m.Detail + ")"
		}
		add(LevelError, area, "A máquina perdeu a relação de confiança com o domínio, ou não alcança o controlador", detail,
			"Se o DNS e a rede estiverem bem, repare com uma conta de administrador do domínio: Test-ComputerSecureChannel -Repair -Credential (Get-Credential). Sem rede com o controlador, resolva a rede antes.")
	default:
		add(LevelOK, area, "Relação de confiança em ordem", m.Name, "")
	}
}

func judgeDisks(d protocol.Diagnosis, c Context, add adder) {
	const area = "Disco"
	for _, k := range c.Disks {
		if k.TotalBytes == 0 {
			continue
		}
		pct := float64(k.FreeBytes) * 100 / float64(k.TotalBytes)
		gb := k.FreeBytes >> 30
		text := fmt.Sprintf("%.0f%% livre (%d GB)", pct, gb)
		if gb == 0 {
			text = fmt.Sprintf("%.0f%% livre (%d MB)", pct, k.FreeBytes>>20)
		}
		switch {
		case pct < diskFreeErr && gb < 4*diskMinGB:
			add(LevelError, area, "Disco cheio em "+k.Mount, text, "Limpe os temporários (Alertas › disco) e veja o que ocupa espaço. Cheio, o sistema não atualiza e os programas travam.")
		case pct < diskFreeWarn && gb < 8*diskMinGB:
			add(LevelWarn, area, "Pouco espaço em "+k.Mount, text, "Limpe os temporários antes que encha.")
		}
	}
	healthy := 0
	for _, h := range d.DiskHealth {
		name := strings.TrimSpace(h.Kind + " " + h.Model)
		switch {
		case h.Failing != nil && *h.Failing:
			add(LevelError, area, "Disco com defeito", strings.Trim(name+": "+h.Status, ": "), "Faça a cópia dos dados hoje e peça a troca do disco. Não reinstale o sistema nele.")
		case h.Status != "" && h.Failing == nil && h.Kind != "" && strings.Contains(h.Status, "falhar"):
			add(LevelWarn, area, "O disco avisa que pode falhar", name, "Confira a cópia dos dados e programe a troca.")
		case h.Wear != nil && *h.Wear >= wearWarn:
			add(LevelWarn, area, fmt.Sprintf("SSD no fim da vida: %d%% gasto", *h.Wear), name, "Programe a troca do disco.")
		case h.TempC != nil && *h.TempC >= tempWarn:
			add(LevelWarn, area, fmt.Sprintf("Disco quente: %d °C", *h.TempC), name, "Confira a ventilação e a poeira.")
		case h.Failing != nil:
			healthy++
		}
	}
	if healthy > 0 && healthy == len(d.DiskHealth) {
		add(LevelOK, area, "Saúde dos discos em ordem", plural(healthy, "disco conferido", "discos conferidos"), "")
	}
}

// busyMinutes: quem instala há mais que isto costuma estar parado numa pergunta.
const busyMinutes = 60

func judgeLinux(d protocol.Diagnosis, add adder) {
	l := d.Linux
	if l == nil {
		return
	}
	const disk, pkg = "Disco", "Programas"
	for _, m := range l.ReadOnly {
		add(LevelError, disk, "O disco passou para só leitura em "+m, "o sistema faz isso sozinho quando acha erro no disco, para não estragar mais: nada é gravado, e os programas falham",
			"Copie os arquivos da pessoa agora. Depois confira a saúde do disco e reinicie: a partida corrige o que der (fsck). Voltou a acontecer? Troque o disco.")
	}
	for _, m := range l.NoInodes {
		add(LevelError, disk, "Não cabe mais nenhum arquivo em "+m, "ainda há espaço, mas o sistema de arquivos chegou ao limite de quantidade: é um programa criando milhões de arquivos pequenos",
			"Ache a pasta pelo terminal: du --inodes -x "+m+" | sort -n | tail")
	}
	switch {
	case l.Packages == "":
		return
	case l.Busy != "" && l.BusyMinutes >= busyMinutes:
		add(LevelWarn, pkg, "O gerenciador de pacotes está preso há "+duration(time.Duration(l.BusyMinutes)*time.Minute), "quem está com ele: "+l.Busy,
			"Costuma ser uma pergunta à espera de resposta, numa janela que ninguém vê. Enquanto isso, nada instala nem atualiza. Encerre o processo pelo terminal e use a correção.", FixPackages)
	case l.Busy != "":
		add(LevelInfo, pkg, "Uma instalação está em andamento", l.Busy, "Espere terminar antes de mandar outra.")
	case l.Problem != "":
		add(LevelError, pkg, "O gerenciador de pacotes não funciona", l.Problem, "Nenhum programa instala nem atualiza assim. Use a correção.", FixPackages)
	case len(l.Broken)+len(l.Missing) > 0:
		title, detail := plural(len(l.Broken), "pacote ficou pela metade", "pacotes ficaram pela metade"), joinSome(l.Broken, 6)
		if len(l.Broken) == 0 {
			title, detail = "Falta uma dependência", joinSome(l.Missing, 3)
		}
		add(LevelError, pkg, title, detail, "É o que fica de uma instalação interrompida. Nenhum programa instala nem atualiza assim. Use a correção.", FixPackages)
	default:
		add(LevelOK, pkg, "Gerenciador de pacotes em ordem", l.Packages, "")
	}
	if l.BootTight {
		text := fmt.Sprintf("%d MB livres de %d MB", l.BootFreeMB, l.BootTotalMB)
		if l.OldKernels > 0 {
			add(LevelWarn, disk, "O /boot está quase cheio", text+"; "+plural(l.OldKernels, "kernel antigo pode sair", "kernels antigos podem sair"),
				"A próxima atualização do kernel para no meio. Use a correção: ela tira os antigos e deixa o que está em uso e o mais novo.", FixPackages)
		} else {
			add(LevelWarn, disk, "O /boot está quase cheio", text, "A próxima atualização do kernel pode parar no meio, e não há kernel antigo para tirar. Veja o que mais está lá.")
		}
	}
}

func judgeCrashes(d protocol.Diagnosis, c Context, add adder) {
	when := func(x protocol.DiagCrash) string {
		s := plural(x.Count, "vez", "vezes") + " em 7 dias"
		if !x.Last.IsZero() {
			s += ", a última há " + duration(c.Now.Sub(x.Last))
		}
		if x.Detail != "" {
			s += ": " + x.Detail
		}
		return s
	}
	for _, x := range mergeVersions(d.Crashes) {
		switch x.Kind {
		case protocol.DiagCrashSystem:
			title := "Tela azul"
			if c.OS == "darwin" || c.OS == "linux" {
				title = "O sistema caiu (kernel panic)"
			}
			if x.Name != "" {
				title += " " + x.Name
				if s := bugcheck[x.Name]; s != "" {
					title += " (" + s + ")"
				}
			}
			add(LevelError, "Quedas", title, when(x), "Atualize os drivers e a BIOS; se repetir, teste a memória (mdsched) e veja a saúde do disco.")
		case protocol.DiagCrashPower:
			level := LevelWarn
			if x.Count >= 3 {
				level = LevelError
			}
			add(level, "Quedas", "Desligou sem encerrar o sistema", when(x), "Queda de energia, botão segurado ou travamento. Repetindo, confira a fonte, o nobreak e a temperatura.")
		case protocol.DiagCrashHeat:
			add(LevelError, "Quedas", "Desligou por calor", when(x), "Limpe a poeira e confira o cooler.")
		case protocol.DiagCrashDisk:
			add(LevelError, "Disco", strings.TrimSpace("Erros de leitura ou escrita no disco "+x.Name), when(x), "Faça a cópia dos dados e confira o cabo e a saúde do disco: é sinal de disco ou cabo com defeito.")
		case protocol.DiagCrashFiles:
			add(LevelError, "Disco", "Erro no sistema de arquivos", when(x), "Faça a cópia dos dados e rode a verificação do volume (no Windows, chkdsk /scan).")
		case protocol.DiagCrashDriver:
			add(LevelWarn, "Vídeo", "O driver de vídeo parou e voltou", when(x), "Atualize o driver de vídeo.")
		case protocol.DiagCrashOOM:
			title := "Faltou memória e o sistema fechou programas"
			if x.Name != "" {
				title = "Faltou memória: o sistema fechou o " + x.Name
			}
			add(LevelError, "Memória", title, when(x), "Feche programas pesados; se for rotina, a máquina precisa de mais memória.")
		case protocol.DiagCrashApp, protocol.DiagCrashHang:
			verb := "fechou sozinho"
			if x.Kind == protocol.DiagCrashHang {
				verb = "parou de responder"
			}
			level := LevelInfo
			if x.Count >= 3 {
				level = LevelWarn
			}
			if x.Version != "" {
				verb += " (versão " + x.Version + ")"
			}
			add(level, "Programas", strings.TrimSpace(x.Name)+" "+verb, when(x), "Atualize ou repare o programa; se só um arquivo faz cair, o problema é o arquivo.")
		}
	}
}

// bugcheck: as telas azuis mais comuns, em poucas palavras.
var bugcheck = map[string]string{
	"0x0000000A": "driver com defeito", "0x000000D1": "driver com defeito", "0x0000001E": "driver com defeito", "0x0000003B": "driver ou vídeo",
	"0x00000050": "memória ou driver", "0x0000001A": "memória", "0x00000124": "hardware", "0x0000007E": "driver com defeito",
	"0x00000133": "driver ou disco travado", "0x000000EF": "processo do sistema encerrado", "0x00000116": "driver de vídeo",
	"0x0000007B": "disco de boot inacessível", "0x00000024": "sistema de arquivos", "0x0000009F": "driver ao suspender", "0x000000F4": "disco ou processo do sistema",
}

func judgeServices(d protocol.Diagnosis, c Context, add adder) {
	const area = "Serviços"
	var failed []string
	for _, s := range d.Services {
		name := s.Label
		if name == "" {
			name = s.Name
		}
		if c.OS == "linux" && (strings.HasPrefix(s.Name, "sssd.") || strings.HasPrefix(s.Name, "winbind.")) {
			add(LevelError, "Domínio", "O login do domínio está parado", "o serviço "+s.Name+" falhou: só entra neste computador quem tem conta local",
				"Use a correção. Se parar de novo, o motivo está no terminal: journalctl -u "+s.Name+" -n 30.", FixDomain)
			continue
		}
		if c.OS != "windows" {
			failed = append(failed, name)
			continue
		}
		if strings.EqualFold(s.Name, "spooler") && d.Printing != nil {
			continue // a impressão conta
		}
		if effect := importantServices[strings.ToLower(s.Name)]; effect != "" && (!quietExit(s.ExitCode) || s.State == "parado" && !triggered[strings.ToLower(s.Name)]) {
			add(LevelError, area, "Parado: "+name, "com ele parado: "+effect, "Inicie o serviço; se parar de novo, veja os erros recentes abaixo.", FixService)
			continue
		}
		if !quietExit(s.ExitCode) {
			failed = append(failed, fmt.Sprintf("%s (erro %d)", name, s.ExitCode))
		}
	}
	switch {
	case len(failed) > 0:
		add(LevelWarn, area, plural(len(failed), "serviço automático falhou", "serviços automáticos falharam"), joinSome(failed, 6),
			"Nem todo serviço faz falta: só interessa se for do programa do chamado.")
	case d.Done[protocol.DiagBlockServices]:
		add(LevelOK, area, "Nenhum serviço automático em falha", "", "")
	}
}

// triggered: os importantes que o Windows inicia só quando precisa: parados com código 0, estão bem.
var triggered = map[string]bool{"w32time": true, "wlansvc": true, "themes": true, "audiosrv": true}

func judgePrinting(d protocol.Diagnosis, add adder) {
	p := d.Printing
	if p == nil {
		return
	}
	const area = "Impressão"
	if p.Running != nil && !*p.Running {
		if len(d.Printing.Printers) > 0 || d.Done[protocol.DiagBlockPrinting] {
			add(LevelError, area, "O serviço de impressão está parado", "", "Reinicie a impressão. Se parar de novo, um driver de impressora está derrubando o serviço.", FixPrint)
		}
		return
	}
	stuck := p.Jobs > 0 && p.OldestMinutes >= queueMinutes
	if stuck {
		add(LevelError, area, fmt.Sprintf("Fila presa: %s", plural(p.Jobs, "trabalho", "trabalhos")), "o mais antigo espera há "+duration(time.Duration(p.OldestMinutes)*time.Minute),
			"Limpe a fila e reinicie a impressão (quem imprimiu manda de novo).", FixPrint)
	}
	for _, x := range p.Printers {
		if x.Problem == "" {
			continue
		}
		level := LevelInfo
		if x.Default || x.Jobs > 0 {
			level = LevelWarn
		}
		title := x.Name + ": " + x.Problem
		if x.Default {
			title += " (é a padrão)"
		}
		add(level, area, title, "", "Confira a impressora no local (papel, cabo, rede).")
	}
	if !stuck && p.Jobs == 0 && !slices.ContainsFunc(p.Printers, func(x protocol.DiagPrinter) bool { return x.Problem != "" }) {
		add(LevelOK, area, "Impressão em ordem", plural(len(p.Printers), "impressora", "impressoras")+", fila vazia", "")
	}
}

// shareCauses: o que dizer de cada motivo, e o que fazer.
var shareCauses = map[string]struct{ title, do, fix string }{
	protocol.ShareGone:     {"não existe mais no servidor", "A pasta mudou de lugar ou de nome. Descubra o endereço novo e refaça a unidade.", ""},
	protocol.ShareDenied:   {"recusou a pessoa", "Falta permissão. Se ela acabou de entrar no grupo, precisa sair da conta e entrar de novo; se não, peça a quem cuida da pasta.", ""},
	protocol.SharePassword: {"recusou a senha", "Há uma senha antiga guardada: Gerenciador de Credenciais do Windows › apagar a deste servidor, e abrir a pasta de novo.", ""},
	protocol.ShareExpired:  {"recusou: a senha da conta venceu", "Peça para trocar a senha (Ctrl+Alt+Del › Alterar uma senha).", ""},
	protocol.ShareLocked:   {"recusou: a conta está bloqueada ou desativada", "Desbloqueie a conta no diretório.", ""},
	protocol.ShareConflict: {"já está aberta com outra conta", "O Windows só aceita uma conta por servidor. Peça para sair da conta do Windows e entrar de novo.", ""},
	protocol.ShareClock:    {"recusou: o relógio está errado", "Acerte o relógio do computador e tente de novo.", FixClock},
	protocol.ShareNoDomain: {"não abre: nenhum controlador de domínio respondeu", "Confira a rede e a VPN: sem o domínio, nada da rede abre.", ""},
	protocol.ShareSlow:     {"não abriu em 15 segundos", "O servidor responde, mas a pasta trava. Veja se outros computadores abrem: se não, é o servidor.", ""},
	protocol.ShareOther:    {"não abre", "Tente abrir pelo endereço no Explorador e leia a mensagem.", ""},
}

const slowShare = 3000 // ms

// judgeShares: as pastas de rede. O servidor que não responde é um achado só, com todas as pastas dele.
func judgeShares(d protocol.Diagnosis, add adder) {
	const area = "Pastas de rede"
	host := func(x protocol.DiagShare) string {
		h := strings.TrimLeft(x.Path, `\/`)
		if i := strings.IndexAny(h, `\/:`); i > 0 {
			h = h[:i]
		}
		return h
	}
	name := func(x protocol.DiagShare) string { return cmp.Or(x.Drive, x.Path) }
	var down []string // os servidores já citados
	good := 0
	for _, x := range d.Shares {
		who := x.Path
		if x.Person != "" {
			who += ", de " + x.Person
		}
		switch x.Problem {
		case "":
			if x.Millis >= slowShare {
				add(LevelWarn, area, fmt.Sprintf("%s demora para abrir: %.0f s", name(x), x.Millis/1000), who, "Se só este computador demora, é a rede dele (cabo, Wi-Fi, VPN); se todos, é o servidor.")
				continue
			}
			good++
		case protocol.ShareNoName, protocol.ShareNoServer:
			h := host(x)
			if slices.Contains(down, strings.ToLower(h)) {
				continue
			}
			down = append(down, strings.ToLower(h))
			var all []string
			for _, y := range d.Shares {
				if strings.EqualFold(host(y), h) && !slices.Contains(all, name(y)) {
					all = append(all, name(y))
				}
			}
			detail := "não abrem: " + strings.Join(all, ", ")
			if x.Problem == protocol.ShareNoName {
				add(LevelError, area, "O nome do servidor "+h+" não é encontrado", detail, "Fora da rede da instituição, ligue a VPN. Dentro dela, limpe o DNS; se continuar, o servidor mudou de nome.", FixDNS)
				continue
			}
			if x.Detail != "" {
				detail += "; " + x.Detail
			}
			add(LevelError, area, "O servidor "+h+" não responde", detail, "Teste noutro computador: se abre, é a rede deste (cabo, Wi-Fi, VPN); se ninguém abre, o servidor está fora.")
		default:
			c, ok := shareCauses[x.Problem]
			if !ok {
				c = shareCauses[protocol.ShareOther]
			}
			if x.Detail != "" {
				who += ": " + x.Detail
			}
			add(LevelError, area, name(x)+" "+c.title, who, c.do, c.fix)
		}
	}
	if good > 0 && good == len(d.Shares) {
		add(LevelOK, area, "Pastas de rede abrindo", plural(good, "pasta conferida", "pastas conferidas"), "")
	}
}

func judgeLoad(d protocol.Diagnosis, add adder) {
	const area = "Desempenho"
	if d.Load == nil {
		return
	}
	who := func(by func(protocol.DiagProcess) float64) string {
		best, name := 0.0, ""
		for _, p := range d.Processes {
			if v := by(p); v > best {
				best, name = v, p.Name
			}
		}
		return name
	}
	cpuBy := who(func(p protocol.DiagProcess) float64 { return p.CPU })
	memBy := who(func(p protocol.DiagProcess) float64 { return float64(p.Memory) })
	easy := d.Load.CPU < cpuHigh && d.Load.Memory < memHigh
	switch {
	case d.Load.CPU >= cpuHigh:
		add(LevelWarn, area, fmt.Sprintf("Processador em %.0f%%", d.Load.CPU), detailOf("quem mais usa: ", cpuBy), "Veja os processos abaixo. Durante uma atualização ou o antivírus é normal; fora isso, feche ou reinicie o programa.")
	default:
		for _, p := range d.Processes {
			if p.CPU >= procHigh {
				easy = false
				add(LevelWarn, area, fmt.Sprintf("%s usa %.0f%% do processador", p.Name, p.CPU), "", "Se não for uma tarefa esperada, reinicie o programa.")
			}
		}
	}
	if d.Load.Memory >= memHigh {
		add(LevelWarn, area, fmt.Sprintf("Memória em %.0f%%", d.Load.Memory), detailOf("quem mais usa: ", memBy), "Feche programas e abas; se for sempre assim, a máquina precisa de mais memória.")
	}
	if easy {
		add(LevelOK, area, "Processador e memória folgados", fmt.Sprintf("CPU em %.0f%%, memória em %.0f%%", d.Load.CPU, d.Load.Memory), "")
	}
}

// joined junta as partes que há.
func joined(parts ...string) string {
	return strings.Join(slices.DeleteFunc(parts, func(p string) bool { return p == "" }), "; ")
}

func detailOf(prefix, s string) string {
	if s == "" {
		return ""
	}
	return prefix + s
}

// judgeAccounts: a conta de quem está conectado. Com a sessão já aberta, a conta bloqueada ou com a
// senha vencida não aparece como tal: a pessoa diz que a impressora sumiu, ou que a pasta não abre.
func judgeAccounts(d protocol.Diagnosis, c Context, add adder) {
	const area = "Conta"
	for _, x := range d.Accounts {
		where := "no domínio"
		if x.Local {
			where = "neste computador"
		}
		change, away := "Ctrl+Alt+Del › Alterar uma senha", ""
		if c.OS == "linux" {
			change = "nas configurações de usuário do sistema, ou com o comando passwd"
		}
		if !x.Local {
			away = " Fora da rede da instituição, só com a VPN ligada."
		}
		left := time.Duration(0)
		if x.PasswordExpiresAt != nil {
			left = x.PasswordExpiresAt.Sub(c.Now)
		}
		switch {
		case x.Disabled:
			add(LevelError, area, "A conta "+x.Account+" está desativada", "", "Confirme com a chefia ou com o RH antes de reativar "+where+": pode ser de propósito.")
		case x.Expired:
			add(LevelError, area, "A validade da conta "+x.Account+" acabou", "", "Confirme o vínculo da pessoa antes de estender a validade "+where+".")
		case x.Locked:
			fix := ""
			if x.Local && c.OS == "linux" { // a do domínio trava no controlador
				fix = FixUnlock
			}
			add(LevelError, area, "A conta "+x.Account+" está bloqueada", "senhas erradas demais; o que já está aberto continua, mas pastas da rede, impressoras e o próximo login são recusados",
				"Confirme quem é a pessoa e desbloqueie "+where+". Se bloquear de novo, a senha antiga ficou gravada em algum lugar: outro computador, o celular, uma unidade de rede ou uma impressora. A aba Segurança mostra se as senhas erradas saem daqui.", fix)
		case x.PasswordExpired || x.PasswordExpiresAt != nil && left <= 0:
			add(LevelError, area, "A senha de "+x.Account+" venceu", "pastas da rede, impressoras e o próximo login são recusados",
				"Peça para trocar agora: "+change+"."+away)
		case x.PasswordExpiresAt != nil && left <= passwordSoon:
			when := "em menos de um dia"
			if n := int(left / (24 * time.Hour)); n > 0 {
				when = "em " + plural(n, "dia", "dias")
			}
			add(LevelWarn, area, "A senha de "+x.Account+" vence "+when, "", "Aproveite o atendimento: peça para trocar agora ("+change+").")
		default:
			add(LevelOK, area, "Conta "+x.Account+" em ordem", "sem bloqueio e com a senha valendo", "")
		}
	}
}

// judgeCerts: o certificado vencido ou perto disso (o já renovado não é citado).
func judgeCerts(d protocol.Diagnosis, c Context, add adder) {
	const area = "Certificado"
	for _, x := range certs.Current(d.Certs) {
		left, day := x.Until.Sub(c.Now), x.Until.In(c.Now.Location()).Format("02/01/2006")
		by := ""
		if x.Issuer != "" {
			by = "emitido por " + x.Issuer
		}
		soon := "hoje"
		if n := int(left / (24 * time.Hour)); n > 0 {
			soon = "em " + plural(n, "dia", "dias")
		}
		switch {
		case x.ICP && left <= 0:
			add(LevelWarn, area, "O certificado digital de "+x.Name+" venceu em "+day, joined("não assina mais nem entra em sistema que pede certificado", by),
				"Se a pessoa já renovou, o novo está em outro token ou não foi instalado: ligue o token e faça o diagnóstico de novo. Se não, ela precisa emitir outro com a autoridade certificadora.")
		case x.ICP && left <= certSoon:
			add(LevelWarn, area, "O certificado digital de "+x.Name+" vence "+soon, by,
				"Avise a pessoa: antes de vencer, a renovação costuma ser pela internet; depois, pede nova identificação.")
		case x.ICP:
			add(LevelOK, area, "Certificado digital de "+x.Name+" válido até "+day, by, "")
		case x.Person == "" && left <= 0:
			add(LevelWarn, area, "O certificado do computador venceu em "+day, joined(x.Name, by),
				"Se a VPN, o Wi-Fi ou um sistema recusa este computador, comece por aqui. Quando é a rede que renova sozinha, reaplique as políticas; senão, peça outro a quem cuida dos certificados.", jobs.QuickFixPolicy)
		case x.Person == "" && left <= certSoon:
			add(LevelInfo, area, "O certificado do computador vence "+soon, joined(x.Name, by), "")
		case left <= 0: // da pessoa, de outro emissor: pode ser da VPN, pode ser de um sistema que ela nem usa mais
			add(LevelInfo, area, "Um certificado de "+x.Person+" venceu em "+day, joined(x.Name, by), "")
		}
	}
}

func judgeUptime(d protocol.Diagnosis, c Context, add adder) {
	const area = "Sistema"
	if c.RebootPending {
		add(LevelWarn, area, "Reinício pendente", "uma atualização espera o reinício", "Combine o reinício com quem usa a máquina: muita falha estranha some com ele.")
	}
	if d.BootAt == nil {
		return
	}
	up := d.CollectedAt.Sub(*d.BootAt)
	switch {
	case up > uptimeDays*24*time.Hour && c.OS != "linux":
		add(LevelWarn, area, "Ligada há "+duration(up)+" sem reiniciar", "o desligar do Windows, com a inicialização rápida, não conta como reinício", "Peça para reiniciar (Reiniciar, não Desligar).")
	default:
		add(LevelInfo, area, "Ligada há "+duration(up), "", "")
	}
}

func judgeBattery(d protocol.Diagnosis, add adder) {
	b := d.Battery
	if b == nil || b.Health == 0 {
		return
	}
	text := fmt.Sprintf("a carga cheia é %d%% da de fábrica", b.Health)
	if b.Cycles > 0 {
		text += fmt.Sprintf(", %d ciclos", b.Cycles)
	}
	switch {
	case b.Health < batteryBad:
		add(LevelWarn, "Bateria", "Bateria gasta", text, "Peça a troca da bateria. Se estiver estufada, pare de usar.")
	case b.Health < batteryWarn:
		add(LevelInfo, "Bateria", "Bateria no meio da vida", text, "")
	default:
		add(LevelOK, "Bateria", "Bateria em bom estado", text, "")
	}
}

func joinSome(l []string, n int) string {
	if len(l) <= n {
		return strings.Join(l, ", ")
	}
	return strings.Join(l[:n], ", ") + fmt.Sprintf(" e mais %d", len(l)-n)
}

// duration: "3 dias", "5 h", "12 min", "40 s".
func duration(d time.Duration) string {
	d = max(d, 0)
	switch {
	case d >= 48*time.Hour:
		return fmt.Sprintf("%d dias", int(d.Hours()/24))
	case d >= time.Hour:
		return fmt.Sprintf("%d h", int(d.Hours()))
	case d >= time.Minute:
		return fmt.Sprintf("%d min", int(d.Minutes()))
	}
	return fmt.Sprintf("%d s", int(d.Seconds()))
}
