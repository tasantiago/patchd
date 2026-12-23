package solve

import (
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/uptime"
)

const (
	weakSignal  = 40 // % do Wi-Fi
	clockWrong  = 60 // segundos
	useVPN      = "Se você está fora da instituição, ligue a VPN: o que é interno só existe na rede dela."
	callTheDesk = "Quem resolve é a equipe de TI: abra um chamado."
)

// outside: o computador está fora da rede da instituição (fala com a TI pelo relé), ou não chegou ao servidor.
func (j *judge) outside() bool {
	return j.Net != nil && j.Net.Server != nil && (j.Net.Server.Relay || !j.Net.Server.OK)
}

// network confere o caminho para fora. up falso: não adianta conferir mais nada que dependa da rede.
func (j *judge) network() (up bool) {
	if j.Net == nil || j.Net.Network == nil && j.Net.Server == nil {
		j.add(Unknown, "Não deu para ler a rede deste computador agora", "")
		return true
	}
	n, srv := j.Net.Network, j.Net.Server
	reached := srv != nil && srv.OK
	if n != nil && !reached {
		switch {
		case n.Gateway == "":
			j.add(Bad, "Este computador está sem rede", "Veja se o cabo está bem encaixado, no computador e na parede. No Wi-Fi, veja se ele está ligado e se o modo avião está desligado.")
			return false
		case namesDown(n) == len(n.DNS) && len(n.DNS) > 0:
			if j.gated() {
				return false
			}
			j.add(Bad, "O computador está ligado à rede, mas não chega a lugar nenhum", "Desligue e ligue o Wi-Fi, ou tire e ponha o cabo. Se quem está perto também ficou sem rede, ligue para a TI: é o andar, e não o seu computador.")
			return false
		}
	}
	j.add(OK, "Este computador está na rede", "")
	if n != nil {
		if w := n.WiFi; w != nil && w.Signal > 0 && w.Signal < weakSignal {
			j.add(Warn, fmt.Sprintf("O sinal do Wi-Fi está fraco (%d%%)", w.Signal), "Chegue mais perto do ponto de acesso, ou use o cabo.")
		}
		if d := namesDown(n); d > 0 && d < len(n.DNS) {
			j.add(Warn, "Um dos servidores que acham os endereços não responde", "Tudo abre, mas alguns sites demoram a começar. "+callTheDesk)
		}
	}
	switch {
	case srv == nil:
	case !srv.OK && n != nil && (n.Internet == protocol.DiagInternetPortal || n.Internet == protocol.DiagInternetNone): // gated diz por quê
	case !srv.OK:
		j.add(Warn, "O servidor da TI não responde a este computador", useVPN)
	case srv.Relay:
		j.add(OK, "Você está fora da rede da instituição", "")
	}
	return true
}

// gated diz que a rede em que o computador está não deixa passar, e conta se disse. Quem confere a saída para a internet é
// o próprio sistema, e ele às vezes se engana: vale menos do que o servidor da TI respondendo.
func (j *judge) gated() bool {
	if j.Net == nil || j.Net.Network == nil {
		return false
	}
	srv := j.Net.Server
	reached := srv != nil && srv.OK
	switch j.Net.Network.Internet {
	case protocol.DiagInternetPortal:
		if reached && srv.Relay { // o relé fica na internet: já passou
			return false
		}
		j.add(Bad, "Esta rede pede uma confirmação antes de liberar a internet", "É comum em hotel, aeroporto, café e rede de visitantes. Abra o navegador e entre em um site qualquer: no lugar dele aparece a página da rede. Confirme nela, e confira de novo aqui.")
		return true
	case protocol.DiagInternetNone:
		if reached {
			return false
		}
		j.add(Bad, "O computador está ligado à rede, mas ela está sem internet", "Em casa, tire o roteador da tomada, espere 30 segundos e ligue de novo; se nenhum outro aparelho abre nada, é a operadora. Na instituição, veja se quem está perto também ficou sem: é o andar, e não o seu computador.")
		return true
	}
	return false
}

func namesDown(n *protocol.DiagNetwork) (down int) {
	for _, d := range n.DNS {
		if !d.OK {
			down++
		}
	}
	return down
}

// clock confere a hora. A leitura é a de agora, e não a do "Meu computador", que vale por alguns minutos.
func (j *judge) clock() (wrong bool) {
	if j.Net == nil || j.Net.Server == nil || j.Net.Server.SkewSeconds == nil {
		return false
	}
	k := *j.Net.Server.SkewSeconds
	if k >= -clockWrong && k <= clockWrong {
		return false
	}
	way := "adiantado"
	if k < 0 {
		way, k = "atrasado", -k
	}
	j.add(Bad, "O relógio deste computador está "+way+" "+span(time.Duration(k)*time.Second), "Com a hora errada, sites e sistemas recusam a entrada, e o certificado deles parece vencido.").Fix = jobs.QuickFixClock
	return true
}

