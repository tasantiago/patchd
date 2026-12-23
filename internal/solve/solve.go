// Package solve é o "Resolver um problema" da Central (docs/resolver.md): a pessoa diz o que não funciona com
// as palavras dela, e o computador confere sozinho o que costuma explicar aquilo. Aqui fica só a decisão, sem
// ler nada: quem lê é a Central, com a conta da própria pessoa, e o agente deste computador. Nada do que é
// conferido vai ao servidor.
package solve

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/deskapps"
	"github.com/tasantiago/patchd/internal/diag"
	"github.com/tasantiago/patchd/internal/ease"
	"github.com/tasantiago/patchd/internal/inuse"
	"github.com/tasantiago/patchd/internal/lostfile"
	"github.com/tasantiago/patchd/internal/netshare"
	"github.com/tasantiago/patchd/internal/pendrive"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/screens"
	"github.com/tasantiago/patchd/internal/smartcard"
	"github.com/tasantiago/patchd/internal/sound"
)

// Os problemas.
const (
	Site        = "site"
	Internet    = "internet"
	Printer     = "impressora"
	Folder      = "pasta"
	Password    = "senha"
	Certificate = "certificado"
	Program     = "programa"
	Slow        = "lento"
	Sound       = "som"
	Webcam      = "camera"
	VPN         = "vpn"
	File        = "arquivo"
	Display     = "tela"
	Keyboard    = "teclado"
	Looks       = "aparencia"
	Busy        = "ocupado"
	Stick       = "pendrive"
)

// Symptom é um problema nas palavras de quem usa o computador.
type Symptom struct {
	ID, Label, Hint string
	Category        string // o assunto, num pedido de ajuda (protocol.HelpCategories)
	words           string // o que a pessoa costuma escrever, sem acento
}

// Groups: a lista inteira, na ordem da tela. Todo problema está em um grupo.
var Groups = []struct {
	Title string
	IDs   []string
}{
	{"Internet e sistemas", []string{Site, Internet, VPN, Folder}},
	{"O computador", []string{Slow, Keyboard, Looks, Display, Sound, Webcam, Printer, Stick}},
	{"Arquivos e programas", []string{File, Busy, Program}},
	{"Senha e certificado", []string{Password, Certificate}},
}

