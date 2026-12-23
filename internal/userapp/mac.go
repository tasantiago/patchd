package userapp

import (
	"cmp"
	"context"
	"fmt"
	"net/http"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/localapi"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/ui"
)

// "Atualizar o Mac" (docs/macos.md): a atualização do macOS que a TI encomendou, para quem usa o Mac. Quem cuida dela é o
// agente. Aqui a pessoa vê em que pé está, o que falta e como fazer, e escolhe a que horas ser lembrada. Nenhuma senha passa
// por esta página: a autorização é na janela do próprio macOS. Funciona sem o servidor.

const (
	tabMac = "mac"
	// MacEvery: de quanto em quanto tempo o ícone pergunta ao agente se está na hora de lembrar.
	MacEvery = 10 * time.Minute
	// updatePane é a Atualização de Software, nos Ajustes do Sistema.
	updatePane = "x-apple.systempreferences:com.apple.Software-Update-Settings.extension"
	endOfDay   = 18 // a hora do "fim do dia"
	morning    = 9
)

// IcMac: o notebook com a seta que baixa.
var IcMac = ui.Icon(`<rect x="4.5" y="4.5" width="15" height="11" rx="1.5"/><path d="M2.5 19h19M12 7.2v5M9.8 10.2l2.2 2.2 2.2-2.2"/>`)

type macBefore struct {
	OK                       bool
	Title, Text, Href, Label string
}

type macLater struct {
	Value, Label string
	at           time.Time
}

type macPage struct {
	Title, Head, Class string
	Text               []string
	Percent            int
	Bar                bool
	Act                bool // é a vez da pessoa, e ela pode
	Silicon            bool
	Before             []macBefore
	Later              []macLater
	HelpHref, HelpText string
}

func (a *App) onMac() bool { return cmp.Or(a.system, runtime.GOOS) == "darwin" }

// myMac pergunta ao agente. nil: não há atualização para esta pessoa, ou o agente é anterior.
func (a *App) myMac(ctx context.Context, action string, at *time.Time) (*protocol.MyMac, localapi.Response, error) {
	r, err := a.Call(ctx, localapi.Request{Op: localapi.OpMacUpdate, Action: action, At: at})
	if err != nil || !r.OK {
		return nil, r, err
	}
	return r.MyMac, r, nil
}

// readMac: a atualização para a página. nil fora do macOS.
func (a *App) readMac(ctx context.Context) *protocol.MyMac {
	if !a.onMac() {
		return nil
	}
	m, _, _ := a.myMac(ctx, "", nil)
	return m
}

// macPage põe a aba no menu enquanto há uma atualização, o recado no alto das outras quando é a vez da pessoa, e a página.
// Ela não depende da loja: com o servidor mudo, ou o autoatendimento desligado, a Central abre nela.
func (a *App) macPage(d *pageData, m *protocol.MyMac, home bool) {
	if m == nil {
		if d.Tab == tabMac {
			if d.Tab = tabUpdates; d.Offline {
				d.Tab = tabSolve
			}
		}
		return
	}
	turn := m.Update.Phase == protocol.MacPerson
	d.Computer = append(d.Computer, tab{ID: tabMac, Label: "Atualizar o Mac", Alert: turn})
	if home && turn && d.Error != "" {
		d.Tab = tabMac
	}
	switch {
	case d.Tab == tabMac:
		d.Mac = a.macView(m, d)
	case turn && macCan(m):
		d.MacAsk = a.macAsk(m)
	}
}

// macCan: a pessoa consegue autorizar, ou não se sabe que não.
func macCan(m *protocol.MyMac) bool { return m.CanAuthorize == nil || *m.CanAuthorize }

var weekdays = [...]string{"domingo", "segunda-feira", "terça-feira", "quarta-feira", "quinta-feira", "sexta-feira", "sábado"}

// day diz o dia como a pessoa diria: "hoje", "amanhã" ou "quarta-feira, 30/12".
func (a *App) day(t time.Time) string {
	t = t.In(a.loc())
	now := a.now().In(a.loc())
	switch t.Format(time.DateOnly) {
	case now.Format(time.DateOnly):
		return "hoje"
	case now.AddDate(0, 0, 1).Format(time.DateOnly):
		return "amanhã"
	}
	return weekdays[t.Weekday()] + ", " + t.Format("02/01")
}

// dayTime: "hoje, às 18:00".
func (a *App) dayTime(t time.Time) string {
	return a.day(t) + ", às " + t.In(a.loc()).Format("15:04")
}