func span(d time.Duration) string {
	plural := func(n int, one, many string) string {
		if n == 1 {
			return "1 " + one
		}
		return fmt.Sprintf("%d %s", n, many)
	}
	switch {
	case d < 2*time.Minute:
		return plural(int(d/time.Second), "segundo", "segundos")
	case d < 2*time.Hour:
		return plural(int(d/time.Minute), "minuto", "minutos")
	case d < 48*time.Hour:
		return plural(int(d/time.Hour), "hora", "horas")
	}
	return plural(int(d/(24*time.Hour)), "dia", "dias")
}

func (j *judge) internet() (fine string, try []string) {
	up := j.network()
	j.clock()
	if !up {
		return "", nil
	}
	if fine = "A rede deste computador está funcionando"; j.Net == nil {
		fine = ""
	}
	if j.gated() {
		return "", nil
	}
	if n := j.Net; n != nil && n.Network != nil && n.Network.Internet == protocol.DiagInternetNone && !j.outside() { // o servidor da TI responde, de dentro
		j.add(Unknown, "O próprio sistema não acha a saída para a internet", "Os sistemas da casa abrem, e os sites de fora não? Então ela parou para todo mundo: avise a equipe de TI.")
	}
	when := "Ela cai de vez em quando? Anote a hora: a TI procura nos registros daquele momento."
	if j.drops() {
		when = "Abra o chamado daqui: ele já leva a hora de cada queda, que é o que a TI precisa para achar a causa."
	}
	return fine, []string{
		"É um site só? Confira " + other(Site) + ".",
		"No Wi-Fi, desligue e ligue. No cabo, experimente outro cabo ou outra tomada de rede.",
		when,
	}
}

// drops: quantas vezes a rede caiu e voltou, pelo registro do próprio computador. fell: caiu.
func (j *judge) drops() (fell bool) {
	if j.Net == nil || j.Net.Network == nil {
		return false
	}
	n := j.Net.Network
	if m := n.LinkMbps; m > 0 && m <= 10 {
		j.add(Warn, fmt.Sprintf("O cabo de rede está muito lento (%d Mbps)", m), "Experimente outro cabo, ou outra tomada de rede: é quase sempre um fio rompido por dentro.").Note = "o normal é 1.000 Mbps"
	}
	d := n.Drops
	if d == nil {
		return false
	}
	if d.Count == 0 {
		j.add(OK, fmt.Sprintf("A rede não caiu neste computador em %d dias", protocol.DiagDropDays), "")
		return false
	}
	title, today, times := "A rede caiu e voltou uma vez", 0, []string{}
	for i, x := range d.List {
		if strings.HasPrefix(dayOf(x.At, j.Now, j.Loc), "hoje") {
			today++
		}
		if i < maxDropTimes {
			times = append(times, clockOf(x.At, j.Now, j.Loc)+" ("+span(time.Duration(x.Seconds)*time.Second)+")")
		}
	}
	if d.Count > 1 {
		title = fmt.Sprintf("A rede caiu e voltou %d vezes", d.Count)
	}
	title += fmt.Sprintf(" em %d dias", protocol.DiagDropDays)
	switch {
	case today == 1 && d.Count > 1:
		title += ", uma delas hoje"
	case today > 1 && today < d.Count:
		title += fmt.Sprintf(", %d delas hoje", today)
	case today > 1:
		title = fmt.Sprintf("A rede caiu e voltou %d vezes hoje", d.Count)
	}
	do := ""
	if len(d.List) > 0 {
		do = "A última foi " + dayOf(d.List[0].At, j.Now, j.Loc) + ", e ela voltou em " + span(time.Duration(max(d.List[0].Seconds, 1))*time.Second) + ". "
	}
	if n.WiFi != nil {
		do += "Chegue mais perto do ponto de acesso, ou use o cabo."
	} else {
		do += "Veja se o cabo está bem encaixado, no computador e na parede; se puder, troque-o."
	}
	j.add(Warn, title, do+" Quem está perto também cai? Então é a rede do andar, e não o seu computador.").Note = strings.Join(times, "; ")
	return true
}

// maxDropTimes: quantas horas de queda vão no chamado.
const maxDropTimes = 10

