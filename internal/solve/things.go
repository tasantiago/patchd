package solve

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/diag"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/protocol"
)

// As abas da Central que ajudam.
const (
	TabPrinters = "impressoras"
	TabUpdates  = "atualizacoes"
	TabReboot   = "reinicio"
)

const (
	queueStuck = 10 // minutos na fila: ninguém está só esperando a vez
	crashShown = 3
)

// --- impressora -----------------------------------------------------------------------

// printerDo: o que fazer com o que a impressora avisa (internal/diag, printerProblem).
var printerDo = []struct{ word, do string }{
	{"pouco papel", ""}, {"pouco toner", ""},
	{"sem papel", "Ponha papel na bandeja, sem passar da marca."},
	{"sem toner", "Peça a troca à equipe de TI."},
	{"atolado", "Abra a tampa indicada e puxe o papel devagar, com as duas mãos, no sentido em que ele anda."},
	{"tampa", "Feche a tampa até ouvir o clique."},
	{"saída cheia", "Tire as folhas da bandeja de saída."},
	{"fora do ar", "Veja se ela está ligada e com o cabo de rede. Se está, desligue, espere 10 segundos e ligue de novo."},
	{"parada", "Desligue a impressora, espere 10 segundos e ligue de novo."},
	{"manutenção", callTheDesk},
}

func (j *judge) printer() (fine string, try []string) {
	p := j.Printing
	if p == nil {
		j.add(Unknown, "Não deu para ler as impressoras deste computador agora", "")
		return "", printerTips(j.Offered)
	}
	if p.Running != nil && !*p.Running {
		j.add(Bad, "A impressão deste computador está parada", "Reiniciar o computador também resolve.").Fix = jobs.QuickFixPrint
		return "", nil
	}
	paper := slices.IndexFunc(p.Printers, func(x protocol.DiagPrinter) bool {
		return strings.EqualFold(x.Name, j.Default) || j.Default == "" && x.Default
	})
	switch {
	case len(p.Printers) == 0:
		c := j.add(Bad, "Nenhuma impressora na sua conta, neste computador", "Adicione a mais perto de você na aba Impressoras.")
		if c.Tab = TabPrinters; !j.Offered {
			c.Tab, c.Do = "", "Abra um chamado dizendo onde você trabalha: a TI diz qual é a mais perto."
		}
	case j.Default != "" && paper < 0 && diag.VirtualPrinter(j.Default):
		c := j.add(Warn, "A sua impressora padrão grava um arquivo, e não usa papel: "+j.Default, "Ao imprimir, escolha a impressora de papel na lista, ou troque a padrão.")
		if j.Offered {
			c.Tab = TabPrinters
		}
	case paper >= 0:
		j.usual(p.Printers[paper])
	case j.Default == "":
		c := j.add(Warn, "Nenhuma das suas impressoras é a padrão", "Ao imprimir, escolha uma na lista. Sem a padrão, há programa que não imprime.")
		if j.Offered {
			c.Tab = TabPrinters
		}
	}
	switch {
	case p.Jobs > 0 && p.OldestMinutes >= queueStuck:
		j.add(Bad, fmt.Sprintf("%s na fila, e o mais antigo espera há %s", documents(p.Jobs), span(time.Duration(p.OldestMinutes)*time.Minute)), "Um documento preso segura todos os outros.").Fix = jobs.QuickFixPrint
	case p.Jobs > 0:
		j.add(Warn, documents(p.Jobs)+" na fila agora", "Espere um pouco: pode ser a vez de outra pessoa.")
	default:
		j.add(OK, "Nada preso na fila de impressão", "")
	}
	return "Neste computador, a impressão está em ordem", printerTips(j.Offered)
}

// usual: a impressora padrão, em que os documentos caem sem a pessoa escolher.
func (j *judge) usual(x protocol.DiagPrinter) {
	name := "A sua impressora padrão, " + x.Name + ","
	switch {
	case j.Server != "":
		j.add(Bad, "O servidor das impressoras ("+j.Server+") não respondeu", j.away("Todas as que passam por ele param juntas. "+callTheDesk))
	case x.Problem != "":
		state, do := Bad, ""
		for _, d := range printerDo {
			if strings.Contains(x.Problem, d.word) {
				if do = d.do; strings.HasPrefix(d.word, "pouco") {
					state = Warn
				}
				break
			}
		}
		j.add(state, name+" avisa: "+x.Problem, do)
	default:
		j.add(OK, name+" não avisa de nenhum problema", "")
	}
}

func documents(n int) string {
	if n == 1 {
		return "1 documento"
	}
	return fmt.Sprintf("%d documentos", n)
}