// Symptoms são todos.
var Symptoms = []Symptom{
	{Site, "Um site ou sistema não abre", "O computador tenta abrir e diz onde parou: aqui, na rede ou no próprio site.", "internet",
		"site sistema pagina navegador portal intranet abre abrir entrar chrome edge firefox link endereco processo"},
	{Internet, "Estou sem internet, ou ela cai", "Confere o cabo ou o Wi-Fi e o caminho até a rede.", "internet",
		"internet rede wifi wi-fi sem-fio cabo conexao caiu cai desconecta sinal"},
	{VPN, "A VPN não conecta", "Confere a sua internet, o servidor da VPN, o programa e a última tentativa.", "acesso",
		"vpn conecta conectar conexao casa remoto remota teletrabalho home office forticlient fortinet globalprotect anyconnect cisco openvpn wireguard tunel"},
	{Slow, "O computador está lento, ou travou", "Confere o que está pesando, o que parou de responder e há quanto tempo ele não reinicia.", "lento",
		"lento lentidao devagar travou trava travando travado congelou congela demora demorado pesado memoria processador esquenta barulho responde"},
	{Printer, "A impressora não imprime", "Confere a sua impressora padrão, a fila e o servidor de impressão.", "impressora",
		"impressora imprimir imprime impressao papel fila toner scanner digitalizar"},
	{Folder, "Uma pasta de rede não abre", "Confere cada pasta da sua conta e diz por que não abre.", "acesso",
		"pasta pastas rede unidade letra servidor compartilhada compartilhamento disco sumiu"},
	{File, "Não acho um arquivo", "Mostra o que você abriu há pouco, o que foi para a Lixeira e o que ficou sem salvar.", "programa",
		"arquivo arquivos documento sumiu sumiram perdi perdido apaguei apagado apagar excluir excluido deletei lixeira salvei salvar salvo rascunho recuperar restaurar planilha acho achar encontro encontrar onde"},
	{Busy, "Um arquivo só abre para leitura, ou está em uso", "Confere os últimos que você abriu, e diz quem está com eles.", "programa",
		"arquivo planilha documento leitura somente uso usando aberto bloqueado bloqueada trancado travado edicao editar outro usuario ocupado protegido protegida copia gravar permissao"},
	{Password, "Minha senha não é aceita", "Confere se a conta está bloqueada e se a senha venceu.", "acesso",
		"senha login logar entrar conta usuario bloqueada bloqueado bloqueio acesso esqueci expirou venceu"},
	{Certificate, "O certificado digital ou o token não funciona", "Confere a validade e se o computador vê o token.", "acesso",
		"certificado token cartao leitora assinar assinatura assinador digital pin"},
	{Sound, "Não ouço nada, ou ninguém me ouve", "Confere o som, o fone e o microfone.", "equipamento",
		"som audio volume mudo ouco ouve ouvir escuta escuto escutar fone headset alto-falante caixa microfone mic reuniao teams zoom meet"},
	{Webcam, "A câmera não aparece", "Confere se o computador vê a câmera e quem a está usando.", "equipamento",
		"camera webcam video imagem reuniao teams zoom meet"},
	{Display, "O projetor ou o segundo monitor não aparece", "Confere se o computador vê a outra tela e como a está usando.", "equipamento",
		"projetor datashow monitor tela telas televisao tv hdmi vga displayport duplicar estender espelhar repetir segunda apresentacao preta reuniao sala"},
	{Keyboard, "O teclado ou o mouse está estranho", "Troca as letras, não escreve, botões trocados: confere o que ficou ligado.", "equipamento",
		"teclado tecla teclas letra letras escreve escrever digita digitar acento acentos cedilha interrogacao maiuscula maiusculas caps numero numeros numerico mouse botao botoes clique cursor setinha trocado trocando"},
	{Looks, "A tela ficou estranha", "Virou, mudou de cor ou de tamanho, sumiram os ícones: confere o que mudou.", "equipamento",
		"tela virou virada cabeca lado invertida invertido cor cores preto branco cinza contraste lupa zoom enorme grande grandes pequena pequenas letras ampliada resolucao borrada embacada icones barra tarefas sumiu sumiram narrador falando sozinho"},
	{Stick, "O pen drive não aparece", "Confere se o computador o vê, se dá para ler e se a TI o permite aqui.", "equipamento",
		"pen drive pendrive usb hd externo disco reconhece reconhecido reconhecer formatar formatado memoria cartao entrada espetar"},
	{Program, "Um programa fecha sozinho ou não abre", "Confere o que fechou nesta semana, o que parou de responder e se há versão nova.", "programa",
		"programa aplicativo fecha fechou trava travou abre erro excel word outlook office pdf"},
}

// ByID acha o problema.
func ByID(id string) (Symptom, bool) {
	i := slices.IndexFunc(Symptoms, func(s Symptom) bool { return s.ID == id })
	if i < 0 {
		return Symptom{}, false
	}
	return Symptoms[i], true
}

// other cita outro problema da lista numa dica; Tips o acha de novo, e a tela faz dele um botão.
func other(id string) string {
	s, _ := ByID(id)
	return "“" + s.Label + "”"
}

// Tip é um pedaço de dica. ID: leva a esse problema.
type Tip struct{ Text, ID string }

// Tips separa os problemas citados numa dica.
func Tips(s string) (out []Tip) {
	text := ""
	for s != "" {
		before, rest, ok := strings.Cut(s, "“")
		name, after, closed := strings.Cut(rest, "”")
		i := slices.IndexFunc(Symptoms, func(x Symptom) bool { return x.Label == name })
		switch {
		case !ok || !closed:
			text, s = text+s, ""
		case i < 0:
			text, s = text+before+"“"+name+"”", after
		default:
			if text += before; text != "" {
				out = append(out, Tip{Text: text})
			}
			out, text, s = append(out, Tip{Text: name, ID: Symptoms[i].ID}), "", after
		}
	}
	if text != "" {
		out = append(out, Tip{Text: text})
	}
	return out
}

var noAccent = strings.NewReplacer("á", "a", "à", "a", "â", "a", "ã", "a", "é", "e", "ê", "e", "í", "i", "ó", "o", "ô", "o", "õ", "o", "ú", "u", "ü", "u", "ç", "c")

func plain(s string) string { return noAccent.Replace(strings.ToLower(s)) }