// SiteProbe é a tentativa de abrir um site ou sistema, deste computador.
type SiteProbe struct {
	Name    string // o nome do sistema na lista da TI; vazio: a pessoa digitou o endereço
	Address string // o que foi conferido, sem o que vem depois do "?"
	// State, Since e Hint: como a TI vê o sistema (protocol.System*); vazio: não está na lista dela.
	State, Hint string
	Since       *time.Time
	Until       *time.Time // está em manutenção programada até então
	Result      uptime.Result
	Hidden      bool // o caminho até a internet só o navegador conhece (o proxy por script)
}

// About: o nome do sistema e o endereço, para o chamado.
func (p SiteProbe) About() string {
	if p.Name != "" {
		return p.Name
	}
	return p.shown()
}

// shown: o endereço como a pessoa o reconhece: intranet.exemplo.local/pagina.
func (p SiteProbe) shown() string {
	u, err := url.Parse(p.Address)
	if err != nil {
		return p.Address
	}
	return u.Host + strings.TrimSuffix(u.EscapedPath(), "/")
}

func (p SiteProbe) host() string {
	u, err := url.Parse(p.Address)
	if err != nil {
		return p.Address
	}
	return u.Hostname()
}

const plannedByIT = "Foi a equipe de TI que marcou: não é este computador, e não precisa ligar. "

func (j *judge) site() (fine string, try []string) {
	up := j.network()
	wrongTime := j.clock()
	p := j.Site
	if p == nil {
		return "", nil
	}
	name := p.About()
	if p.Name == "" {
		name = p.host()
	}
	if p.Until != nil { // foi a TI que marcou
		until := " em manutenção programada até " + clockOf(*p.Until, j.Now, j.Loc)
		if p.Result.Up {
			j.add(Warn, name+" abre, mas está"+until, strings.TrimSpace("A equipe de TI está mexendo nele: ele pode parar no meio do que você estiver fazendo. "+p.Hint))
			return "", []string{"Escreva os textos longos fora dele e cole depois."}
		}
		j.list = append([]Check{{State: Bad, Title: name + " está" + until, Do: strings.TrimSpace(plannedByIT + p.Hint)}}, j.list...)
		return "", nil
	}
	if p.State == protocol.SystemDown {
		since := ""
		if p.Since != nil {
			since = " desde " + clockOf(*p.Since, j.Now, j.Loc)
		}
		if p.Result.Up {
			j.add(Warn, name+" abriu agora, mas está instável", strings.TrimSpace("A TI o vê fora do ar"+since+" e já está cuidando. "+p.Hint))
			return "", []string{"Escreva os textos longos fora dele e cole depois: ele pode cair de novo no meio."}
		}
		j.list = append([]Check{{State: Bad, Title: name + " está fora do ar" + since + ", para todo mundo", Do: strings.TrimSpace("A equipe de TI já sabe: não precisa ligar. " + p.Hint)}}, j.list...)
		return "", nil
	}
	if !up {
		return "", nil // sem rede, o site não diz nada
	}
	r := p.Result
	if p.Address == "" { // saiu da lista da TI enquanto a pessoa escolhia
		j.add(Unknown, "Não dá para conferir "+name+" daqui", "Volte e escreva o endereço dele, copiado da barra do navegador.")
		return "", nil
	}
	if known := j.Net != nil && j.Net.Server != nil && j.Net.Server.OK && p.Name != ""; !known && r.Step != "" && j.gated() {
		return "", nil // o que o site respondeu veio da rede, e não dele
	}
	if p.Hidden && (r.Step == uptime.StepName || r.Step == uptime.StepConnect || r.Step == uptime.StepBlocked) {
		return j.cannotTell(name) // o caminho direto não é o do navegador
	}
	upForIT := p.State == protocol.SystemUp || p.State == protocol.SystemSlow
	switch r.Step {
	case "":
		return j.opened(name, r)
	case uptime.StepName:
		if p.Name != "" {
			j.add(Bad, "Este computador não acha o endereço de "+name, j.away("O computador pode estar com um endereço antigo guardado.")).Fix = jobs.QuickFixDNS
			break
		}
		j.add(Bad, "O endereço "+name+" não existe, ou está escrito errado", j.away("Confira letra por letra, ou copie de um e-mail ou da intranet. Está certo? O computador pode ter guardado uma resposta antiga.")).Fix = jobs.QuickFixDNS
	case uptime.StepProxy:
		if r.Code != 0 { // pediu a conta, ou recusou: o navegador, que tem a conta, pode passar
			return j.cannotTell(name)
		}
		j.add(Bad, "A saída para a internet não respondeu", "Nenhum site de fora vai abrir, e não é só no seu computador. Avise a equipe de TI.")
	case uptime.StepBlocked:
		j.add(Bad, "Este computador não deixou a conexão com "+name+" sair", "Quem barra é o firewall ou o antivírus daqui, e só a equipe de TI muda. No chamado, diga o endereço e para que você precisa dele.")
	case uptime.StepConnect:
		if upForIT {
			j.add(Bad, name+" está no ar para a TI, mas não responde a este computador", j.away("O problema está entre este computador e o sistema.")).Fix = jobs.QuickFixDNS
			break
		}
		j.add(Bad, name+" não respondeu", j.away("O endereço existe, mas ninguém atende. Se os outros sites abrem, o problema é dele: tente mais tarde."))
	case uptime.StepSecure:
		switch {
		case wrongTime:
			j.add(Warn, "Com o relógio errado, a conexão segura com "+name+" falha", "Acerte o relógio primeiro, e confira de novo.")
		case r.CertBad == uptime.CertExpired:
			j.add(Bad, "O certificado de segurança de "+name+" venceu", "O navegador mostra um aviso no lugar da página. O problema é do site, e não do seu computador. "+theirs(p))
		case r.CertBad == uptime.CertName:
			j.add(Bad, "O certificado de segurança de "+name+" é de outro endereço", "O navegador mostra um aviso no lugar da página. Confira se o endereço está certo, e não prossiga se não for um site da instituição.")
		default:
			j.add(Bad, name+" não aceitou a conexão segura", "O problema é do site, e não do seu computador. "+theirs(p))
		}
	default:
		if r.Code >= 500 {
			j.add(Bad, fmt.Sprintf("%s respondeu com erro (%d): o problema é nele", name, r.Code), "Não é o seu computador. Espere alguns minutos e tente de novo. "+theirs(p))
			break
		}
		j.add(Bad, name+" desligou sem responder", "Espere alguns minutos e tente de novo. "+theirs(p))
	}
	return "", nil
}