func printerTips(offered bool) []string {
	t := []string{"Veja na própria impressora: ligada, com papel, sem luz vermelha nem mensagem no visor.",
		"Imprima de novo e confira, na janela de imprimir, o nome da impressora escolhida."}
	if offered {
		return append(t, "Tente em outra: a aba Impressoras mostra as mais perto de você.")
	}
	return append(t, "Tente em outra impressora.")
}

// --- pasta de rede --------------------------------------------------------------------

func (j *judge) folder() (fine string, try []string) {
	if !j.network() {
		return "", nil
	}
	j.clock()
	missing, enter := "Abra um chamado dizendo o nome da pasta que falta.", "Abra pelo gerenciador de arquivos"
	if j.OS == "windows" {
		missing, enter = "Se você usava uma letra (M:, P:), abra um chamado dizendo qual era e o nome da pasta.", "Entre por Este Computador"
	}
	fine = "As suas pastas de rede abrem"
	if j.SharesErr != nil {
		fine = ""
		j.add(Unknown, "Não deu para ler as pastas de rede da sua conta agora", "")
	} else if len(j.Shares) == 0 {
		j.add(Warn, "Nenhuma pasta de rede na sua conta, neste computador", missing)
	}
	// As do mesmo servidor caído são um problema só.
	dead := map[string][]string{}
	var order []string
	for _, s := range j.Shares {
		name := shareName(s.DiagShare)
		if s.Problem == protocol.ShareNoName || s.Problem == protocol.ShareNoServer {
			h := shareServer(s.Path)
			if dead[h] == nil {
				order = append(order, h)
			}
			dead[h] = append(dead[h], name)
			continue
		}
		c := j.share(name, s.Problem)
		if s.Problem == "" && s.Off {
			c.State, c.Title, c.Do, c.Drive = Warn, name+" está desligada, mas a pasta responde", "Ligue de novo: ela volta a aparecer em Este Computador.", s.Drive
		}
	}
	for _, h := range order {
		j.add(Bad, "O servidor "+h+" não respondeu: "+list(dead[h])+" não "+abre(len(dead[h])), j.away("Não é o seu computador se quem está perto também não abre. "+callTheDesk))
	}
	return fine, []string{
		enter + ": um atalho antigo pode apontar para um lugar que mudou.",
		"É só um arquivo? Outra pessoa pode estar com ele: confira " + other(Busy) + ".",
		"A pasta que falta não está na lista acima? Abra um chamado dizendo o nome dela.",
	}
}

func abre(n int) string {
	if n == 1 {
		return "abre"
	}
	return "abrem"
}

func shareName(s protocol.DiagShare) string {
	if s.Drive == "" {
		return s.Path
	}
	return s.Drive + " (" + s.Path + ")"
}