// macAsk é o pedido da TI, com o prazo.
func (a *App) macAsk(m *protocol.MyMac) string {
	u := m.Update
	switch {
	case u.Deadline == nil:
		return "A equipe de TI pede que este Mac passe para o " + u.Title + "."
	case a.now().Before(*u.Deadline):
		return "A equipe de TI pede que este Mac passe para o " + u.Title + " até " + a.dayTime(*u.Deadline) + "."
	}
	return "O prazo para este Mac passar para o " + u.Title + " acabou " + a.past(*u.Deadline) + ". Faça assim que puder."
}

// past: "hoje, às 18:00" ou "em 30/12".
func (a *App) past(t time.Time) string {
	if day := a.day(t); day == "hoje" {
		return a.dayTime(t)
	}
	return "em " + t.In(a.loc()).Format("02/01")
}

func (a *App) macView(m *protocol.MyMac, d *pageData) *macPage {
	u := m.Update
	p := &macPage{Title: u.Title, Class: "andamento", Percent: u.Percent, Silicon: m.AppleSilicon == nil || *m.AppleSilicon}
	size := ""
	if u.Size > 0 {
		size = " (" + macSize(u.Size) + ")"
	}
	switch u.Phase {
	case protocol.MacWaiting:
		p.Head = "O " + u.Title + " vem a seguir. Você não precisa fazer nada agora."
		p.Text = a.macWaits(m)
		if slices.Contains(u.Blockers, protocol.MacBlockSpace) {
			p.Head, p.Class = "O "+u.Title+" espera espaço no disco", "atencao"
			p.Before = append(p.Before, a.macSpace(u)...)
		}
		if slices.Contains(u.Blockers, protocol.MacBlockBattery) {
			p.Head, p.Class = "O "+u.Title+" espera o Mac na tomada", "atencao"
		}
	case protocol.MacDownloading:
		p.Head, p.Bar = "Baixando o "+u.Title+size+". Pode continuar trabalhando.", true
		p.Text = []string{"Se o Mac dormir ou for desligado, o download continua depois."}
	case protocol.MacInstalling:
		p.Head, p.Class = "Instalando o "+u.Title+". O Mac vai reiniciar: salve o que estiver aberto.", "atencao"
	case protocol.MacInstalled:
		p.Head, p.Class = "Pronto: este Mac já está no "+u.Title+".", "sucesso"
	case protocol.MacFailed:
		p.Head, p.Class = "A atualização para o "+u.Title+" não deu certo", "neutro"
		p.Text = []string{"A equipe de TI vê isto no painel dela. Você não precisa fazer nada."}
	default:
		a.macTurn(m, p, d)
	}
	return p
}

// macWaits: por que a encomenda espera.
func (a *App) macWaits(m *protocol.MyMac) (out []string) {
	for _, b := range m.Update.Blockers {
		switch b {
		case protocol.MacBlockTime:
			if m.Start != nil {
				out = append(out, "Começa "+a.dayTime(*m.Start)+". Deixe o Mac ligado na tomada.")
			}
		case protocol.MacBlockBattery:
			out = append(out, "Ligue o carregador, e o Mac segue sozinho.")
		case protocol.MacBlockHotspot:
			out = append(out, "A internet deste Mac vem de um celular. Para não gastar o seu plano, o download espera outra rede.")
		case protocol.MacBlockInUse:
			out = append(out, "Este Mac se atualiza sozinho quando ninguém estiver usando. No fim do dia, saia da sua conta e deixe o Mac ligado na tomada.")
		}
	}
	if len(m.Update.Blockers) == 0 && m.Update.Detail != "" {
		out = append(out, "A última tentativa não deu certo, e o Mac vai tentar de novo sozinho.")
	}
	return out
}

// macSize conta como o macOS mostra: 1 GB são 10^9 bytes.
func macSize(n int64) string {
	gb := float64(n) / 1e9
	if gb >= 10 {
		return fmt.Sprintf("%.0f GB", gb)
	}
	return strings.Replace(fmt.Sprintf("%.1f GB", gb), ".", ",", 1)
}

// macSpace: quanto falta no disco, com o caminho para liberar. Vazio: o agente não conseguiu ler o disco.
func (a *App) macSpace(u protocol.MacUpdate) []macBefore {
	switch {
	case u.Need == 0:
		return nil
	case u.Free >= u.Need:
		return []macBefore{{OK: true, Title: "Espaço no disco", Text: "Há o bastante."}}
	}
	b := macBefore{Title: "Libere espaço no disco", Text: "Há " + macSize(u.Free) + " livres, e a atualização pede perto de " + macSize(u.Need) + "."}
	if a.Space != nil {
		b.Href, b.Label = a.base()+"?aba="+tabSpace, "Liberar espaço"
	}
	return []macBefore{b}
}