// Find: os problemas que combinam com o que a pessoa escreveu, o melhor na frente. A busca é aqui: o que ela
// escreve não sai do computador.
func Find(text string) []Symptom {
	type hit struct {
		s     Symptom
		score int
	}
	var hits []hit
	asked := strings.FieldsFunc(plain(text), func(r rune) bool { return !strings.ContainsRune("abcdefghijklmnopqrstuvwxyz0123456789-", r) })
	for _, s := range Symptoms {
		score := 0
		for _, w := range asked {
			if len(w) < 3 {
				continue
			}
			for _, k := range strings.Fields(s.words) {
				if w == k {
					score += 2
				} else if len(w) >= 5 && len(k) >= 5 && (strings.HasPrefix(k, w[:5]) || strings.HasPrefix(w, k[:5])) {
					score++
				} else {
					continue
				}
				break
			}
		}
		if score > 0 {
			hits = append(hits, hit{s, score})
		}
	}
	slices.SortStableFunc(hits, func(a, b hit) int { return cmp.Compare(b.score, a.score) })
	out := make([]Symptom, 0, len(hits))
	for _, h := range hits {
		out = append(out, h.s)
	}
	return out
}

// Como está uma conferência, da pior para a melhor.
const (
	Bad     = "problema"
	Warn    = "atencao"
	Unknown = "nao-sei"
	OK      = "ok"
)

func rank(state string) int { return slices.Index([]string{Bad, Warn, Unknown, OK}, state) }

// Check é uma coisa conferida.
type Check struct {
	State, Title string
	Do           string // o que fazer
	Fix          string // a correção rápida que resolve (a tela só a oferece se a TI liberou)
	Tab          string // a aba da Central que ajuda
	Drive        string // a letra que dá para ligar de novo
	Act          string // o que a Central faz com um clique ("encerrar:excel.exe")
	Note         string // o que só interessa a quem atende: vai no chamado
	Tip          bool   // é uma ajuda, e não algo conferido: não vai no chamado
}

// O que vem antes dos dois-pontos em Check.Act.
const (
	ActUnmute = "ligar"    // o som ou o microfone (internal/sound)
	ActOpen   = "abrir"    // a tela do sistema que cuida disto
	ActClose  = "fechar"   // um programa, que ainda pergunta se é para salvar
	ActKill   = "encerrar" // um programa que parou de responder
	ActShow   = "mostrar"  // a pasta, com o arquivo marcado
	ActTrash  = "lixeira"
	ActScreen = "tela"       // repetir ou estender
	ActTurn   = "desvirar"   // a tela que está virada
	ActOff    = "desligar"   // um recurso que um atalho ligou (internal/ease)
	ActLayout = "arranjo"    // outro teclado, dos que a conta já tem
	ActPage   = "configurar" // a tela do sistema que cuida disto, ou o teclado virtual
)

// Evidence é o que se leu. O que não foi lido fica vazio, e o texto diz que não deu para conferir.
type Evidence struct {
	Now  time.Time
	Loc  *time.Location
	OS   string              // GOOS
	Net  *protocol.MyNetwork // a rede, pelo agente; nil: não deu
	Mine []protocol.MyItem   // a conta, a senha, o certificado e o disco, pelo agente

	Printing *protocol.DiagPrinting // com a conta da pessoa: as impressoras dela
	Default  string                 // a impressora padrão
	Server   string                 // o servidor dela, quando não respondeu
	Offered  bool                   // a Central tem a aba Impressoras

	Shares    []netshare.Own
	SharesErr error
	Readers   []smartcard.Reader
	ReadersOK bool // o sistema sabe dizer
	Crashes   []protocol.DiagCrash
	CrashesOK bool
	Updates   []string   // os programas com versão nova na Central
	Reboot    bool       // há um reinício pendente
	Site      *SiteProbe // o site; na VPN, o que a TI vê dela, se está na lista de sistemas
	VPNs      []VPNProbe
	VPNsErr   error

	Screens   *screens.State   // nil: não deu
	Ease      *ease.State      // idem
	Files     *lostfile.Result // nil: este sistema não diz
	FileWords string           // o que a pessoa lembra do nome
	InUse     []inuse.File     // os últimos abertos, e quem está com eles
	InUseOK   bool
	Sticks    *pendrive.State // nil: não deu

	Load     *protocol.DiagLoad // nil: não deu
	Programs []diag.Program     // o que está rodando, somado por programa, o maior em memória na frente
	Open     []deskapps.App     // os que têm janela na tela da pessoa (Windows)
	BootAt   *time.Time
	Sound    *sound.State
}

// Report é o resultado: o que explica o problema na frente, e o que tentar quando nada explicou.
type Report struct {
	Symptom string
	About   string // o site, quando é um
	At      time.Time
	Head    string
	State   string
	Checks  []Check
	Try     []string
	Files   []FileGroup
	found   []string // quantos arquivos em cada lugar
}