func shareServer(path string) string {
	h, _, _ := strings.Cut(strings.TrimLeft(strings.ReplaceAll(path, "/", `\`), `\`), `\`)
	h, _, _ = strings.Cut(h, ":")
	return h
}

func list(l []string) string {
	if len(l) < 2 {
		return strings.Join(l, "")
	}
	return strings.Join(l[:len(l)-1], ", ") + " e " + l[len(l)-1]
}

const afterChange = "Se você trocou a senha há pouco, saia da sessão e entre de novo com a senha nova."

func (j *judge) share(name, problem string) *Check {
	switch problem {
	case "":
		return j.add(OK, name+" abre", "")
	case protocol.ShareGone:
		return j.add(Bad, name+" não existe mais nesse lugar", "Ela pode ter mudado de nome ou de servidor. "+callTheDesk)
	case protocol.ShareDenied:
		return j.add(Bad, name+" não aceita a sua conta", "Quem dá a permissão é o responsável pela pasta. No chamado, diga o nome dela e para que você precisa.")
	case protocol.SharePassword:
		return j.add(Bad, name+" recusou a sua senha", afterChange)
	case protocol.ShareExpired:
		return j.add(Bad, name+" não abre porque a sua senha venceu", "Troque a senha, saia da sessão e entre de novo.")
	case protocol.ShareLocked:
		return j.add(Bad, name+" não abre porque a sua conta está bloqueada", "Peça o desbloqueio à equipe de TI.")
	case protocol.ShareConflict:
		return j.add(Bad, name+": o computador já entrou nesse servidor com outra conta", "Reinicie o computador e abra a pasta antes de qualquer outra coisa.")
	case protocol.ShareClock:
		c := j.add(Bad, name+" não abre porque o relógio deste computador está errado", "")
		c.Fix = jobs.QuickFixClock
		return c
	case protocol.ShareNoDomain:
		return j.add(Bad, name+": nenhum servidor confirmou a sua conta", j.away("O computador não conseguiu falar com quem confere as senhas. "+callTheDesk))
	case protocol.ShareSlow:
		return j.add(Bad, name+" demorou demais para abrir", j.away("O servidor pode estar sobrecarregado. Tente de novo em alguns minutos."))
	}
	return j.add(Bad, name+" não abre", callTheDesk)
}

// --- senha ----------------------------------------------------------------------------

func (j *judge) password() (fine string, try []string) {
	account, pass := j.takeMine("conta"), j.takeMine("senha")
	j.clock()
	j.typing()
	fine = "A sua conta não está bloqueada, e a senha está valendo"
	if !account && !pass {
		fine = ""
		j.add(Unknown, "Não deu para conferir a sua conta agora", "Quem responde é o servidor da instituição, e só dentro da rede dela ou com a VPN ligada.")
	} else if j.outside() {
		j.add(Warn, "Você está fora da rede da instituição", "A senha nova só chega a este computador com a VPN ligada: até lá, ele pede a antiga.")
	}
	typed := "Veja se o Caps Lock está desligado e o Num Lock, ligado."
	if j.Ease != nil && j.Ease.Read { // já foi visto
		typed = "Clique no desenho do olho, ao lado da senha, e veja se sai o que você digita."
	}
	return fine, []string{
		typed,
		"Trocou a senha há pouco? Saia da sessão e entre de novo, e troque também no celular: um aparelho com a senha antiga bloqueia a conta.",
		"Veja qual senha a tela pede: há sistemas com uma senha só deles.",
	}
}

// --- certificado digital --------------------------------------------------------------

func (j *judge) certificate() (fine string, try []string) {
	fine = "O certificado está valendo, e o computador o vê"
	switch has := j.takeMine("certificado"); {
	case has:
	case j.OS != "windows": // o agente só vê os certificados do Windows
		fine = ""
		j.add(Unknown, "Neste sistema, o patchd não vê os certificados digitais", "Confira a validade no programa do token.")
	default:
		j.add(Warn, "Nenhum certificado digital da sua conta neste computador", "Ligue o token na entrada USB e espere a luz dele parar de piscar. Se ele nunca foi usado aqui, a TI precisa instalar o programa dele.")
	}
	if j.ReadersOK {
		with, empty := []string{}, []string{}
		for _, r := range j.Readers {
			if r.Card {
				with = append(with, r.Name)
			} else {
				empty = append(empty, r.Name)
			}
		}
		switch {
		case len(with) > 0:
			j.add(OK, "O computador vê o token: "+list(with), "")
		case len(empty) > 0:
			j.add(Warn, "A leitora está ligada, mas sem cartão: "+list(empty), "Encaixe o cartão com o chip para dentro, até o fim.")
		default:
			j.add(Warn, "O computador não vê nenhum token nem leitora", "Se o seu certificado fica num token, ligue-o direto no computador, sem extensão, e experimente outra entrada USB.")
		}
	}
	j.clock()
	return fine, []string{
		"Feche o navegador inteiro e abra de novo com o token já ligado: ele só procura o certificado ao abrir.",
		"Na janela de escolha, veja se é o certificado novo, e não um que já venceu.",
		"Errou o PIN várias vezes? O token se bloqueia, e só a certificadora desbloqueia.",
	}
}

// --- programa -------------------------------------------------------------------------

func (j *judge) program() (fine string, try []string) {
	j.hung()
	shown, broken := 0, 0
	for _, c := range j.Crashes {
		switch c.Kind {
		case protocol.DiagCrashApp, protocol.DiagCrashHang, protocol.DiagCrashOOM:
		case protocol.DiagCrashSystem, protocol.DiagCrashPower:
			broken += max(1, c.Count)
			continue
		default:
			continue
		}
		if shown++; shown > crashShown {
			continue
		}
		name := AppName(c.Name)
		what, do := " fechou sozinho ", "Abra de novo. Se ele oferecer recuperar o arquivo, aceite."
		switch c.Kind {
		case protocol.DiagCrashHang:
			what = " parou de responder "
		case protocol.DiagCrashOOM:
			what, do = " foi fechado por falta de memória ", "Feche outros programas antes de abri-lo."
		}
		when := dayOf(c.Last, j.Now, j.Loc) // "hoje às 09:12", "em 20/12"
		if c.Count > 1 {
			when = times(c.Count) + " nesta semana, a última " + when
		}
		x := j.add(Bad, name+what+when, do)
		if hasUpdate(name, j.Updates) {
			x.Do, x.Tab = "Há uma versão nova dele na Central, e é o que costuma resolver.", TabUpdates
		}
	}
	fine = "Nenhum programa fechou sozinho neste computador nesta semana"
	if !j.CrashesOK {
		fine = ""
		j.add(Unknown, "Não deu para ver o que fechou neste computador", "")
	} else if shown == 0 {
		j.add(OK, "Nenhum programa fechou sozinho nesta semana", "")
	}
	if broken > 0 {
		j.add(Warn, "O computador inteiro travou ou desligou "+times(broken)+" nesta semana", "Não é só o programa. "+callTheDesk)
	}
	if j.Reboot {
		j.add(Warn, "O computador espera um reinício para terminar uma atualização", "Até lá, um programa pode ficar pela metade.").Tab = TabReboot
	}
	j.takeMine("disco")
	return fine, []string{
		"Feche o programa e abra de novo. Se ele não fecha, reinicie o computador.",
		"Abre com um arquivo e com outro não? O problema é o arquivo: peça a quem mandou para mandar de novo.",
		"Apareceu uma mensagem de erro? Cole o texto na busca, em Outro problema: muitos códigos têm explicação. Se não der para copiar, fotografe a tela.",
	}
}

func times(n int) string {
	if n <= 1 {
		return "uma vez"
	}
	return fmt.Sprintf("%d vezes", n)
}

// appNames: os executáveis que não dizem o nome do programa.
var appNames = map[string]string{"winword": "Word", "excel": "Excel", "powerpnt": "PowerPoint", "outlook": "Outlook", "olk": "Outlook", "msaccess": "Access", "onenote": "OneNote", "ms-teams": "Teams",
	"msteams": "Teams", "chrome": "Google Chrome", "msedge": "Microsoft Edge", "firefox": "Firefox", "acrobat": "Adobe Acrobat", "acrord32": "Adobe Reader", "soffice.bin": "LibreOffice", "soffice": "LibreOffice",
	"explorer": "Explorador de Arquivos", "javaw": "Java", "java": "Java", "thunderbird": "Thunderbird", "code": "Visual Studio Code",
	"msedgewebview2": "Microsoft Edge, dentro de outro programa", "zoom": "Zoom", "windowscamera": "Câmera", "notepad": "Bloco de Notas", "systemsettings": "Configurações", "whatsapp.root": "WhatsApp",
	// No Linux, o programa tem outro nome na tela. Sem quem receba a queda, o núcleo só diz a parte que errou (o processo de uma aba).
	"gnome-shell": "Ambiente gráfico (GNOME)", "cinnamon": "Ambiente gráfico (Cinnamon)", "plasmashell": "Ambiente gráfico (Plasma)", "nautilus": "Arquivos", "nemo": "Arquivos", "caja": "Arquivos", "thunar": "Arquivos",
	"evince": "Visualizador de documentos", "papers": "Visualizador de documentos", "eog": "Visualizador de imagens", "loupe": "Visualizador de imagens", "gedit": "Editor de texto", "gnome-text-editor": "Editor de texto",
	"gnome-calculator": "Calculadora", "gnome-control-center": "Configurações", "gnome-terminal-server": "Terminal", "ptyxis": "Terminal", "gnome-software": "Programas", "snap-store": "Central de aplicativos",
	"google-chrome": "Google Chrome", "chromium-browser": "Chromium", "chromium": "Chromium", "firefox-bin": "Firefox", "firefox-esr": "Firefox", "web content": "Firefox", "isolated web co": "Firefox", "webextensions": "Firefox",
	"teams-for-linux": "Teams", "thunderbird-bin": "Thunderbird", "libreoffice": "LibreOffice"}

// AppName: o nome que a pessoa conhece.
func AppName(exe string) string {
	k := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(exe)), ".exe")
	if n := appNames[k]; n != "" {
		return n
	}
	if len(exe) > 4 && strings.EqualFold(exe[len(exe)-4:], ".exe") {
		return exe[:len(exe)-4]
	}
	return exe
}

// hasUpdate: um dos programas com versão nova é este. A palavra inteira, para "Java" não achar "JavaScript".
func hasUpdate(name string, updates []string) bool {
	n := plain(name)
	if len(n) < 3 {
		return false
	}
	for _, u := range updates {
		if p := plain(u); p == n || strings.HasPrefix(p, n+" ") || strings.HasSuffix(p, " "+n) || strings.Contains(p, " "+n+" ") {
			return true
		}
	}
	return false
}