// macTurn: a vez da pessoa.
func (a *App) macTurn(m *protocol.MyMac, p *macPage, d *pageData) {
	u := m.Update
	p.Head, p.Class = a.macAsk(m), "atencao"
	if !macCan(m) {
		if d.Support != nil {
			p.HelpHref, p.HelpText = a.base()+"?aba="+tabHelp, d.Support[0].Label
		}
		if len(m.Owners) == 0 {
			p.Text = []string{"Nenhuma conta deste Mac pode autorizar a atualização. Isto é com a equipe de TI."}
			return
		}
		p.Text = []string{"A sua conta não pode autorizar a atualização. Neste Mac, quem pode: " + strings.Join(m.Owners, ", ") + ".", "Peça a uma dessas pessoas para entrar neste Mac e fazer, ou fale com a equipe de TI."}
		return
	}
	p.Act = true
	p.Text = []string{"Costuma levar de 20 minutos a 1 hora, e o Mac reinicia. Escolha uma boa hora: o almoço, uma reunião longe da mesa, o fim do dia."}
	if u.Downloaded {
		p.Text = append(p.Text, "A versão nova já está baixada: falta só instalar.")
	}
	if m.OnBattery != nil {
		b := macBefore{OK: !*m.OnBattery, Title: "Tomada", Text: "O carregador está ligado."}
		if *m.OnBattery {
			b.Title, b.Text = "Ligue o Mac na tomada", "Ele está na bateria, e o macOS pode se recusar a começar."
		}
		p.Before = append(p.Before, b)
	}
	p.Before = append(p.Before, a.macSpace(u)...)
	p.Before = append(p.Before, macBefore{Title: "Salve o que está aberto", Text: "Os programas fecham antes de o Mac reiniciar."})
	p.Later = a.macLaters(u.Deadline)
}

// macLaters: as horas em que a pessoa pode ser lembrada. Nenhuma passa do prazo, enquanto ele não acabou.
func (a *App) macLaters(deadline *time.Time) []macLater {
	now := a.now().In(a.loc())
	at := func(days, hour int) time.Time {
		return time.Date(now.Year(), now.Month(), now.Day()+days, hour, 0, 0, 0, now.Location())
	}
	out := []macLater{{Value: "1h", Label: "Daqui a 1 hora", at: now.Add(time.Hour)}}
	if t := at(0, endOfDay); t.Sub(now) > time.Hour {
		out = append(out, macLater{Value: "hoje", Label: "Hoje, às " + t.Format("15:04"), at: t})
	}
	t := at(1, morning)
	out = append(out, macLater{Value: "amanha", Label: "Amanhã, às " + t.Format("15:04"), at: t})
	if deadline != nil && now.Before(*deadline) {
		out = slices.DeleteFunc(out, func(l macLater) bool { return l.Value != "1h" && l.at.After(*deadline) })
	}
	return out
}

// macAction: POST mac-abrir (a janela do macOS) e mac-depois (quando).
func (a *App) macAction(w http.ResponseWriter, r *http.Request, sub string) {
	r.Body = http.MaxBytesReader(w, r.Body, 4<<10)
	if err := r.ParseForm(); err != nil || !a.onMac() {
		http.Error(w, "formulário inválido", http.StatusBadRequest)
		return
	}
	var f *flash
	if sub == "mac-abrir" {
		open := a.openPane
		if open == nil {
			open = OpenURL
		}
		open(updatePane)
		f = &flash{"sucesso", "A Atualização de Software abriu em outra janela. Deixe esta página ao lado e siga os passos."}
	} else {
		ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
		defer cancel()
		f = &flash{"atencao", "Não deu para marcar o lembrete. Escolha de novo."}
		if m, _, err := a.myMac(ctx, "", nil); err == nil && m != nil {
			opts := a.macLaters(m.Update.Deadline)
			if i := slices.IndexFunc(opts, func(l macLater) bool { return l.Value == r.PostForm.Get("quando") }); i >= 0 {
				if _, resp, err := a.myMac(ctx, localapi.MacLater, &opts[i].at); err == nil && resp.OK {
					f = &flash{"sucesso", "Combinado: o lembrete volta " + a.dayTime(opts[i].at) + "."}
				}
			}
		}
	}
	a.mu.Lock()
	a.flash = f
	a.mu.Unlock()
	http.Redirect(w, r, a.base()+"?aba="+tabMac, http.StatusSeeOther)
}

