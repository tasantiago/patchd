package userapp

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/tasantiago/patchd/internal/deskapps"
	"github.com/tasantiago/patchd/internal/diag"
	"github.com/tasantiago/patchd/internal/ease"
	"github.com/tasantiago/patchd/internal/errcode"
	"github.com/tasantiago/patchd/internal/helpdesk"
	"github.com/tasantiago/patchd/internal/inuse"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/localapi"
	"github.com/tasantiago/patchd/internal/lostfile"
	"github.com/tasantiago/patchd/internal/netshare"
	"github.com/tasantiago/patchd/internal/pendrive"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/screens"
	"github.com/tasantiago/patchd/internal/smartcard"
	"github.com/tasantiago/patchd/internal/solve"
	"github.com/tasantiago/patchd/internal/sound"
	"github.com/tasantiago/patchd/internal/texto"
	"github.com/tasantiago/patchd/internal/ui"
	"github.com/tasantiago/patchd/internal/uptime"
	"github.com/tasantiago/patchd/internal/vpn"
)

// "Resolver um problema" (docs/resolver.md): a pessoa diz o que não funciona, o computador confere sozinho o
// que costuma explicar, corrige o que a TI liberou e, se não bastar, o chamado já sai escrito. Quem confere é
// a própria Central, com a conta da pessoa: nada do que ela vê vai ao servidor.

const (
	tabSolve = "resolver"
	// solveLimit: o prazo de uma conferência inteira. O que não respondeu vira "não deu para conferir".
	solveLimit = 50 * time.Second
	// solveKeep: por quanto tempo o resultado ainda conta a história de agora (a tela e o texto do chamado).
	solveKeep = 2 * time.Hour
	// solveReuse: enquanto confere, a página se renova sem perguntar tudo de novo ao servidor. solveJust: e a do
	// resultado aproveita a leitura feita para conferir.
	solveReuse  = 2 * time.Minute
	solveJust   = 20 * time.Second
	reconnectIn = 40 * time.Second
	// maxSolveSearch: cabe a mensagem de erro inteira.
	maxSolveSearch = 300
	maxSolveCodes  = 3
	maxFileWords   = 100
)

// IcResolver: a chave de boca.
var IcResolver = ui.Icon(`<path d="M14.5 6.5a4 4 0 0 1 5-1l-2.7 2.7.5 2 2 .5L22 8a4 4 0 0 1-5.5 4.7L8 21.2a2 2 0 0 1-2.8-2.8l8.5-8.5a4 4 0 0 1 .8-3.4Z" transform="translate(-1.6 -.6)"/>`)

// SolveTools lê o computador com a conta da pessoa. Um campo nil: aquilo não é conferido.
type SolveTools struct {
	Diagnose  func(ctx context.Context, blocks ...string) protocol.Diagnosis
	Shares    func(ctx context.Context) ([]netshare.Own, error)
	Reconnect func(drive string) error
	Readers   func() ([]smartcard.Reader, error)
	Check     func(ctx context.Context, at uptime.Address) (r uptime.Result, hidden bool)
	Reach     func(ctx context.Context, host string) bool // o servidor de impressão responde?
	Message   func(code uint32) string                    // o que o Windows diz de um código (docs/codigos.md)
	Programs  func(ctx context.Context) ([]diag.Program, error)
	Open      func() ([]deskapps.App, error) // os que têm janela na tela da pessoa
	Close     func(ctx context.Context, exe string) error
	Kill      func(ctx context.Context, exe string) error
	Sound     func(ctx context.Context) sound.State
	Unmute    func(ctx context.Context, side string) error
	Settings  func(ctx context.Context, side string) error
	VPNs      func(ctx context.Context) ([]vpn.VPN, error)
	ReachVPN  func(ctx context.Context, at vpn.Server) uptime.Result
	Files     func(ctx context.Context, words string, now time.Time) lostfile.Result
	ShowFile  func(ctx context.Context, path string) error
	ShowTrash func(ctx context.Context) error
	InUse     func(ctx context.Context, now time.Time) (list []inuse.File, ok bool) // os últimos abertos, e quem está com eles
	Screens   func(ctx context.Context) (screens.State, error)
	SetScreen func(ctx context.Context, mode string) error
	Upright   func(ctx context.Context, device string) error
	Sticks    func(ctx context.Context) pendrive.State
	Ease      func(ctx context.Context) ease.State // o que um atalho sem querer liga
	EaseOff   func(ctx context.Context, what string) error
	Layout    func(ctx context.Context, id string) error
	EasePage  func(ctx context.Context, page string) error
}

// solveAsk é o que conferir.
type solveAsk struct {
	Symptom string
	System  string           // o nome do sistema da lista
	Typed   string           // o endereço que a pessoa escreveu, ou o pedaço do nome do arquivo
	at      []uptime.Address // o mesmo, já lido
}

type solveState struct {
	running bool
	ask     solveAsk
	report  *solve.Report
	tried   []string // as correções pedidas daqui, para o chamado
	fixed   []string // as que já deram certo nesta conferência: pedir de novo não muda nada
	done    string   // o que a última correção fez
}

// solveError é a mensagem de erro que a pessoa procurou: vai para o chamado.
type solveError struct {
	text  string
	at    time.Time
	tried []string
}

type solveCard struct{ ID, Label, Hint, Href string }

// solveTip é um pedaço de dica: o texto, ou outro problema da lista.
type solveTip struct{ Text, ID, Href string }

type solveGroup struct {
	Title string
	Cards []solveCard
}

// solveCode é um código de erro, com o que a pessoa pode fazer.
type solveCode struct{ Code, Where, Means, You, Fix string }

type solveCheck struct {
	Title, Do, Class, Mark string
	Fix, Drive             string
	Act, ActLabel          string
	Href, Action           string
}

// solveConfirm: antes de encerrar um programa à força.
type solveConfirm struct{ Act, Name, Back string }

type solvePage struct {
	// A escolha.
	Search      string
	Searched    bool
	Codes       []solveCode
	Groups      []solveGroup // sem título: é o que a busca achou
	Guides      []guideLink
	Systems     []systemItem
	Last        string // a última conferência, para voltar a ela
	AskSite     bool
	AskFile     bool
	Choices     []string // os sistemas da lista
	Typed       string
	Clear       string
	SpaceHref   string
	SystemsHref string
	// O resultado.
	Running      bool
	Ask          solveAsk
	Label, About string
	Done         bool // há resultado
	Fixed        string
	Class        string
	Main         *solveCheck
	Head         string
	Rest         []solveCheck
	Try          [][]solveTip
	Files        []solve.FileGroup
	Desk         *deskPage
	HelpHref     string
	When         string
	Confirm      *solveConfirm
	ChangesHref  string // "ontem funcionava": o que mudou explica
	Offline      bool   // sem o servidor (offline.go)
	Phone        string // como ligar para a TI
}

// lastCatalog devolve a loja lida há pouco, na aba que acabou de lê-la para conferir.
func (a *App) lastCatalog(tab string) (localapi.Response, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	limit := solveJust
	if a.solving.running {
		limit = solveReuse
	}
	if tab != tabSolve || a.solving.ask.Symptom == "" || a.catalogAt.IsZero() || time.Since(a.catalogAt) > limit {
		return localapi.Response{}, false
	}
	return a.catalog, true
}

func (a *App) keepCatalog(r localapi.Response) {
	a.mu.Lock()
	a.catalog, a.catalogAt = r, time.Now()
	a.mu.Unlock()
	a.remember(r.Catalog)
}

// solveOn: a aba existe com o "Meu computador" ligado no servidor.
func (a *App) solveOn(resp localapi.Response) bool {
	return a.Solve != nil && resp.Catalog != nil && resp.Catalog.MyComputer != ""
}