// Judge decide. Cada problema devolve o que dizer quando nada o explica (vazio: faltou ler o principal) e o
// que tentar então.
func Judge(symptom string, e Evidence) Report {
	if e.Loc == nil {
		e.Loc = time.Local
	}
	r := Report{Symptom: symptom, At: e.Now}
	j := &judge{Evidence: e}
	var fine string
	switch symptom {
	case Site:
		if e.Site != nil {
			r.About = e.Site.About()
		}
		fine, r.Try = j.site()
	case Internet:
		fine, r.Try = j.internet()
	case VPN:
		fine, r.Try = j.vpn()
	case File:
		fine, r.Try = j.file(&r)
	case Busy:
		fine, r.Try = j.busy()
	case Display:
		fine, r.Try = j.screen()
	case Keyboard:
		fine, r.Try = j.keyboard()
	case Stick:
		fine, r.Try = j.stick()
	case Looks:
		fine, r.Try = j.looks()
	case Printer:
		fine, r.Try = j.printer()
	case Folder:
		fine, r.Try = j.folder()
	case Password:
		fine, r.Try = j.password()
	case Certificate:
		fine, r.Try = j.certificate()
	case Program:
		fine, r.Try = j.program()
	case Slow:
		fine, r.Try = j.slow()
	case Sound:
		fine, r.Try = j.sound()
	case Webcam:
		fine, r.Try = j.webcam()
	}
	slices.SortStableFunc(j.list, func(a, b Check) int { return cmp.Compare(rank(a.State), rank(b.State)) })
	r.Checks, r.Head, r.State = j.list, fine, OK
	if len(j.list) == 0 {
		return r
	}
	switch top := j.list[0]; {
	case top.State == Bad:
		r.Head, r.State, r.Try = top.Title, Bad, nil
	case top.State == Warn:
		r.Head, r.State = top.Title, Warn
	case fine == "": // o que decidiria não foi lido: não se diz que está tudo bem
		r.Head, r.State = top.Title, Unknown
	}
	return r
}

type judge struct {
	Evidence
	list []Check
}

func (j *judge) add(state, title, do string) *Check {
	j.list = append(j.list, Check{State: state, Title: title, Do: do})
	return &j.list[len(j.list)-1]
}

// words dos estados, no texto do chamado.
var stateWords = map[string]string{Bad: "problema", Warn: "atenção", Unknown: "não deu para conferir", OK: "ok"}

// Text é o resultado em texto puro, para o chamado: quem atende começa de onde a pessoa parou.
func (r Report) Text(loc *time.Location) string {
	var b strings.Builder
	s, _ := ByID(r.Symptom)
	b.WriteString(s.Label)
	if r.About != "" {
		b.WriteString(": " + r.About)
	}
	fmt.Fprintf(&b, "\nConferido no computador em %s:\n", r.At.In(loc).Format("02/01/2006 15:04"))
	if r.Symptom != File && !slices.ContainsFunc(r.Checks, func(c Check) bool { return !c.Tip }) { // nada de errado para listar: vai a conclusão
		fmt.Fprintf(&b, "- [%s] %s\n", stateWords[r.State], r.Head)
	}
	for _, c := range r.Checks {
		if c.Tip {
			continue
		}
		fmt.Fprintf(&b, "- [%s] %s", stateWords[c.State], c.Title)
		if c.Note != "" {
			b.WriteString(" (" + c.Note + ")")
		}
		b.WriteString("\n")
	}
	b.WriteString(r.filesText())
	return b.String()
}

// Offers diz se a ação saiu deste resultado: o que não saiu dele não se faz.
func (r *Report) Offers(act string) bool {
	return r != nil && act != "" && (slices.ContainsFunc(r.Checks, func(c Check) bool { return c.Act == act }) || slices.ContainsFunc(r.Files, func(g FileGroup) bool {
		return g.Act == act || slices.ContainsFunc(g.Rows, func(x FileRow) bool { return x.Act == act })
	}))
}

// mine: a leitura do agente com este nome.
func (j *judge) mine(id string) (protocol.MyItem, bool) {
	i := slices.IndexFunc(j.Mine, func(x protocol.MyItem) bool { return x.ID == id })
	if i < 0 {
		return protocol.MyItem{}, false
	}
	return j.Mine[i], true
}

// takeMine leva uma leitura do agente para o resultado. ok falso: não veio.
func (j *judge) takeMine(id string) bool {
	x, ok := j.mine(id)
	if !ok {
		return false
	}
	state := map[string]string{protocol.MyAct: Bad, protocol.MyWarn: Warn, protocol.MyFine: OK}[x.Level]
	c := j.add(cmp.Or(state, Unknown), x.Title, x.Do)
	if id == "disco" && c.State != OK {
		c.Tab = "espaco"
	}
	return true
}