// macNotice é o texto do lembrete. O aviso do macOS não abre a página: ele diz por onde.
func (a *App) macNotice(m *protocol.MyMac) string {
	u := m.Update
	if !macCan(m) {
		return "Este Mac precisa do " + u.Title + ", e a sua conta não pode autorizar. Fale com a equipe de TI."
	}
	text := u.Title + ": você escolhe a hora."
	if u.Deadline != nil {
		if text = u.Title + " até " + a.dayTime(*u.Deadline) + ": você escolhe a hora."; !a.now().Before(*u.Deadline) {
			text = "O prazo do " + u.Title + " acabou " + a.past(*u.Deadline) + "."
		}
	}
	if m.OnBattery != nil && *m.OnBattery {
		text += " Ligue na tomada antes."
	}
	return text + " Veja como pelo escudo na barra de menus."
}

// WatchMac pergunta ao agente se está na hora de lembrar a pessoa da atualização do Mac, e avisa pelo ícone. Quem conta os
// lembretes é o agente: eles não recomeçam com a Central fechada e aberta.
func (a *App) WatchMac(ctx context.Context, first, every time.Duration, out chan<- Notice) {
	wait := first
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		wait = every
		cctx, cancel := context.WithTimeout(ctx, time.Minute)
		m, r, err := a.myMac(cctx, localapi.MacRemind, nil)
		cancel()
		if err == nil && !r.OK && (r.Code == localapi.CodeOff || r.Code == localapi.CodeInvalid) {
			wait = max(every, noticesOff) // o agente é anterior
		}
		if m == nil || !m.Remind {
			continue
		}
		select {
		case out <- Notice{Mac: a.macNotice(m)}:
		case <-ctx.Done():
			return
		case <-time.After(time.Minute): // o ícone não leu: fica para a próxima
		}
	}
}

const macTmpl = `{{define "mac"}}{{with .Mac}}<section><h1>Atualizar o Mac</h1>
<p class="aviso {{.Class}}" role="status">{{.Head}}</p>
{{if .Bar}}<meter class="espaco" min="0" max="100" value="{{.Percent}}" aria-label="baixado: {{.Percent}}%">{{.Percent}}%</meter><p class="nota">{{.Percent}}% baixado. Esta página se atualiza sozinha.</p>{{end}}
{{range .Text}}<p>{{.}}</p>{{end}}
{{if .Before}}{{if .Act}}<h2>Antes de começar</h2>{{end}}<ul class="lista">{{range .Before}}<li><div><strong>{{if .OK}}✓ {{end}}{{.Title}}</strong><span class="det">{{.Text}}</span></div>{{if .Href}}<a class="btn-ir" href="{{.Href}}">{{.Label}}</a>{{end}}</li>{{end}}</ul>{{end}}
{{if .HelpHref}}<p><a class="btn" href="{{.HelpHref}}">{{.HelpText}}</a></p>{{end}}
{{if .Act}}<h2>Como fazer</h2>
<ol class="passos-mac"><li><p>Abra a Atualização de Software. É uma janela do próprio macOS.</p><form method="post" action="{{$.Base}}mac-abrir"><button type="submit">Abrir a Atualização de Software</button></form>
<p class="nota">Se ela não abrir: menu Apple › Ajustes do Sistema › Geral › Atualização de Software.</p></li>
<li><p>Se ela disser “O Mac está atualizado”, clique em <b>Buscar Atualizações</b> e espere.</p></li>
<li><p><b>Olhe o número:</b> clique em <b>Atualizar Agora</b> só ao lado de <b>{{.Title}}</b>. O macOS usa o mesmo botão para a versão principal seguinte, que a TI ainda não liberou: se ela aparecer, deixe como está.</p></li>
<li><p>{{if .Silicon}}O macOS pede a senha com que você entra no Mac.{{else}}Se o macOS pedir a senha, é a mesma com que você entra no Mac.{{end}} <b>Digite só na janela dele:</b> nem esta página nem a equipe de TI pedem a sua senha.</p></li></ol>
<p class="nota">Quando o Mac voltar, esta página diz que está pronto. Pode levar alguns minutos.</p></section>
<section><h2>Agora não dá?</h2><p class="nota">Escolha quando quer o lembrete.</p>
<form class="depois" method="post" action="{{$.Base}}mac-depois">{{range .Later}}<button class="sec" type="submit" name="quando" value="{{.Value}}">{{.Label}}</button>{{end}}</form>{{end}}
</section>{{end}}{{end}}`

const macCSS = `
.passos-mac{margin:.5rem 0 1rem;padding-left:1.4rem}.passos-mac li{margin:.8rem 0;padding-left:.3rem}.passos-mac p{margin:.2rem 0}.passos-mac form{margin:.5rem 0}
form.depois{display:flex;flex-wrap:wrap;gap:.6rem;margin:.6rem 0 0}.aviso.pedido-mac{display:block}
`