// solveText: o último resultado em texto, se ainda conta a história de agora, e a mensagem de erro que a pessoa
// procurou.
func (a *App) solveText() (text string, category string) {
	a.mu.Lock()
	s, e := a.solving, a.sawError
	a.mu.Unlock()
	tried := func(l []string) {
		if len(l) > 0 {
			text += "Já tentado: " + strings.Join(l, "; ") + "\n"
		}
	}
	if s.report != nil && a.now().Sub(s.report.At).Abs() <= solveKeep {
		x, _ := solve.ByID(s.report.Symptom)
		text, category = s.report.Text(a.loc()), x.Category
		tried(s.tried)
	}
	if e.text != "" && a.now().Sub(e.at).Abs() <= solveKeep {
		text += "Erro na tela: " + e.text + "\n"
		if l := errcode.Lookup(e.text); len(l) > 0 && l[0].Known {
			text += l[0].Code + ": " + l[0].Means + "\n"
		}
		tried(e.tried)
	}
	return text, category
}

// codesOf explica os códigos da mensagem, com o botão do que a TI liberou.
func (a *App) codesOf(text string, resp localapi.Response) (out []solveCode) {
	if !errcode.Mentions(text) {
		return nil
	}
	fixes, _ := fixesOf(resp.Catalog)
	for _, e := range errcode.Lookup(text) {
		c := solveCode{Code: e.Code, Where: e.Where, Means: e.Means, You: cmp.Or(e.You, "Isto é com a equipe de TI: leve o código no chamado.")}
		if !e.Known && a.Solve.Message != nil {
			if s := a.Solve.Message(e.Value); s != "" {
				c.Means = "O Windows diz: “" + clip(s, 300) + "”"
			}
		}
		if e.Fix != "" && slices.ContainsFunc(fixes, func(f protocol.SelfServiceFixOption) bool { return f.ID == e.Fix }) {
			c.Fix = e.Fix
		}
		if out = append(out, c); len(out) == maxSolveCodes {
			break
		}
	}
	return out
}

// noteError guarda a mensagem para o chamado; a mesma de antes não esquece o que já se tentou.
func (a *App) noteError(text string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.sawError.text != text {
		a.sawError = solveError{text: text}
	}
	a.sawError.at = a.now()
}

func (a *App) solvePage(ctx context.Context, d *pageData, resp localapi.Response, q url.Values) {
	if d.Error != "" && !d.Offline || !a.solveOn(resp) {
		if d.Tab == tabSolve && d.Error == "" {
			d.Tab = tabUpdates
		}
		return
	}
	d.Support = append([]tab{{ID: tabSolve, Label: "Resolver um problema"}}, d.Support...)
	if d.Tab != tabSolve {
		return
	}
	base := a.base() + "?aba=" + tabSolve
	p := &solvePage{Clear: base, Offline: d.Offline, Phone: clip(texto.Clean(resp.Catalog.Phone), 80)}
	d.Solve = p
	a.mu.Lock()
	s := a.solving
	a.mu.Unlock()
	p.Ask = s.ask
	x, _ := solve.ByID(s.ask.Symptom)
	p.Label = x.Label
	if s.running {
		p.Running = true
		return
	}
	fresh := s.report != nil && a.now().Sub(s.report.At).Abs() <= solveKeep
	if fresh && q.Get("ver") == "resultado" {
		a.solveResult(ctx, p, d, resp, s)
		if act := q.Get("confirmar"); act != "" && s.report.Offers(act) {
			if verb, exe, _ := strings.Cut(act, ":"); verb == solve.ActKill {
				p.Confirm = &solveConfirm{Act: act, Name: solve.AppName(exe), Back: base + "&ver=resultado"}
			}
		}
		return
	}
	if fresh {
		p.Last = x.Label + ", às " + s.report.At.In(a.loc()).Format("15:04")
	}
	if resp.Catalog.Systems != nil && !d.Offline {
		p.SystemsHref = a.base() + "?aba=" + tabSystems
	}
	if a.tabThere(tabSpace, d, resp) {
		p.SpaceHref = a.base() + "?aba=" + tabSpace
	}
	if q.Get("problema") == solve.Site {
		p.AskSite, p.Typed = true, clip(q.Get("endereco"), 4*uptime.MaxAddress)
		x, _ = solve.ByID(solve.Site)
		p.Label = x.Label
		for _, s := range resp.Catalog.Systems {
			if s.Site != "" || s.State == protocol.SystemDown {
				p.Choices = append(p.Choices, s.Name)
			}
		}
		return
	}
	if q.Get("problema") == solve.File {
		p.AskFile = true
		x, _ = solve.ByID(solve.File)
		p.Label = x.Label
		return
	}
	var found []solve.Symptom
	if p.Search = clip(strings.Join(strings.Fields(q.Get("busca")), " "), maxSolveSearch); p.Search != "" {
		p.Searched, found = true, solve.Find(p.Search)
		if p.Codes = a.codesOf(p.Search, resp); len(p.Codes) > 0 {
			a.noteError(p.Search)
			d.Desk = a.deskOf(resp.Catalog.Desk) // agora com a mensagem
			a.solveDesk(p, d, resp)
		}
		if resp.Catalog.Guides > 0 {
			guides, _, _ := a.readGuides(ctx)
			found := helpdesk.SearchGuides(p.Search, guides)
			if len(found) == 0 {
				found = helpdesk.MatchGuides("", p.Search, guides, 3)
			}
			for _, g := range found[:min(len(found), 3)] {
				p.Guides = append(p.Guides, guideLink{Title: g.Title, Href: a.guideHref(g.ID)})
			}
		}
		needle := fold(p.Search)
		for _, s := range a.systemItems(resp.Catalog.Systems) {
			if n := fold(s.Name); !d.Offline && (strings.Contains(n, needle) || strings.Contains(needle, n)) {
				p.Systems = append(p.Systems, s)
			}
		}
	}
	card := func(s solve.Symptom) solveCard {
		c := solveCard{ID: s.ID, Label: s.Label, Hint: s.Hint}
		if asksFirst(s.ID) {
			c.Href = base + "&problema=" + s.ID
		}
		return c
	}
	if p.Searched {
		if g := (solveGroup{}); len(found) > 0 {
			for _, s := range found {
				g.Cards = append(g.Cards, card(s))
			}
			p.Groups = append(p.Groups, g)
		}
		return
	}
	for _, x := range solve.Groups {
		g := solveGroup{Title: x.Title}
		for _, id := range x.IDs {
			s, _ := solve.ByID(id)
			g.Cards = append(g.Cards, card(s))
		}
		p.Groups = append(p.Groups, g)
	}
}

var solveMarks = map[string]struct{ mark, class string }{solve.Bad: {"✗", "erro"}, solve.Warn: {"!", "atencao"}, solve.Unknown: {"?", "neutro"}, solve.OK: {"✓", "sucesso"}}

// solveTabs: o botão de cada aba que ajuda.
var solveTabs = map[string]string{tabPrinters: "Ver as impressoras", tabUpdates: "Ver a atualização", tabReboot: "Escolher a hora", tabSpace: "Liberar espaço"}