// theirs: quem procurar quando o problema é do site.
func theirs(p *SiteProbe) string {
	if p.Name != "" {
		return "Continua assim? Avise a equipe de TI."
	}
	return "Continua assim? Só quem cuida do site resolve."
}

// away acrescenta a VPN quando o computador parece estar fora da instituição.
func (j *judge) away(text string) string {
	if j.outside() {
		return text + " " + useVPN
	}
	return text
}

func (j *judge) cannotTell(name string) (string, []string) {
	j.add(Unknown, "Não dá para conferir "+name+" daqui", "O caminho até a internet pede a sua conta, e só o navegador a entrega.")
	return "", browserTips(j.OS)
}

// opened: o site abriu daqui. O que sobra é o navegador, ou a própria página.
func (j *judge) opened(name string, r uptime.Result) (string, []string) {
	switch {
	case r.AsksCert:
		j.add(OK, name+" respondeu, e pede o certificado digital", "Ligue o token antes de abrir a página. Se já está ligado, volte e escolha “O certificado digital ou o token não funciona”.")
	case r.Code == 404 || r.Code == 410:
		j.add(Warn, name+" abriu, mas essa página não existe mais", "Comece pela página inicial do site. Se veio de um favorito, apague-o e grave de novo.")
	case r.UnknownCA:
		j.add(Warn, "O navegador pode dizer que "+name+" não é seguro", "Este computador não conhece quem assinou o certificado do site. Se é um site da instituição, quem resolve é a TI; se não é, não prossiga.")
	case r.Took >= uptime.SlowTime:
		j.add(Warn, fmt.Sprintf("%s abriu, mas demorou %d segundos", name, int(r.Took/time.Second)), "O site está lento agora. Espere um pouco antes de repetir a operação.")
	default:
		j.add(OK, name+" abre deste computador", "")
	}
	return name + " abre deste computador: o problema deve estar no navegador", browserTips(j.OS)
}

func browserTips(os string) []string {
	reload, private := "Ctrl+F5", "Ctrl+Shift+N; no Firefox, Ctrl+Shift+P"
	if os == "darwin" {
		reload, private = "⌘+Shift+R", "⌘+Shift+N; no Firefox, ⌘+Shift+P"
	}
	return []string{
		"Na página, aperte " + reload + ": ela é buscada de novo, sem o que ficou guardado.",
		"Abra uma janela anônima (" + private + ") e tente ali. Abriu? O problema é o que o navegador guardou do site: limpe os dados dele.",
		"Feche o navegador inteiro e abra de novo, ou tente em outro.",
	}
}

// clockOf: "09:12", ou "22/12 09:12" quando não foi hoje.
func clockOf(at, now time.Time, loc *time.Location) string {
	at, now = at.In(loc), now.In(loc)
	if at.YearDay() == now.YearDay() && at.Year() == now.Year() {
		return at.Format("15:04")
	}
	return at.Format("02/01 15:04")
}