func (a *App) solveResult(ctx context.Context, p *solvePage, d *pageData, resp localapi.Response, s solveState) {
	r := s.report
	p.Done, p.About, p.Fixed, p.Head = true, r.About, s.done, r.Head
	for _, l := range r.Try {
		var tips []solveTip
		for _, t := range solve.Tips(l) {
			v := solveTip{Text: t.Text, ID: t.ID}
			if asksFirst(t.ID) {
				v.Href = a.base() + "?aba=" + tabSolve + "&problema=" + t.ID
			}
			tips = append(tips, v)
		}
		p.Try = append(p.Try, tips)
	}
	for _, g := range r.Files { // só os botões que este computador sabe fazer
		g.Rows = slices.Clone(g.Rows)
		for i := range g.Rows {
			if !a.can(g.Rows[i].Act) {
				g.Rows[i].Act = ""
			}
		}
		if !a.can(g.Act) {
			g.Act = ""
		}
		p.Files = append(p.Files, g)
	}
	p.When = r.At.In(a.loc()).Format("15:04")
	p.Class = solveMarks[r.State].class
	fixes, _ := fixesOf(resp.Catalog)
	for i, c := range r.Checks {
		m := solveMarks[c.State]
		v := solveCheck{Title: c.Title, Do: c.Do, Mark: m.mark, Class: m.class}
		if slices.Contains(s.fixed, c.Fix) {
			v.Do = "A correção já foi feita, e o problema continua: abra o chamado."
		} else if slices.ContainsFunc(fixes, func(f protocol.SelfServiceFixOption) bool { return f.ID == c.Fix }) {
			v.Fix = c.Fix
		}
		if a.Solve.Reconnect != nil {
			v.Drive = c.Drive
		}
		if label := solveTabs[c.Tab]; label != "" && a.tabThere(c.Tab, d, resp) {
			v.Href, v.Action = a.base()+"?aba="+c.Tab, label
		}
		if label := actLabel(c.Act); label != "" && a.can(c.Act) {
			if v.Act, v.ActLabel = c.Act, label; strings.HasPrefix(c.Act, solve.ActKill+":") { // pergunta antes
				v.Act, v.Href, v.Action = "", a.base()+"?"+url.Values{"aba": {tabSolve}, "ver": {"resultado"}, "confirmar": {c.Act}}.Encode(), label+"…"
			}
		}
		if i == 0 && c.Title == r.Head { // já está no alto
			p.Main = &v
			continue
		}
		p.Rest = append(p.Rest, v)
	}
	x, _ := solve.ByID(r.Symptom)
	if slices.Contains([]string{solve.Program, solve.Slow, solve.Printer}, r.Symptom) {
		p.ChangesHref = a.changesHref(resp)
	}
	if resp.Catalog.Guides > 0 {
		guides, _, _ := a.readGuides(ctx)
		found := helpdesk.MatchGuides(x.Category, x.Label, guides, maxMaybe)
		if r.Symptom == solve.Internet || r.Symptom == solve.VPN { // "Entrar no Wi-Fi": o título não diz internet, e o assunto sim
			for _, g := range guides {
				if len(found) < maxMaybe+1 && g.Category == x.Category && !slices.ContainsFunc(found, func(o helpdesk.Guide) bool { return o.ID == g.ID }) {
					found = append(found, g)
				}
			}
		}
		for _, g := range found {
			p.Guides = append(p.Guides, guideLink{Title: g.Title, Href: a.guideHref(g.ID)})
		}
	}
	a.solveDesk(p, d, resp)
}

// asksFirst: antes de conferir, a pessoa diz qual site, ou qual arquivo.
func asksFirst(id string) bool { return id == solve.Site || id == solve.File }

// actLabel: o que o botão diz; vazio: não há esta ação.
func actLabel(act string) string {
	switch verb, what, _ := strings.Cut(act, ":"); verb {
	case solve.ActUnmute:
		return map[string]string{sound.Out: "Ligar o som", sound.Mic: "Ligar o microfone"}[what]
	case solve.ActOpen:
		return map[string]string{sound.Out: "Escolher a saída", sound.Mic: "Abrir as configurações", sound.Cam: "Abrir as configurações"}[what]
	case solve.ActClose, solve.ActKill:
		return "Fechar " + solve.AppName(what)
	case solve.ActShow:
		return "Abrir a pasta"
	case solve.ActTrash:
		return "Abrir a Lixeira"
	case solve.ActScreen:
		return map[string]string{screens.Repeat: "Repetir a tela", screens.Extend: "Estender a tela"}[what]
	case solve.ActTurn:
		return "Desvirar a tela"
	case solve.ActOff:
		return easeOff[what].button
	case solve.ActLayout:
		return "Trocar o teclado"
	case solve.ActPage:
		if what == ease.OnScreen {
			return "Abrir o teclado virtual"
		}
		return "Abrir as configurações"
	}
	return ""
}

// easeOff: o botão de cada recurso que se desliga daqui, e o que dizer depois.
var easeOff = map[string]struct{ button, done string }{
	ease.SlowKeys:  {"Desligar as teclas de filtragem", "As teclas de filtragem foram desligadas."},
	ease.Sticky:    {"Desligar as teclas de aderência", "As teclas de aderência foram desligadas."},
	ease.MouseKeys: {"Voltar a escrever os números", "O teclado numérico voltou a escrever."},
	ease.Swapped:   {"Destrocar os botões", "Os botões do mouse foram destrocados."},
	ease.Magnifier: {"Desligar a Lupa", "A Lupa foi desligada."},
	ease.Reader:    {"Desligar o leitor de tela", "O leitor de tela foi desligado."},
	ease.Contrast:  {"Desligar o alto contraste", "O alto contraste foi desligado."},
}

// screenWait: quanto a tela leva para se acertar depois de trocar o modo. Nos testes, nada.
func (a *App) screenWait() time.Duration {
	if a.fixCheck > 0 {
		return a.fixCheck
	}
	return 2 * time.Second
}

// can: este computador sabe fazer isto.
func (a *App) can(act string) bool {
	switch verb, _, _ := strings.Cut(act, ":"); verb {
	case solve.ActUnmute:
		return a.Solve.Unmute != nil
	case solve.ActOpen:
		return a.Solve.Settings != nil
	case solve.ActClose:
		return a.Solve.Close != nil
	case solve.ActKill:
		return a.Solve.Kill != nil
	case solve.ActShow:
		return a.Solve.ShowFile != nil
	case solve.ActTrash:
		return a.Solve.ShowTrash != nil
	case solve.ActScreen:
		return a.Solve.SetScreen != nil
	case solve.ActTurn:
		return a.Solve.Upright != nil
	case solve.ActOff:
		return a.Solve.EaseOff != nil
	case solve.ActLayout:
		return a.Solve.Layout != nil
	case solve.ActPage:
		return a.Solve.EasePage != nil
	}
	return false
}

// solveDesk: para onde ir se não bastou.
func (a *App) solveDesk(p *solvePage, d *pageData, resp localapi.Response) {
	switch {
	case d.Desk != nil:
		p.Desk = d.Desk
	case resp.Catalog.Help != nil:
		p.HelpHref = a.base() + "?aba=" + tabHelp + "&de=" + tabSolve + "#pedir"
	}
}

// tabThere: a aba existe para esta pessoa?
func (a *App) tabThere(id string, d *pageData, resp localapi.Response) bool {
	if d.Offline { // só esta funciona sem o servidor
		return false
	}
	switch id {
	case tabPrinters:
		return resp.Catalog.Printers > 0 && a.Printers != nil
	case tabReboot:
		return d.Reboot != nil && d.Reboot.Options != nil
	case tabSpace:
		return a.Space != nil
	}
	return true
}

// fixesOf: as correções liberadas e a última pedida. O servidor anterior só as manda com os pedidos de ajuda.
func fixesOf(c *protocol.SelfServiceCatalog) ([]protocol.SelfServiceFixOption, *protocol.SelfServiceFixing) {
	if c.Fixes == nil && c.Help != nil {
		return c.Help.Fixes, c.Help.Fixing
	}
	return c.Fixes, c.Fixing
}

// --- a conferência --------------------------------------------------------------------

// startSolve começa, se não houver outra em andamento.
func (a *App) startSolve(ask solveAsk, done string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.solving.running {
		return
	}
	if !sameAsk(a.solving.ask, ask) {
		a.solving.tried, a.solving.fixed = nil, nil
	}
	a.solving.running, a.solving.ask, a.solving.done = true, ask, done
	resp := a.catalog
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), solveLimit)
		defer cancel()
		r := a.runSolve(ctx, ask, resp)
		a.mu.Lock()
		a.solving.running, a.solving.report = false, &r
		a.mu.Unlock()
	}()
}

func sameAsk(x, y solveAsk) bool {
	return x.Symptom == y.Symptom && x.System == y.System && x.Typed == y.Typed
}

func (a *App) runSolve(ctx context.Context, ask solveAsk, resp localapi.Response) (r solve.Report) {
	defer func() { // uma leitura com defeito não derruba a Central
		if recover() != nil {
			r = solve.Report{Symptom: ask.Symptom, At: a.now(), Head: "Não deu para conferir agora", State: solve.Unknown}
		}
	}()
	return solve.Judge(ask.Symptom, a.gather(ctx, ask, resp))
}

// gather lê tudo ao mesmo tempo, só o que o problema pede.
func (a *App) gather(ctx context.Context, ask solveAsk, resp localapi.Response) solve.Evidence {
	e := solve.Evidence{Now: a.now(), Loc: a.loc(), OS: cmp.Or(a.system, runtime.GOOS)}
	if ask.Symptom == solve.File {
		e.FileWords = ask.Typed
	}
	c := resp.Catalog
	if c == nil {
		c = &protocol.SelfServiceCatalog{}
	}
	e.Offered = c.Printers > 0 && a.Printers != nil
	e.Reboot = c.Reboot != nil && c.Reboot.Pending != nil && *c.Reboot.Pending
	for _, it := range c.Items {
		if it.Action == protocol.SelfServiceUpdate {
			e.Updates = append(e.Updates, it.Name)
		}
	}
	var wg sync.WaitGroup
	var trouble any
	var once sync.Once
	also := func(when bool, fn func()) {
		if !when {
			return
		}
		wg.Go(func() {
			defer func() {
				if p := recover(); p != nil {
					once.Do(func() { trouble = p })
				}
			}()
			fn()
		})
	}
	is := func(ids ...string) bool { return slices.Contains(ids, ask.Symptom) }
	also(!is(solve.Program, solve.Slow, solve.Sound, solve.Webcam, solve.File, solve.Busy, solve.Display, solve.Keyboard, solve.Looks, solve.Stick), func() {
		if r, err := a.Call(ctx, localapi.Request{Op: localapi.OpNetwork}); err == nil && r.OK {
			if e.Net = r.Network; e.Net != nil && e.Net.Server != nil && e.Net.Server.OK {
				a.found() // o servidor voltou a responder: a próxima página já pergunta a ele
			}
		}
	})
	also(is(solve.Password, solve.Certificate, solve.Program, solve.Slow, solve.VPN), func() {
		if r, err := a.Call(ctx, localapi.Request{Op: localapi.OpMyComputer}); err == nil && r.OK && r.MyComputer != nil {
			e.Mine = r.MyComputer.Items
		}
	})
	also(is(solve.Folder) && a.Solve.Shares != nil, func() { e.Shares, e.SharesErr = a.Solve.Shares(ctx) })
	also(is(solve.Certificate) && a.Solve.Readers != nil, func() {
		var err error
		e.Readers, err = a.Solve.Readers()
		e.ReadersOK = err == nil
	})
	also(is(solve.Program) && a.Solve.Diagnose != nil, func() {
		d := a.Solve.Diagnose(ctx, protocol.DiagBlockCrashes)
		e.Crashes, e.CrashesOK = d.Crashes, d.Done[protocol.DiagBlockCrashes]
	})
	also(is(solve.Slow) && a.Solve.Diagnose != nil, func() {
		d := a.Solve.Diagnose(ctx, protocol.DiagBlockProcesses)
		e.Load, e.BootAt = d.Load, d.BootAt
	})
	also(is(solve.Slow) && a.Solve.Programs != nil, func() { e.Programs, _ = a.Solve.Programs(ctx) })
	also(is(solve.Slow, solve.Program) && a.Solve.Open != nil, func() { e.Open, _ = a.Solve.Open() })
	also(is(solve.Sound, solve.Webcam) && a.Solve.Sound != nil, func() {
		s := a.Solve.Sound(ctx)
		e.Sound = &s
	})
	also(is(solve.Printer) && a.Solve.Diagnose != nil, func() { a.gatherPrinter(ctx, &e) })
	also(is(solve.Site) && a.Solve.Check != nil, func() { e.Site = a.probe(ctx, ask, c.Systems) })
	also(is(solve.Keyboard, solve.Looks, solve.Password) && a.Solve.Ease != nil, func() {
		s := a.Solve.Ease(ctx)
		e.Ease = &s
	})
	also(is(solve.Stick) && a.Solve.Sticks != nil, func() {
		s := a.Solve.Sticks(ctx)
		e.Sticks = &s
	})
	also(is(solve.Display, solve.Looks) && a.Solve.Screens != nil, func() {
		if s, err := a.Solve.Screens(ctx); err == nil {
			e.Screens = &s
		}
	})
	also(is(solve.File) && a.Solve.Files != nil, func() {
		r := a.Solve.Files(ctx, ask.Typed, a.now())
		e.Files = &r
	})
	also(is(solve.Busy) && a.Solve.InUse != nil, func() { e.InUse, e.InUseOK = a.Solve.InUse(ctx, a.now()) })
	also(is(solve.VPN) && a.Solve.VPNs != nil, func() { a.gatherVPN(ctx, &e, c.Systems) })
	wg.Wait()
	if trouble != nil {
		panic(trouble) // quem chamou diz que não deu
	}
	return e
}

// gatherVPN acha as VPNs do computador e confere o servidor de cada uma. A que está na lista de sistemas da TI, com
// "VPN" no nome, diz se está fora para todo mundo, e empresta o endereço quando o programa não o mostra.
func (a *App) gatherVPN(ctx context.Context, e *solve.Evidence, systems []protocol.SelfServiceSystem) {
	list, err := a.Solve.VPNs(ctx)
	e.VPNsErr = err
	seen, probes := map[string]bool{}, make([]*solve.VPNProbe, 0, len(list))
	var wg sync.WaitGroup
	for _, v := range list {
		p := &solve.VPNProbe{VPN: v}
		i := slices.IndexFunc(v.Servers, func(s vpn.Server) bool { return !seen[s.String()] })
		switch {
		case i >= 0:
			at := v.Servers[i]
			seen[at.String()] = true
			if p.Server, p.NameOnly = at.String(), at.Port == 0; !v.Up && a.Solve.ReachVPN != nil {
				wg.Go(func() { p.Result = a.Solve.ReachVPN(ctx, at) })
			}
		case len(v.Servers) > 0 && !v.Up && v.Last == nil:
			continue // outra conexão, do mesmo servidor
		}
		if v.Last != nil {
			p.Means = a.vpnError(v.Last.Code)
		}
		probes = append(probes, p)
	}
	wg.Wait()
	for _, p := range probes {
		e.VPNs = append(e.VPNs, *p)
	}
	for _, s := range systems {
		if !vpnWord.MatchString(s.Name) {
			continue
		}
		e.Site = &solve.SiteProbe{Name: s.Name, State: s.State}
		e.Site.Since, e.Site.Until, e.Site.Hint = systemNews(s)
		if at, err := uptime.Parse(s.Site); err == nil && len(seen) == 0 && a.Solve.Check != nil {
			r, _ := a.Solve.Check(ctx, at)
			e.VPNs = append(e.VPNs, solve.VPNProbe{VPN: vpn.VPN{Client: s.Name}, Server: hostOf(at), Result: r})
			e.VPNsErr = nil
		}
		break
	}
}

var vpnWord = regexp.MustCompile(`(?i)\bvpn\b`)

func hostOf(at uptime.Address) string {
	if at.URL != nil {
		return at.URL.Host
	}
	return at.Host
}

// vpnError explica o erro da última tentativa, nas palavras de quem usa.
func (a *App) vpnError(code uint32) string {
	for _, e := range errcode.Lookup(fmt.Sprintf("VPN erro %d", code)) {
		if e.Known {
			return strings.TrimSpace(e.Means + " " + cmp.Or(e.You, "Leve o número no chamado."))
		}
	}
	return "Leve o número no chamado."
}

func (a *App) gatherPrinter(ctx context.Context, e *solve.Evidence) {
	e.Printing = a.Solve.Diagnose(ctx, protocol.DiagBlockPrinting).Printing
	if a.Printers != nil && !a.PrintersByAgent { // no Linux ele diz o endereço, e quem sabe o nome é a leitura acima
		_, e.Default, _ = a.Printers.Installed()
	}
	if e.Default == "" && e.Printing != nil {
		if i := slices.IndexFunc(e.Printing.Printers, func(p protocol.DiagPrinter) bool { return p.Default }); i >= 0 {
			e.Default = e.Printing.Printers[i].Name
		}
	}
	host, _, ok := strings.Cut(strings.TrimPrefix(e.Default, `\\`), `\`)
	if ok && strings.HasPrefix(e.Default, `\\`) && host != "" && a.Solve.Reach != nil && !a.Solve.Reach(ctx, host) {
		e.Server = host
	}
}

// probe tenta abrir o site como o navegador abriria. O endereço digitado que é o de um sistema da lista ganha
// o nome e a situação dele.
func (a *App) probe(ctx context.Context, ask solveAsk, systems []protocol.SelfServiceSystem) *solve.SiteProbe {
	p := &solve.SiteProbe{Name: ask.System}
	at := ask.at
	var found []protocol.SelfServiceSystem
	for _, s := range systems {
		site, err := uptime.Parse(s.Site)
		if s.Name == ask.System || err == nil && site.URL != nil && len(ask.at) > 0 && strings.EqualFold(site.URL.Host, ask.at[0].URL.Host) {
			found = append(found, s)
			if len(at) == 0 && err == nil && site.URL != nil {
				at = []uptime.Address{site}
			}
		}
	}
	if len(found) == 1 { // dois sistemas no mesmo servidor: o endereço digitado não diz qual é
		p.Name, p.State = found[0].Name, found[0].State
		p.Since, p.Until, p.Hint = systemNews(found[0])
	}
	for i, x := range at {
		r, hidden := a.Solve.Check(ctx, x)
		if i == 0 || r.Up {
			p.Address, p.Result, p.Hidden = x.String(), r, hidden
		}
		if r.Up || r.Step == uptime.StepName || r.Step == uptime.StepProxy {
			break // o http não muda isto
		}
	}
	return p
}

// --- os botões ------------------------------------------------------------------------

// solveAction: POST resolver (problema, sistema e endereco), resolver-corrigir (correcao; erro: a mensagem de onde
// ela veio), resolver-religar (letra) e resolver-agir (acao). O que se confere e o que se corrige saem de listas
// fechadas; a letra e a ação, da última conferência.
func (a *App) solveAction(w http.ResponseWriter, r *http.Request, sub string) {
	r.Body = http.MaxBytesReader(w, r.Body, 32<<10)
	if err := r.ParseForm(); err != nil || a.Solve == nil {
		http.Error(w, "formulário inválido", http.StatusBadRequest)
		return
	}
	result := a.base() + "?aba=" + tabSolve + "&ver=resultado"
	switch sub {
	case "resolver":
		ask := solveAsk{Symptom: r.PostForm.Get("problema"), System: strings.TrimSpace(clip(r.PostForm.Get("sistema"), 80)), Typed: strings.TrimSpace(clip(r.PostForm.Get("endereco"), 4*uptime.MaxAddress))}
		if _, ok := solve.ByID(ask.Symptom); !ok {
			http.Error(w, "problema inválido", http.StatusBadRequest)
			return
		}
		if ask.Symptom == solve.File {
			ask.System, ask.Typed = "", clip(strings.Join(strings.Fields(texto.Clean(ask.Typed)), " "), maxFileWords)
		} else if ask.Symptom != solve.Site {
			ask.System, ask.Typed = "", ""
		} else if ask.System != "" {
			ask.Typed = ""
		} else {
			var err error
			if ask.at, err = uptime.Typed(ask.Typed); err != nil {
				a.setFlash(flash{"erro", sentence(err.Error())})
				http.Redirect(w, r, a.base()+"?"+url.Values{"aba": {tabSolve}, "problema": {solve.Site}, "endereco": {ask.Typed}}.Encode(), http.StatusSeeOther)
				return
			}
			ask.Typed = ask.at[0].String() // sem o que vem depois do "?"
		}
		a.freshCatalog(r.Context())
		a.startSolve(ask, "")
	case "resolver-corrigir":
		a.mu.Lock()
		s := a.solving
		a.mu.Unlock()
		if e := strings.Join(strings.Fields(clip(r.PostForm.Get("erro"), maxSolveSearch)), " "); e != "" {
			result = a.base() + "?" + url.Values{"aba": {tabSolve}, "busca": {e}}.Encode()
			f := a.askFix(r.Context(), r.PostForm.Get("correcao"))
			a.noteError(e)
			a.mu.Lock()
			a.sawError.tried = append(a.sawError.tried, f.tried(a.now().In(a.loc()))...)
			a.mu.Unlock()
			if f.ok {
				a.setFlash(flash{"sucesso", f.text + " Tente de novo o que você estava fazendo."})
			} else if f.text != "" {
				a.setFlash(flash{"atencao", f.text})
			}
			break
		}
		if s.ask.Symptom == "" || s.running {
			break
		}
		f := a.askFix(r.Context(), r.PostForm.Get("correcao"))
		a.mu.Lock()
		if a.solving.tried = append(a.solving.tried, f.tried(a.now().In(a.loc()))...); f.ok {
			a.solving.fixed = append(a.solving.fixed, f.fix.ID)
		}
		a.mu.Unlock()
		if !f.ok {
			if f.text != "" {
				a.setFlash(flash{"atencao", f.text})
			}
			break
		}
		a.freshCatalog(r.Context())
		a.startSolve(s.ask, "Feito. "+f.text) // confere de novo sozinho: deu certo mesmo?
	case "resolver-agir":
		a.mu.Lock()
		s := a.solving
		a.mu.Unlock()
		if act := r.PostForm.Get("acao"); !s.running && s.report.Offers(act) && a.can(act) {
			a.act(r.Context(), s.ask, act)
		}
	case "resolver-religar":
		drive := r.PostForm.Get("letra")
		a.mu.Lock()
		s := a.solving
		a.mu.Unlock()
		if a.Solve.Reconnect == nil || s.running || s.report == nil || !slices.ContainsFunc(s.report.Checks, func(c solve.Check) bool { return c.Drive != "" && c.Drive == drive }) {
			break
		}
		ch := make(chan error, 1) // o Windows pode esperar bastante por um servidor mudo
		go func() { ch <- a.Solve.Reconnect(drive) }()
		select {
		case err := <-ch:
			if err != nil {
				a.setFlash(flash{"erro", "O Windows não ligou a " + drive + " de novo: " + err.Error() + "."})
				break
			}
			a.startSolve(s.ask, "A "+drive+" foi ligada de novo.")
		case <-time.After(reconnectIn):
			a.setFlash(flash{"atencao", "O Windows ainda está ligando a " + drive + ". Confira de novo daqui a pouco."})
		}
	}
	http.Redirect(w, r, result, http.StatusSeeOther)
}

// act faz o que o botão diz e confere de novo.
func (a *App) act(ctx context.Context, ask solveAsk, act string) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	verb, what, _ := strings.Cut(act, ":")
	name, done, err := solve.AppName(what), "", error(nil)
	switch verb {
	case solve.ActUnmute:
		if done, err = "O som foi ligado.", a.Solve.Unmute(ctx, what); what == sound.Mic {
			done = "O microfone foi ligado."
		}
	case solve.ActOpen:
		if err = a.Solve.Settings(ctx, what); err == nil {
			a.setFlash(flash{"sucesso", "As configurações abriram numa janela do sistema. Depois de mudar, volte aqui e confira de novo."})
			return
		}
	case solve.ActShow, solve.ActTrash:
		if verb == solve.ActShow {
			err = a.Solve.ShowFile(ctx, what)
		} else {
			err = a.Solve.ShowTrash(ctx)
		}
		if err != nil {
			a.setFlash(flash{"atencao", "Não deu para abrir daqui. Abra pelo gerenciador de arquivos, no lugar que a lista diz."})
			return
		}
		a.setFlash(flash{"sucesso", "Abriu em outra janela."})
		return
	case solve.ActScreen:
		if err = a.Solve.SetScreen(ctx, what); err != nil {
			a.setFlash(flash{"atencao", "Não deu para trocar daqui. Aperte Windows+P e escolha Duplicar, ou Estender."})
			return
		}
		if done = "A outra tela mostra o mesmo que esta."; what == screens.Extend {
			done = "A outra tela agora é uma continuação desta."
		}
		time.Sleep(a.screenWait()) // as telas piscam antes de o Windows dizer como ficaram
	case solve.ActTurn:
		if err = a.Solve.Upright(ctx, what); err != nil {
			a.setFlash(flash{"atencao", "Não deu para desvirar daqui. Clique com o botão direito na área de trabalho, em Configurações de exibição, e em Orientação escolha Paisagem."})
			return
		}
		done = "A tela foi desvirada."
		time.Sleep(a.screenWait())
	case solve.ActOff:
		done, err = easeOff[what].done, a.Solve.EaseOff(ctx, what)
	case solve.ActLayout:
		done, err = "O teclado foi trocado. Experimente na caixa abaixo.", a.Solve.Layout(ctx, what)
	case solve.ActPage:
		if err = a.Solve.EasePage(ctx, what); err == nil {
			if done = "As configurações abriram numa janela do sistema. Depois de mudar, volte aqui e confira de novo."; what == ease.OnScreen {
				done = "O teclado virtual abriu. Clique onde quer escrever, e depois nas teclas dele."
			}
			a.setFlash(flash{"sucesso", done})
			return
		}
	case solve.ActClose:
		done, err = name+" foi fechado.", a.Solve.Close(ctx, what)
	case solve.ActKill:
		done, err = name+" foi fechado.", a.Solve.Kill(ctx, what)
	}
	switch {
	case err == nil:
		a.mu.Lock()
		a.solving.tried = append(a.solving.tried, fmt.Sprintf("%s (feito às %s)", actLabel(act), a.now().In(a.loc()).Format("15:04")))
		a.mu.Unlock()
		a.startSolve(ask, done)
	case errors.Is(err, deskapps.ErrNotOpen):
		a.startSolve(ask, name+" já estava fechado.")
	case errors.Is(err, deskapps.ErrAnswered):
		a.startSolve(ask, name+" voltou a responder, e continua aberto.")
	case errors.Is(err, deskapps.ErrStillOpen) && verb == solve.ActClose:
		a.setFlash(flash{"atencao", name + " continua aberto: pode estar perguntando se é para salvar. Responda na janela dele."})
	case errors.Is(err, deskapps.ErrElevated):
		a.setFlash(flash{"atencao", name + " foi aberto como administrador, e só fecha pela janela dele."})
	default:
		a.setFlash(flash{"erro", "Não deu certo: " + err.Error() + "."})
	}
}

// freshCatalog lê a loja para a conferência: os sistemas, as atualizações e as correções de agora.
func (a *App) freshCatalog(ctx context.Context) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	if !a.lost() {
		r, err := a.askCatalog(ctx, solveWait, false)
		if err == nil && r.OK && r.Catalog != nil {
			a.keepCatalog(r)
		}
		if !noAnswer(r, err) {
			return
		}
		a.lose()
	}
	if known, ok := a.recall(); ok { // sem o servidor, com o que se lembra: o estado dos sistemas não é o de agora
		a.mu.Lock()
		a.catalog, a.catalogAt = known, time.Time{}
		a.mu.Unlock()
	}
}

// askedFix é o fim de uma correção pedida. fix nil: não chegou a ser pedida.
type askedFix struct {
	ok      bool
	refused bool // o servidor não aceitou o pedido
	fix     *protocol.SelfServiceFixOption
	text    string // o que dizer
}

// tried conta a correção para o chamado, com o nome que a TI usa; vazio: não chegou a ser pedida.
func (f askedFix) tried(at time.Time) []string {
	if f.fix == nil {
		return nil
	}
	state, name := "não deu certo", f.fix.Label
	if q, ok := jobs.QuickFixByID(f.fix.ID); ok {
		name = q.Label
	}
	if f.ok {
		state = "feito"
	}
	return []string{fmt.Sprintf("%s (%s às %s)", name, state, at.Format("15:04"))}
}

// askFix pede uma correção liberada e espera o computador terminar (costuma levar segundos).
func (a *App) askFix(ctx context.Context, id string) askedFix {
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	resp, err := a.Call(ctx, localapi.Request{Op: localapi.OpHelpFix, Name: id})
	switch {
	case err != nil:
		return askedFix{text: "Não foi possível falar com o patchd neste computador: " + err.Error()}
	case !resp.OK && (resp.Code == localapi.CodeInvalid || resp.Code == localapi.CodeServer):
		return askedFix{text: sentence(resp.Error)}
	case !resp.OK:
		return askedFix{text: userError(resp)}
	case resp.Result == nil || resp.Result.Status != protocol.SelfServiceFixAsked:
		msg := "Nada foi feito."
		if resp.Result != nil && resp.Result.Message != "" {
			msg = resp.Result.Message
		}
		return askedFix{refused: true, text: msg}
	}
	out := askedFix{fix: &protocol.SelfServiceFixOption{ID: id, Label: id}}
	for end := time.Now().Add(fixWait); time.Now().Before(end); {
		select {
		case <-ctx.Done():
			return out
		case <-time.After(cmp.Or(max(a.fixCheck, 0), fixEvery)):
		}
		c, err := a.Call(ctx, localapi.Request{Op: localapi.OpCatalog})
		if err != nil || !c.OK || c.Catalog == nil {
			continue // o DNS e a rede podem piscar durante a correção
		}
		_, f := fixesOf(c.Catalog)
		if f == nil || f.JobID != resp.Result.JobID {
			continue
		}
		out.fix.Label = f.Label
		if f.State != protocol.SelfFixRunning {
			out.ok, out.text = f.State == protocol.SelfFixDone, f.Text
			return out
		}
	}
	out.text = "O computador ainda está cuidando disto. Confira de novo daqui a pouco."
	return out
}

var solveTmpl = `{{define "resolver"}}{{with .Solve}}{{if .Running}}<section><h1>{{.Label}}</h1><p class="aviso andamento" role="status"><span class="gira" aria-hidden="true"></span>Conferindo este computador. Leva alguns segundos, e esta página volta sozinha.</p></section>
{{else if .Done}}<section class="resultado"><p class="volta"><a href="{{.Clear}}">‹ Outro problema</a></p><h1>{{.Label}}</h1>{{if .About}}<p class="ver">{{.About}}</p>{{end}}
{{if .Fixed}}<p class="aviso sucesso" role="status">{{.Fixed}} Conferi de novo:</p>{{end}}
{{if .Confirm}}{{with .Confirm}}<div class="aviso atencao" role="alert"><p><b>Fechar {{.Name}} à força?</b></p><p>O que não foi salvo nele se perde. O resto continua aberto.</p><form method="post" action="resolver-agir"><button type="submit" name="acao" value="{{.Act}}">Fechar mesmo assim</button></form> <a class="btn-ir" href="{{.Back}}">Esperar mais</a></div>{{end}}
{{else}}<div class="aviso {{.Class}}" role="status"><p><b>{{.Head}}</b></p>{{with .Main}}{{if .Do}}<p>{{.Do}}</p>{{end}}{{template "resolver-botao" .}}{{end}}</div>{{end}}
{{if eq .Ask.Symptom "teclado"}}<p class="experimente"><label for="res-tecla">Experimente aqui</label><input id="res-tecla" type="text" maxlength="200" autocomplete="off" spellcheck="false" placeholder="ç ã é / ? 123"></p>{{end}}
{{range .Files}}<h2>{{.Title}}</h2>{{if .Hint}}<p class="nota">{{.Hint}}</p>{{end}}<ul class="lista conferido arquivos">{{range .Rows}}<li><div><strong>{{.Name}}</strong><span class="det">{{.Where}}</span></div>{{if .Act}}<form method="post" action="resolver-agir"><button class="sec" type="submit" name="acao" value="{{.Act}}" aria-label="Abrir a pasta de {{.Name}}">Abrir a pasta</button></form>{{end}}</li>{{end}}</ul>{{if .Act}}<form method="post" action="resolver-agir"><button class="sec" type="submit" name="acao" value="{{.Act}}">Abrir a Lixeira</button></form>{{end}}{{end}}
{{if .Try}}<h2>{{if .Files}}Não é nenhum destes?{{else}}Tente, nesta ordem{{end}}</h2><ol class="tente">{{range .Try}}<li>{{range .}}{{if .Href}}<a href="{{.Href}}">{{.Text}}</a>{{else if .ID}}<form method="post" action="resolver"><button type="submit" name="problema" value="{{.ID}}">{{.Text}}</button></form>{{else}}{{.Text}}{{end}}{{end}}</li>{{end}}</ol>{{end}}
{{if .Guides}}<p class="talvez">A sua equipe de TI escreveu sobre isso: {{range $i, $g := .Guides}}{{if $i}} · {{end}}<a href="{{$g.Href}}">{{$g.Title}}</a>{{end}}</p>{{end}}
{{if .Rest}}<h2>O que foi conferido</h2><ul class="lista conferido">{{range .Rest}}<li><div><strong><span class="marca-{{.Class}}" aria-hidden="true">{{.Mark}}</span> {{.Title}}</strong>{{if .Do}}<span class="det">{{.Do}}</span>{{end}}</div>{{template "resolver-botao" .}}</li>{{end}}</ul>{{end}}
{{if .ChangesHref}}<p class="nota">Começou há pouco? Veja <a href="{{.ChangesHref}}">o que mudou neste computador</a>.</p>{{end}}
<form method="post" action="resolver" class="de-novo"><input type="hidden" name="problema" value="{{.Ask.Symptom}}"><input type="hidden" name="sistema" value="{{.Ask.System}}"><input type="hidden" name="endereco" value="{{.Ask.Typed}}"><button class="sec" type="submit">Conferir de novo</button> <span class="nota">Conferido às {{.When}}</span></form></section>
{{template "resolver-chamado" .}}
{{else if .AskSite}}<section class="sugerir"><p class="volta"><a href="{{.Clear}}">‹ Outro problema</a></p><h1>{{.Label}}</h1>
{{if .Choices}}<h2>Qual sistema?</h2><ul class="escolhe">{{range .Choices}}<li><form method="post" action="resolver"><input type="hidden" name="problema" value="site"><button class="sec" type="submit" name="sistema" value="{{.}}">{{.}}</button></form></li>{{end}}</ul>{{end}}
<form method="post" action="resolver"><input type="hidden" name="problema" value="site"><label for="res-endereco">{{if .Choices}}Outro site{{else}}Qual site{{end}}</label><input id="res-endereco" type="text" name="endereco" value="{{.Typed}}" maxlength="1200" required autocomplete="off" spellcheck="false" placeholder="Ex.: intranet.exemplo.local"><p class="nota">Copie da barra do navegador. O que vem depois do “?” não é usado.</p><button type="submit">Conferir</button></form></section>
{{else if .AskFile}}<section class="sugerir"><p class="volta"><a href="{{.Clear}}">‹ Outro problema</a></p><h1>{{.Label}}</h1>
<form method="post" action="resolver"><input type="hidden" name="problema" value="arquivo"><label for="res-nome">Um pedaço do nome, se você lembra</label><input id="res-nome" type="text" name="endereco" maxlength="100" autocomplete="off" spellcheck="false" placeholder="Ex.: relatório"><p class="nota">Em branco, aparece o que você abriu, apagou ou deixou sem salvar há pouco. Só nomes, lugares e datas são lidos: nenhum arquivo é aberto, e nada sai deste computador.</p><button type="submit">Procurar</button></form></section>
{{else}}<section class="diagnostico"><h1>O que não está funcionando?</h1>
<p class="nota">Escolha um problema ou cole a mensagem de erro. A verificação acontece neste computador.</p>
<form class="busca-loja" method="get" action="{{$.Base}}" role="search"><input type="hidden" name="aba" value="resolver"><input type="search" name="busca" value="{{.Search}}" maxlength="300" placeholder="Ex.: o Wi-Fi cai toda hora" aria-label="Buscar um problema ou código de erro"><button type="submit">Procurar</button>{{if .Searched}} <a href="{{.Clear}}">Ver tudo</a>{{end}}</form>
{{if not .Searched}}<nav class="atalhos-ti" aria-label="Tipos de problema">{{range $i, $g := .Groups}}<a href="#problemas-{{$i}}">{{$g.Title}}</a>{{end}}</nav>{{end}}
{{if .Last}}<p class="nota">Última conferência: <a href="{{.Clear}}&amp;ver=resultado">{{.Last}}</a></p>{{end}}
{{if .Codes}}<h2>O que quer dizer</h2><ul class="lista codigos">{{range .Codes}}<li><div><strong>{{.Means}}</strong><span class="det">{{.You}}</span><span class="nota"><code>{{.Code}}</code> · {{.Where}}</span></div>{{if .Fix}}<form method="post" action="resolver-corrigir"><input type="hidden" name="erro" value="{{$.Solve.Search}}"><button type="submit" name="correcao" value="{{.Fix}}">Resolver agora</button></form>{{end}}</li>{{end}}</ul>{{end}}
{{if .Systems}}<ul class="lista">{{range .Systems}}<li><div><strong>{{.Name}}</strong>{{if .Detail}}<span class="det">{{.Detail}}</span>{{end}}</div><span class="selo {{.Class}}">{{.Label}}</span></li>{{end}}</ul>{{end}}
{{if .Guides}}<p class="talvez">A sua equipe de TI escreveu: {{range $i, $g := .Guides}}{{if $i}} · {{end}}<a href="{{$g.Href}}">{{$g.Title}}</a>{{end}}</p>{{end}}
{{if .Groups}}{{if .Codes}}<h2>Conferir este computador</h2>{{end}}
{{range $i, $g := .Groups}}{{if .Title}}<h2 id="problemas-{{$i}}" tabindex="-1">{{.Title}}</h2>{{end}}
<ul class="problemas">{{range .Cards}}<li>
{{if .Href}}<a class="conferir" href="{{.Href}}">{{template "problema" .}}</a>
{{else}}<form method="post" action="resolver"><button class="conferir" type="submit" name="problema" value="{{.ID}}">{{template "problema" .}}</button></form>{{end}}
</li>{{end}}</ul>{{end}}
{{else if not (or .Codes .Systems .Guides)}}<p class="vazio">Nada com “{{.Search}}”. Tente uma palavra só, como impressora ou senha, ou <a href="{{.Clear}}">veja tudo</a>.</p>{{end}}
{{if not .Searched}}{{if .SpaceHref}}<p class="nota">O disco está cheio? Veja <a href="{{.SpaceHref}}">Liberar espaço</a>.</p>{{end}}{{end}}</section>{{if .Codes}}{{template "resolver-chamado" .}}{{end}}{{end}}{{end}}{{end}}
{{define "problema"}}<span><strong><span class="sr">Conferir </span>{{.Label}}</strong><span class="det">{{.Hint}}</span></span>` + ui.IcAbaixo + `{{end}}
{{define "resolver-chamado"}}<section><h2>Não resolveu?</h2>
{{with .Desk}}<p>Abra um chamado no <b>{{.Name}}</b>. {{if .Filled}}Ele já abre com {{if $.Codes}}a mensagem de erro{{else}}o que foi conferido aqui{{end}}; confira antes de enviar.{{else}}O texto abaixo já leva {{if $.Codes}}a mensagem de erro{{else}}o que foi conferido{{end}}: cole na descrição.{{end}}{{if $.Offline}} Se ele não abrir, por falta de rede, ligue para a equipe de TI{{with $.Phone}} (<b>{{.}}</b>){{end}} e conte o que esta página diz.{{end}}</p><p class="botoes"><a class="btn" href="{{.URL}}" target="_blank" rel="noopener noreferrer">Abrir o {{.Name}}</a></p>{{template "copiar" .}}
{{else}}{{if .Offline}}<p>Ligue para a equipe de TI{{with .Phone}} (<b>{{.}}</b>){{end}} e conte o que esta página diz.</p>{{else if .HelpHref}}<p>O pedido para a TI já sai escrito com {{if .Codes}}a mensagem de erro{{else}}o que foi conferido aqui{{end}}.</p><p class="botoes"><a class="btn" href="{{.HelpHref}}">Pedir ajuda à TI</a></p>{{else}}<p>Fale com a equipe de TI{{with .Phone}} (<b>{{.}}</b>){{end}} e conte o que esta página diz.</p>{{end}}{{end}}</section>{{end}}
{{define "resolver-botao"}}{{if .Act}}<form method="post" action="resolver-agir"><button{{if eq .Class "sucesso"}} class="sec"{{end}} type="submit" name="acao" value="{{.Act}}">{{.ActLabel}}</button></form>{{end}}{{if .Fix}}<form method="post" action="resolver-corrigir"><button type="submit" name="correcao" value="{{.Fix}}">Resolver agora</button></form>{{end}}{{if .Drive}}<form method="post" action="resolver-religar"><button type="submit" name="letra" value="{{.Drive}}">Ligar de novo</button></form>{{end}}{{if .Href}}<a class="btn-ir" href="{{.Href}}">{{.Action}}</a>{{end}}{{end}}`

const solveCSS = `
.volta{margin:0 0 .5rem;font-size:.88rem}.resultado .aviso p{margin:0}.resultado .aviso p+p{margin-top:.35rem}.resultado .aviso form,.resultado .aviso .btn-ir{display:inline-block;margin-top:.7rem}
.resultado h1+.ver{margin:-.5rem 0 .75rem;overflow-wrap:anywhere}.resultado h2{margin-top:1.2rem}ol.tente{margin:.3rem 0 0;padding-left:1.3rem;line-height:1.6}ol.tente li{margin:.25rem 0}ol.tente form{display:inline}ol.tente button{display:inline;margin:0;padding:0;border:0;background:none;color:var(--azul);font:inherit;text-align:left;text-decoration:underline;white-space:normal}
.conferido .marca-erro{color:#a12424}.conferido .marca-atencao{color:#8a5a00}.conferido .marca-sucesso{color:#16692f}.conferido .marca-neutro{color:var(--muted)}.conferido strong{font-weight:500}
.experimente{display:flex;flex-wrap:wrap;align-items:center;gap:.6rem;margin:.9rem 0 0}.experimente input{flex:1 1 14rem;max-width:24rem;font:inherit;padding:.5rem .7rem;border:1px solid var(--borda);border-radius:6px;background:#fff;color:inherit}
.arquivos strong{overflow-wrap:anywhere}.arquivos li>div{min-width:0}.arquivos .det{overflow-wrap:anywhere}
.conferido li{padding:.5rem 0}.de-novo{display:flex;flex-wrap:wrap;align-items:center;gap:.8rem;margin-top:1rem}.de-novo .nota{margin:0}
.escolhe{list-style:none;display:flex;flex-wrap:wrap;gap:.5rem;margin:.3rem 0 1.2rem;padding:0}section.sugerir .escolhe form{margin:0}section.sugerir .escolhe button{margin:0}
.codigos li>div{min-width:0}.codigos .nota{display:block;margin:.25rem 0 0}ul.codigos li form{margin:0}
ul.conferido li form{margin:0}
.atalhos-ti{display:flex;flex-wrap:wrap;gap:.5rem;margin:1rem 0}
.atalhos-ti a{display:inline-flex;align-items:center;gap:.45rem;padding:.48rem .85rem;border-radius:2rem;background:#edf4ff;color:var(--azul);font-size:.86rem;font-weight:600;text-decoration:none}
.atalhos-ti a:hover{background:#ddeaff;text-decoration:underline}
.diagnostico h2{margin:1.5rem 0 .65rem}
.diagnostico h2:target{color:var(--azul)}
.problemas{list-style:none;display:grid;grid-template-columns:repeat(auto-fit,minmax(min(100%,22rem),1fr));gap:.7rem;margin:.8rem 0 0;padding:0}
.problemas form{height:100%}
.problemas .conferir{display:flex;width:100%;height:100%;align-items:center;justify-content:space-between;gap:.85rem;background:#fff;color:var(--texto);border:1px solid var(--borda);border-radius:12px;text-align:left;text-decoration:none;white-space:normal;font:inherit;padding:.9rem 1rem;box-shadow:none}
.problemas .conferir:hover,.problemas .conferir:focus-visible{border-color:var(--azul);background:#f2f7ff}
.conferir .det{display:block;font-size:.85rem;line-height:1.45;margin-top:.3rem}
.conferir .ic{width:1.1rem;height:1.1rem;flex:none;transform:rotate(-90deg);color:var(--azul)}
.resultado .de-novo{padding-top:1rem;border-top:1px solid var(--borda)}
.resultado .experimente input{min-width:0;max-width:100%}
.escolhe button{white-space:normal;overflow-wrap:anywhere}
` + supportCSS
