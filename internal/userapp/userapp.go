// Package userapp é o app do usuário (Aula 17.4): roda na sessão do usuário, mostra um ícone
// perto do relógio e abre uma página local no navegador com o que o patchd oferece a ele.
// Tudo passa pelo canal local do agente (17.3); o app não fala com o servidor e não guarda
// credencial nenhuma. Quem pede é sempre o dono do processo, pelo token do Windows.
//
// A página é servida em 127.0.0.1, numa porta escolhida pelo sistema, sob um caminho com um
// segredo gerado a cada sessão (/s/SEGREDO/). Sem o segredo, nada responde: outro usuário da
// mesma máquina (servidor de terminal) ou uma página da internet aberta no navegador não
// conseguem pedir nada em nome de quem está logado.
package userapp

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"html/template"
	"image"
	"io"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/tasantiago/patchd/internal/localapi"
	"github.com/tasantiago/patchd/internal/myspace"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/ui"
)

// Caller é o canal local (localapi.Call); os testes o substituem.
type Caller func(ctx context.Context, req localapi.Request) (localapi.Response, error)

// DefaultTitle é o nome da Central sem o parâmetro do painel.
const DefaultTitle = protocol.DefaultAppName

// Title é o nome que o usuário vê, na página e no ícone. Aula 20.10: o do painel, que a
// Central lê da descrição do próprio executável na partida (SetTitle); a página usa também o
// que a loja traz, para mostrar o nome novo antes de a cópia ser refeita.
var Title = DefaultTitle

// SetTitle troca o nome, se for válido. Chamado só na partida, antes do ícone e da página.
func SetTitle(name string) {
	if protocol.CheckAppName(name) == nil {
		Title = name
	}
}

// App é a página local do usuário.
type App struct {
	Call  Caller
	Token string // o segredo do caminho
	Addr  string // 127.0.0.1:porta, para conferir Host e Origin
	Now   func() time.Time
	Loc   *time.Location // fuso das datas da página; nil: o do computador
	// Version é a versão do agente, no selo da barra superior (Aula 19.1b); vazio: sem selo.
	Version string
	// Capture fotografa a tela desta sessão, para o pedido de ajuda. nil: só o arquivo de imagem.
	Capture func() (image.Image, error)
	// Printers mexe nas impressoras da conta de quem usa. nil (no Mac): sem a aba.
	Printers Printers
	// PrintersByAgent: quem adiciona é o agente (o Linux), e a impressora vale para todos do computador.
	PrintersByAgent bool
	// Space lê o que ocupa o disco na conta. nil: sem a aba Liberar espaço.
	Space *myspace.Reader
	// Solve lê o computador para a aba Resolver um problema (solve.go). nil: sem a aba.
	Solve *SolveTools
	// Memory é a pasta em que a Central guarda o que precisa para funcionar sem o servidor (offline.go). Vazio: não guarda.
	Memory     string
	revealFile func(path string) // nil: RevealFile; os testes trocam
	openPane   func(url string)  // nil: OpenURL; os testes trocam (mac.go)
	system     string            // vazio: o deste computador; os testes trocam

	mu          sync.Mutex
	flash       *flash
	space       spaceState        // o último retrato do disco (space.go)
	solving     solveState        // a conferência em andamento, ou a última (solve.go)
	sawError    solveError        // a mensagem de erro que a pessoa procurou
	catalog     localapi.Response // a loja lida por último, e quando (solveReuse)
	catalogAt   time.Time
	memory      memory        // o que se lembra sem o servidor (offline.go)
	photo       *helpPhoto    // a foto da tela que a pessoa ainda não mandou (photo.go)
	helpDraft   *helpDraft    // o pedido de ajuda não aceito (help.go)
	fixCheck    time.Duration // de quanto em quanto a correção pedida é acompanhada (zero: fixEvery)
	photoDelay  time.Duration // zero: photoDelay; os testes encurtam
	printerWait time.Duration // zero: printerWait; os testes encurtam
	draft       *suggestDraft // a sugestão não aceita, para o formulário voltar preenchido
	// Fila do "Atualizar tudo" (Aula 19.1b, queue.go).
	life         context.Context // o do Serve: a fila para quando a Central fecha
	queue        []string
	queueCurrent string
	queueFailed  []string
	queueRunning bool
	queueCheck   time.Duration // QueueCheck; os testes encurtam
	// O logotipo do painel (Aula 19.1b), como o agente entregou e a página conferiu.
	logoSHA, logoType string
	logoData          []byte

	// Shield (shield.go): a última "Minha Proteção" e quando chegou.
	shieldMu   sync.Mutex
	shieldView *protocol.ShieldView
	shieldAt   time.Time

	kickOnce      sync.Once
	kick          chan struct{}
	fast          time.Duration // FastCheck; os testes encurtam
	approvalEvery time.Duration // ApprovalCheck; os testes encurtam
}

type flash struct {
	Kind string // sucesso, atencao, erro
	Text string
}

// New monta o app com um segredo novo.
func New(call Caller) *App {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	return &App{Call: call, Token: base64.RawURLEncoding.EncodeToString(b), Now: time.Now}
}

// Listen abre a porta local (só 127.0.0.1; a porta é escolhida pelo sistema).
func (a *App) Listen() (net.Listener, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	a.Addr = ln.Addr().String()
	return ln, nil
}

// URL é o endereço da página, com o segredo.
func (a *App) URL() string { return "http://" + a.Addr + a.base() }

func (a *App) base() string { return "/s/" + a.Token + "/" }

// TabURL é o endereço de uma aba ("": a padrão).
func (a *App) TabURL(tab string) string {
	if tab == "" {
		return a.URL()
	}
	return a.URL() + "?aba=" + tab
}

// Serve atende até o contexto acabar.
func (a *App) Serve(ctx context.Context, ln net.Listener) error {
	a.mu.Lock()
	a.life = ctx
	a.mu.Unlock()
	srv := &http.Server{Handler: a.Handler(), ReadHeaderTimeout: 10 * time.Second, ReadTimeout: 30 * time.Second,
		WriteTimeout: 2 * time.Minute, MaxHeaderBytes: 16 << 10}
	// #nosec G118 -- o ctx já acabou; o desligamento precisa de um prazo próprio
	go func() {
		<-ctx.Done()
		sctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = srv.Shutdown(sctx)
	}()
	err := srv.Serve(ownListener{ln})
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}

// ownListener só entrega as conexões de processos da própria pessoa (peer_linux.go).
type ownListener struct{ net.Listener }

func (l ownListener) Accept() (net.Conn, error) {
	for {
		c, err := l.Listener.Accept()
		if err != nil || ownPeer(c) {
			return c, err
		}
		_ = c.Close()
	}
}

// Handler confere o Host, o segredo e a origem dos formulários antes de qualquer coisa.
func (a *App) Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		// Aula 20.6: o CSS vem de estilo.css (o mesmo segredo no caminho); sem 'unsafe-inline'.
		h.Set("Content-Security-Policy", "default-src 'none'; style-src 'self'; img-src 'self' data:; form-action 'self'; frame-ancestors 'none'; base-uri 'none'")
		h.Set("X-Frame-Options", "DENY")
		h.Set("X-Content-Type-Options", "nosniff")
		// O segredo está no caminho: same-origin só manda o Referer para a própria página. Aula
		// 17.5b: com no-referrer, o navegador manda "Origin: null" nos formulários (é a regra do
		// Fetch para essa política), e todo pedido feito pela página era recusado como de fora.
		h.Set("Referrer-Policy", "same-origin")
		h.Set("Cache-Control", "no-store")
		// Host: só o endereço em que o app escuta (contra DNS rebinding: um site que aponta
		// o próprio nome para 127.0.0.1 manda outro Host).
		if a.Addr != "" && r.Host != a.Addr {
			http.Error(w, "não encontrado", http.StatusNotFound)
			return
		}
		rest, ok := strings.CutPrefix(r.URL.Path, "/s/")
		tok, sub, _ := strings.Cut(rest, "/")
		if !ok || subtle.ConstantTimeCompare([]byte(tok), []byte(a.Token)) != 1 {
			http.Error(w, "não encontrado", http.StatusNotFound)
			return
		}
		switch {
		case sub == "" && (r.Method == http.MethodGet || r.Method == http.MethodHead):
			a.page(w, r)
		case sub == "logo" && (r.Method == http.MethodGet || r.Method == http.MethodHead):
			a.logo(w, r)
		case sub == "estilo.css" && (r.Method == http.MethodGet || r.Method == http.MethodHead):
			w.Header().Set("Content-Type", "text/css; charset=utf-8")
			_, _ = io.WriteString(w, pageCSS)
		case sub == "escuro.css" && (r.Method == http.MethodGet || r.Method == http.MethodHead):
			w.Header().Set("Content-Type", "text/css; charset=utf-8")
			_, _ = io.WriteString(w, darkCSS())
		case sub == "pedir" && r.Method == http.MethodPost:
			if !a.sameOrigin(r) {
				http.Error(w, "origem recusada", http.StatusForbidden)
				return
			}
			a.request(w, r)
		case sub == "sugerir" && r.Method == http.MethodPost:
			if !a.sameOrigin(r) {
				http.Error(w, "origem recusada", http.StatusForbidden)
				return
			}
			a.suggest(w, r)
		case sub == "foto.jpg" && (r.Method == http.MethodGet || r.Method == http.MethodHead):
			a.photoFile(w, r)
		case sub == "ajuda-foto" && r.Method == http.MethodPost:
			if !a.sameOrigin(r) {
				http.Error(w, "origem recusada", http.StatusForbidden)
				return
			}
			a.helpPhoto(w, r)
		case sub == "espaco" && r.Method == http.MethodPost:
			if !a.sameOrigin(r) {
				http.Error(w, "origem recusada", http.StatusForbidden)
				return
			}
			a.spaceAction(w, r)
		case (sub == "resolver" || sub == "resolver-corrigir" || sub == "resolver-religar" || sub == "resolver-agir") && r.Method == http.MethodPost:
			if !a.sameOrigin(r) {
				http.Error(w, "origem recusada", http.StatusForbidden)
				return
			}
			a.solveAction(w, r, sub)
		case (sub == "mac-abrir" || sub == "mac-depois") && r.Method == http.MethodPost:
			if !a.sameOrigin(r) {
				http.Error(w, "origem recusada", http.StatusForbidden)
				return
			}
			a.macAction(w, r, sub)
		case sub == "impressora" && r.Method == http.MethodPost:
			if !a.sameOrigin(r) {
				http.Error(w, "origem recusada", http.StatusForbidden)
				return
			}
			a.printerAction(w, r)
		case sub == "guia-ajudou" && r.Method == http.MethodPost:
			if !a.sameOrigin(r) {
				http.Error(w, "origem recusada", http.StatusForbidden)
				return
			}
			a.guideVote(w, r)
		case (sub == "ajuda" || sub == "ajuda-encerrar" || sub == "ajuda-responder" || sub == "ajuda-avaliar" || sub == "ajuda-corrigir") && r.Method == http.MethodPost:
			if !a.sameOrigin(r) {
				http.Error(w, "origem recusada", http.StatusForbidden)
				return
			}
			if sub == "ajuda-corrigir" {
				a.helpFix(w, r)
				return
			}
			a.help(w, r, sub)
		case (sub == "atualizar-tudo" || sub == "cancelar-fila") && r.Method == http.MethodPost: // Aula 19.1b
			if !a.sameOrigin(r) {
				http.Error(w, "origem recusada", http.StatusForbidden)
				return
			}
			if sub == "atualizar-tudo" {
				a.updateAll(w, r)
			} else {
				a.cancelAll(w, r)
			}
		default:
			http.Error(w, "não encontrado", http.StatusNotFound)
		}
	})
}

// sameOrigin: o formulário tem de vir da própria página. O navegador manda Origin num POST;
// sem ela, vale o Referer (só se for desta página).
func (a *App) sameOrigin(r *http.Request) bool {
	want := "http://" + a.Addr
	if o := r.Header.Get("Origin"); o != "" {
		return o == want
	}
	ref, err := url.Parse(r.Referer())
	return err == nil && ref.Scheme+"://"+ref.Host == want
}

// Abas da página: Atualizações (17.4), Loja e Meus pedidos (17.5).
const (
	tabUpdates  = "atualizacoes"
	tabStore    = "loja"
	tabRequests = "pedidos"
	tabReboot   = "reinicio" // Aula 17.6
)

type tab struct {
	ID, Label string // o ícone sai do ID (template "icone"; Aula 20.2: sem template.HTML)
	Href      string
	Count     int  // um número ao lado do rótulo (atualizações disponíveis); 0: nada
	Alert     bool // um "!" ao lado do rótulo (reinício pendente sem hora escolhida)
	Active    bool
}

// rebootView é a aba Reinício (Aula 17.6).
type rebootView struct {
	Allowed bool
	Known   bool // a máquina sabe dizer se há reinício pendente
	Pending bool
	JobID   int64
	At      string // "18:00"; vazio: em breve (hora ainda não conhecida)
	Options []rebootOption
	// O porquê e o quê: os motivos, o que foi instalado desde a última inicialização, quem
	// pediu o reinício marcado e quando o computador iniciou pela última vez.
	Reasons []string
	Updates []rebootUpdate
	By      string
	Boot    string
}

type rebootUpdate struct{ Name, When, Source string }

type rebootOption struct {
	Value, Label string
	First        bool
}

// rebootOptions são as horas que o usuário pode escolher: agora, daqui a 1, 2 e 4 horas, e o
// almoço e o fim do expediente de hoje, se ainda não passaram (até 12 h à frente).
func rebootOptions(now time.Time) []rebootOption {
	type cand struct {
		at    time.Time
		label string
	}
	var cs []cand
	for _, h := range []int{1, 2, 4} {
		at := now.Add(time.Duration(h) * time.Hour)
		label := fmt.Sprintf("Daqui a %d hora", h)
		if h > 1 {
			label += "s"
		}
		cs = append(cs, cand{at, label + " (às " + at.Format("15:04") + ")"})
	}
	for _, c := range []struct {
		h     int
		label string
	}{{12, "Na hora do almoço (12:00)"}, {18, "No fim do expediente (18:00)"}} {
		at := time.Date(now.Year(), now.Month(), now.Day(), c.h, 0, 0, 0, now.Location())
		if d := at.Sub(now); d >= 15*time.Minute && d <= 12*time.Hour {
			cs = append(cs, cand{at, c.label})
		}
	}
	slices.SortFunc(cs, func(a, b cand) int { return a.at.Compare(b.at) })
	out := []rebootOption{{Value: "agora", Label: "Agora (com 2 minutos para salvar o trabalho)", First: true}}
	for _, c := range cs {
		out = append(out, rebootOption{Value: fmt.Sprint(c.at.Unix()), Label: c.label})
	}
	return out
}

// Item é um programa como a página mostra.
type Item struct {
	App, Name, Installed, Target, Reason string
	Approval                             bool  // Aula 18.4: o pedido passa pela TI
	Pending                              int64 // o pedido deste usuário que já espera a TI
	// Aula 19.1b: na fila do "Atualizar tudo" (Queued) ou pedido por ela e instalando (Running).
	Queued, Running bool
	// Replaces: a atualização troca a instalação (a atual sai e volta na versão nova).
	Replaces bool
	// Category: a categoria na loja (protocol.StoreCategories); vazia com servidor anterior.
	Category string
	// PerUser: instala só para quem pede (no perfil dele), não para o computador.
	PerUser bool
	// Newer: a versão mais nova já publicada pelo fabricante, que a TI ainda não aprovou.
	Newer string
}

// catLink é um link da loja: "Todos" ou uma categoria com programas.
type catLink struct {
	Label, Href string
	Count       int
	Active      bool
}

// reqView é um pedido em "Meus pedidos".
type reqView struct {
	ID                   int64
	Request              int64 // Aula 18.4: o pedido à TI (ID 0: não virou job)
	Name, Version, When  string
	Label, Class, Detail string
	// App e CloseAction: o "Fechar o programa e instalar" (o pedido adiado por programa aberto).
	App, CloseAction string
}

type pageData struct {
	Title, Base, Account, Error, Checked, Tab string
	Tabs                                      []tab
	// Aula 19.1b: o layout do painel. Tabs são as do grupo Software; Computer, a do Reinício.
	Computer               []tab
	Brand, Logo, Version   string
	User, Domain, Initials string
	DisplayName            string // o nome de exibição (o do AD); vazio: só a conta
	TabLabel               string
	Notices                []itNotice // os avisos da TI (notices.go)
	// Aula 19.1b: o "Atualizar tudo" (com 2 ou mais atualizações que ainda dá para pedir) e a fila.
	UpdateAll        int
	Queue            queueState
	Flash            *flash
	Updates, Current []Item
	// Awaiting: em dia com a versão aprovada, mas o fabricante já publicou outra (a TI aprova).
	Awaiting                        []Item
	Install, Installed, Unavailable []Item
	Confirm                         *Item
	// A loja: "Todos" e as categorias com programas (vazio com servidor anterior, sem
	// categorias), a escolhida e a busca pelo nome. Filtered: a lista está filtrada.
	Cats                 []catLink
	Category, Search     string
	StoreAll, StoreClear string // os endereços de "Todos" e da categoria escolhida, sem busca
	Filtered             bool
	Requests             []reqView
	// Sugestões de programa: as do usuário (Meus pedidos) e o formulário da Loja (preenchido
	// com o rascunho que não foi aceito, ou com a busca que não achou nada).
	Suggestions                []sugView
	SuggestName, SuggestDetail string
	Reboot                     *rebootView
	Busy                       int64
	// Windows: as atualizações do Windows aprovadas pela TI (nil: desligado ou sem Windows).
	Windows *winView
	// OS: o mesmo no Linux: as atualizações do sistema.
	OS *osView
	// Shield: a aba "Minha Proteção" (Protection: o grupo do menu; vazio sem o Shield).
	Protection []tab
	Shield     *shieldPage
	// Help: a aba Pedir ajuda (Support: o grupo do menu; vazio se o servidor não recebe).
	Support []tab
	Help    *helpPage
	Desk    *deskPage // o sistema de chamados da instituição, no lugar dos pedidos
	// Mine: a aba Meu computador (mycomputer.go).
	Mine *minePage
	Dark bool // o modo escuro ligado no servidor
	// Offline: ninguém respondeu, e a aba Resolver um problema funciona com o que a Central lembra (offline.go).
	Offline   bool
	HasGuides bool // e há guias guardados
	// Previous: o computador anterior, com os itens da loja que ele tinha (docs/computador-novo.md).
	Previous *previousView
	// Printers: a aba Impressoras (printers.go).
	Printers *printersPage
	// Space: a aba Liberar espaço (space.go).
	Space *spacePage
	// Guides: a aba Como fazer (guides.go).
	Guides *guidesPage
	// Systems: a aba Sistemas (systems.go).
	Systems *systemsPage
	// Solve: a aba Resolver um problema (solve.go).
	Solve *solvePage
	// Mac: a aba Atualizar o Mac (mac.go). MacAsk: o pedido da TI, no alto das outras abas.
	Mac    *macPage
	MacAsk string
}

// maxStoreSearch: o tamanho da busca na loja.
const maxStoreSearch = 60

// storeCategory: a categoria do item na loja ("outros" para a vazia ou desconhecida).
func storeCategory(it Item) string {
	if protocol.ValidStoreCategory(it.Category) {
		return it.Category
	}
	return protocol.StoreOther
}

// storeFilter: a loja em "Todos" e nas categorias com programas, e a busca pelo nome (sem
// diferença de maiúsculas nem de acentos). Com servidor anterior (nenhum item com
// categoria), só a busca.
func (a *App) storeFilter(d *pageData, q url.Values) {
	lists := []*[]Item{&d.Install, &d.Installed, &d.Unavailable}
	counts, total, has := map[string]int{}, 0, false
	for _, l := range lists {
		for _, it := range *l {
			total++
			counts[storeCategory(it)]++
			has = has || it.Category != ""
		}
	}
	search := strings.Join(strings.Fields(q.Get("busca")), " ")
	if r := []rune(search); len(r) > maxStoreSearch {
		search = string(r[:maxStoreSearch])
	}
	d.Search = search
	cat := q.Get("categoria")
	if !has || counts[cat] == 0 {
		cat = ""
	}
	d.Category = cat
	link := func(c string) string {
		v := url.Values{"aba": {tabStore}}
		if c != "" {
			v.Set("categoria", c)
		}
		return a.base() + "?" + v.Encode()
	}
	d.StoreAll, d.StoreClear = link(""), link(cat)
	if has && total > 0 {
		d.Cats = append(d.Cats, catLink{Label: "Todos", Href: d.StoreAll, Count: total, Active: cat == ""})
		for _, c := range protocol.StoreCategories {
			if counts[c.ID] > 0 {
				d.Cats = append(d.Cats, catLink{Label: c.Label, Href: link(c.ID), Count: counts[c.ID], Active: cat == c.ID})
			}
		}
	}
	if cat == "" && search == "" {
		return
	}
	d.Filtered = true
	needle := fold(search)
	for _, l := range lists {
		var keep []Item
		for _, it := range *l {
			if (cat == "" || storeCategory(it) == cat) && strings.Contains(fold(it.Name), needle) {
				keep = append(keep, it)
			}
		}
		*l = keep
	}
}

// fold: minúsculas e sem acentos, para a busca.
func fold(s string) string {
	return strings.Map(func(r rune) rune {
		switch r {
		case 'á', 'à', 'â', 'ã', 'ä':
			return 'a'
		case 'é', 'è', 'ê', 'ë':
			return 'e'
		case 'í', 'ì', 'î', 'ï':
			return 'i'
		case 'ó', 'ò', 'ô', 'õ', 'ö':
			return 'o'
		case 'ú', 'ù', 'û', 'ü':
			return 'u'
		case 'ç':
			return 'c'
		}
		return r
	}, strings.ToLower(s))
}

func (a *App) page(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 90*time.Second)
	defer cancel()
	d := pageData{Title: Title, Base: a.base(), Checked: a.now().Format("02/01 15:04"), Tab: r.URL.Query().Get("aba")}
	// Sem aba pedida (o atalho, o ícone da bandeja), a Central abre em Minha Proteção; sem o
	// Shield (agente, servidor ou política), em Atualizações (mais abaixo).
	home := d.Tab == ""
	if home {
		d.Tab = tabShield
	} else if d.Tab != tabStore && d.Tab != tabRequests && d.Tab != tabReboot && d.Tab != tabShield && d.Tab != tabHelp && d.Tab != tabMine && d.Tab != tabGuides && d.Tab != tabPrinters && d.Tab != tabSpace && d.Tab != tabSystems && d.Tab != tabSolve && d.Tab != tabMac {
		d.Tab = tabUpdates
	}
	a.mu.Lock()
	d.Flash, a.flash = a.flash, nil
	draft := a.draft
	a.draft = nil
	hdraft := a.helpDraft
	if d.Tab == tabHelp {
		a.helpDraft = nil
	}
	a.mu.Unlock()

	mac := a.readMac(ctx) // antes da loja: vale sem ela
	var err error
	var known localapi.Response // o que se lembra, sem o servidor
	resp, reused := a.lastCatalog(d.Tab)
	alone := d.Tab == tabSolve || d.Tab == tabGuides || d.Tab == tabMac    // funcionam sem o servidor
	if !reused && alone && a.lost() && r.URL.Query().Get("de") != "novo" { // há pouco ele não respondeu: não espera de novo
		if known, d.Offline = a.recall(); d.Offline {
			resp = localapi.Response{Code: localapi.CodeUnavailable}
		}
	}
	if !reused && !d.Offline {
		wait := otherWait
		if (home || alone) && r.URL.Query().Get("de") != "novo" {
			wait = solveWait
		}
		switch resp, err = a.askCatalog(ctx, wait, mac != nil && d.Tab == tabMac); {
		case err == nil && resp.OK && resp.Catalog != nil:
			a.keepCatalog(resp)
		case err == nil && resp.Code == localapi.CodeOff: // a TI desligou: também sem o servidor
			a.remember(&protocol.SelfServiceCatalog{})
		case noAnswer(resp, err):
			a.lose()
			known, d.Offline = a.recall()
		}
	}
	refresh := false
	switch {
	case err != nil:
		d.Error = "Não foi possível falar com o patchd neste computador: " + err.Error()
	case !resp.OK:
		d.Error = userError(resp)
	default:
		d.Account = resp.Account
		d.User, d.Domain, d.Initials = splitAccount(resp.Account)
		if n := strings.TrimSpace(resp.DisplayName); n != "" {
			d.DisplayName = n
			_, _, d.Initials = splitAccount(n) // as iniciais do nome, não da matrícula
		}
		d.Brand = resp.Catalog.Brand
		d.Dark = resp.Catalog.Dark
		d.Notices = a.noticeViews(resp.Catalog.Notices)
		if n := resp.Catalog.AppName; n != "" && protocol.CheckAppName(n) == nil {
			d.Title = n // Aula 20.10
		}
		a.syncLogo(ctx, resp.Catalog.Logo)
		d.Busy = resp.Catalog.OpenJob
		refresh = d.Busy > 0
		if d.Windows = a.windowsView(resp.Catalog.Windows); d.Windows != nil && d.Windows.JobID > 0 {
			refresh = true // acompanha a instalação do Windows
		}
		if d.OS = a.osView(resp.Catalog.OS); d.OS != nil && d.OS.JobID > 0 {
			refresh = true
		}
		for _, it := range resp.Catalog.Items {
			x := Item{App: it.App, Name: it.Name, Installed: it.Installed, Target: it.Target, Reason: it.Reason,
				Approval: it.Approval, Pending: it.Pending, Replaces: it.Replaces, Category: it.Category, PerUser: it.PerUser, Newer: it.Newer}
			switch it.Action {
			case protocol.SelfServiceUpdate:
				d.Updates = append(d.Updates, x)
			case "em_dia":
				if x.Newer != "" {
					d.Awaiting = append(d.Awaiting, x)
				} else {
					d.Current = append(d.Current, x)
				}
			case protocol.SelfServiceInstall:
				d.Install = append(d.Install, x)
				if r.URL.Query().Get("confirmar") == it.App {
					d.Confirm = &x
				}
			case "instalado":
				d.Installed = append(d.Installed, x)
			case "indisponivel":
				d.Unavailable = append(d.Unavailable, x)
			}
		}
		for _, j := range resp.Catalog.Requests {
			v := reqView{ID: j.ID, Request: j.Request, Name: j.Name, Version: j.Version, When: j.CreatedAt.In(a.loc()).Format("02/01 15:04"),
				App: j.App, CloseAction: j.CloseAction}
			v.Label, v.Class = stateLabel(j.State)
			switch j.State {
			case "concluido", "pendente", "entregue", "aguardando aprovação":
			case "adiado": // o programa estava aberto: o pedido não fica na fila sozinho
				v.Detail = "Feche o programa e peça de novo. (" + j.Detail + ")"
				if j.CloseAction != "" {
					v.Detail = "O programa estava aberto. Salve o que estiver fazendo nele e use o botão abaixo: o patchd fecha o programa e instala. (" + j.Detail + ")"
				}
			default:
				v.Detail = j.Detail
			}
			if j.State == "pendente" || j.State == "entregue" {
				refresh = true
			}
			d.Requests = append(d.Requests, v)
		}
		d.Suggestions = a.suggestionViews(resp.Catalog.Suggestions)
		if hs := resp.Catalog.Help; hs != nil {
			d.Support = []tab{{ID: tabHelp, Label: "Pedir ajuda", Alert: helpAlert(hs)}}
			if d.Tab == tabHelp {
				if text, category := a.solveText(); hdraft == nil && text != "" && r.URL.Query().Get("de") == tabSolve { // já conta o que foi conferido
					hdraft = &helpDraft{Category: category, Text: clip(text, protocol.MaxHelpText)}
				}
				d.Help = a.helpView(hs, hdraft)
				d.Help.Photo = a.photoView(hs)
			}
		} else if d.Desk = a.deskOf(resp.Catalog.Desk); d.Desk != nil {
			d.Support = []tab{{ID: tabHelp, Label: "Abrir chamado"}}
		}
		a.systemsPage(&d, resp.Catalog.Systems)
		if rb := resp.Catalog.Reboot; rb != nil {
			v := &rebootView{Allowed: rb.Allowed, Known: rb.Pending != nil, Pending: rb.Pending != nil && *rb.Pending, JobID: rb.JobID}
			if rb.At != nil {
				v.At = rb.At.In(a.loc()).Format("15:04")
			}
			if v.Allowed && v.Pending && v.JobID == 0 {
				v.Options = rebootOptions(a.now().In(a.loc()))
			}
			v.Reasons, v.By = rb.Reasons, rb.By
			if rb.LastBoot != nil {
				v.Boot = rb.LastBoot.In(a.loc()).Format("02/01 15:04")
			}
			for _, u := range rb.Updates {
				x := rebootUpdate{Name: u.Name, Source: u.Source}
				if u.Date != nil {
					x.When = u.Date.In(a.loc()).Format("02/01 15:04")
				}
				v.Updates = append(v.Updates, x)
			}
			d.Reboot = v
		}
	}
	if d.Offline {
		d.Account, d.Brand, d.Dark = known.Account, known.Catalog.Brand, known.Catalog.Dark
		d.User, d.Domain, d.Initials = splitAccount(known.Account)
		if known.Catalog.AppName != "" {
			d.Title = known.Catalog.AppName
		}
		d.Desk, d.HasGuides = a.deskOf(known.Catalog.Desk), known.Catalog.Guides > 0
	}
	d.Previous = a.previousView(resp.Catalog, d.Install)
	if d.Tab == tabStore {
		a.storeFilter(&d, r.URL.Query())
		suggestPrefill(&d, draft)
	}
	if d.Error == "" {
		if sv := a.shieldFetch(ctx, d.Tab == tabShield); sv != nil {
			sp := a.shieldPageOf(sv)
			d.Protection = []tab{{ID: tabShield, Label: "Minha Proteção", Alert: len(sp.Actions) > 0}}
			if d.Tab == tabShield {
				d.Shield = sp
			}
		} else if d.Tab == tabShield {
			d.Tab = tabUpdates // sem Shield (agente, servidor ou política): a aba não existe
		}
	} else if home {
		if d.Tab = tabUpdates; d.Offline { // sem falar com o patchd, a página de sempre mostra o erro; ou o que ainda funciona
			d.Tab = tabSolve
		}
	}
	a.macPage(&d, mac, home)
	a.minePage(ctx, &d, resp, r.URL.Query())
	a.spacePage(&d, resp, r.URL.Query())
	a.printersPage(ctx, &d, resp, r.URL.Query())
	if d.Offline {
		resp = known
	}
	a.guidesPage(ctx, &d, resp, r.URL.Query())
	a.solvePage(ctx, &d, resp, r.URL.Query())
	d.Tabs = []tab{
		{ID: tabUpdates, Label: "Atualizações", Count: len(d.Updates) + windowsCount(d.Windows) + osCount(d.OS)},
		{ID: tabStore, Label: "Loja"},
		{ID: tabRequests, Label: "Meus pedidos"},
	}
	if d.Reboot != nil && a.onMac() && !d.Reboot.Known && d.Reboot.JobID == 0 {
		d.Reboot = nil // o macOS não diz se há um pendente: a aba só diria que não sabe
	}
	if d.Reboot != nil { // agentes até a v0.17.2 não trazem o reinício
		d.Computer = append(d.Computer, tab{ID: tabReboot, Label: "Reinício", Alert: d.Reboot.Options != nil})
	} else if d.Tab == tabReboot && d.Error == "" {
		d.Tab = tabUpdates
	}
	if d.Tab == tabHelp && d.Help == nil && d.Desk == nil && d.Error == "" {
		d.Tab = tabUpdates // o servidor não recebe pedidos de ajuda
	}
	for _, l := range [][]tab{d.Protection, d.Tabs, d.Computer, d.Support} {
		for i := range l {
			l[i].Href = a.base() + "?aba=" + l[i].ID
			if l[i].Active = l[i].ID == d.Tab; l[i].Active {
				d.TabLabel = l[i].Label
			}
		}
	}
	d.Version = a.Version
	d.Queue = a.queueView()
	for i := range d.Updates {
		it := &d.Updates[i]
		it.Queued = slices.Contains(d.Queue.Waiting, it.App)
		it.Running = it.App == d.Queue.Current
		if !it.Queued && !it.Running && it.Pending == 0 {
			d.UpdateAll++
		}
	}
	if d.UpdateAll < 2 {
		d.UpdateAll = 0
	}
	if len(d.Queue.Waiting) > 0 || d.Queue.Current != "" {
		refresh = true // a página acompanha a fila sozinha
	}
	a.mu.Lock()
	if a.logoSHA != "" {
		d.Logo = a.base() + "logo?v=" + a.logoSHA[:16]
	}
	a.mu.Unlock()
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	if refresh && d.Tab != tabHelp { // recarregar apagaria o que a pessoa está escrevendo
		h.Set("Refresh", "15") // a página acompanha a instalação sozinha (sem JavaScript)
	}
	if d.Tab == tabSystems {
		h.Set("Refresh", "60") // quem deixou aberta vê quando voltar
	}
	if d.Mac != nil && d.Mac.Bar {
		h.Set("Refresh", "20") // o download anda
	}
	if d.Space != nil && d.Space.Running {
		h.Set("Refresh", "2")
		a.mu.Lock()
		a.flash = d.Flash // a página volta já: a mensagem fica até a que a pessoa vai ler
		a.mu.Unlock()
	}
	if d.Solve != nil && d.Solve.Running {
		h.Set("Refresh", "2; url="+a.base()+"?aba="+tabSolve+"&ver=resultado")
		a.mu.Lock()
		a.flash = d.Flash // como no Liberar espaço: a mensagem espera a página que a pessoa vai ler
		a.mu.Unlock()
	}
	if d.Tab == tabHelp && d.Help != nil && d.Help.Photo != nil && d.Help.Photo.Wait > 0 {
		h.Set("Refresh", strconv.Itoa(d.Help.Photo.Wait)) // a foto está para sair: a página volta com ela
	}
	_ = pageTmpl.Execute(w, d)
}

// splitAccount separa DOMINIO\usuario e tira as iniciais do usuário (o painel não guarda foto).
func splitAccount(acc string) (user, domain, initials string) {
	user = acc
	if i := strings.LastIndexByte(acc, '\\'); i >= 0 {
		domain, user = acc[:i], acc[i+1:]
	}
	words := strings.FieldsFunc(user, func(r rune) bool { return unicode.IsSpace(r) || r == '.' || r == '_' || r == '-' })
	var out []rune
	for i, w := range words {
		if i != 0 && i != len(words)-1 {
			continue
		}
		if r := []rune(w); len(r) > 0 && unicode.IsLetter(r[0]) {
			out = append(out, unicode.ToUpper(r[0]))
		}
	}
	if len(out) == 0 {
		out = []rune{'?'}
	}
	return user, domain, string(out)
}

// syncLogo guarda o logotipo que o agente anuncia na loja (want: o SHA-256). O agente já
// conferiu; a página confere de novo antes de servir (o canal é local, mas não custa).
func (a *App) syncLogo(ctx context.Context, want string) {
	a.mu.Lock()
	have := a.logoSHA
	if want == "" {
		a.logoSHA, a.logoType, a.logoData = "", "", nil
	}
	a.mu.Unlock()
	if want == "" || want == have {
		return
	}
	resp, err := a.Call(ctx, localapi.Request{Op: localapi.OpLogo})
	if err != nil || !resp.OK || len(resp.Logo) == 0 {
		return
	}
	sum := sha256.Sum256(resp.Logo)
	ct, _, _, err := ui.CheckLogo(resp.Logo)
	if hex.EncodeToString(sum[:]) != want || err != nil {
		return
	}
	a.mu.Lock()
	a.logoSHA, a.logoType, a.logoData = want, ct, resp.Logo
	a.mu.Unlock()
}

// logo serve o logotipo guardado (Aula 19.1b).
func (a *App) logo(w http.ResponseWriter, r *http.Request) {
	a.mu.Lock()
	data, ct := a.logoData, a.logoType
	a.mu.Unlock()
	if data == nil {
		http.Error(w, "não encontrado", http.StatusNotFound)
		return
	}
	h := w.Header()
	h.Set("Content-Type", ct)
	h.Set("Cache-Control", "private, max-age=86400")
	h.Set("Content-Length", strconv.Itoa(len(data)))
	_, _ = w.Write(data)
}

// stateLabel é o estado do job em palavras do usuário, com a cor.
func stateLabel(s string) (label, class string) {
	switch s {
	case "pendente":
		return "Na fila", "andamento"
	case "aguardando aprovação": // Aula 18.4: os pedidos que passam pela TI
		return "Com a TI", "atencao"
	case "recusado pela TI":
		return "Recusado pela TI", "erro"
	case "expirado sem aprovação":
		return "Expirou sem resposta da TI", "neutro"
	case "entregue":
		return "Instalando", "andamento"
	case "concluido":
		return "Concluído", "sucesso"
	case "adiado":
		return "Adiado", "atencao"
	case "falhou":
		return "Não deu certo", "erro"
	case "rejeitado":
		return "Recusado pelo computador", "erro"
	case "cancelado":
		return "Cancelado pelo suporte", "neutro"
	case "expirado":
		return "Expirou (o computador ficou desligado)", "neutro"
	case "dispensado":
		return "Não foi necessário", "neutro"
	default:
		return s, "neutro"
	}
}

func (a *App) now() time.Time {
	if a.Now == nil {
		return time.Now()
	}
	return a.Now()
}

func (a *App) loc() *time.Location {
	if a.Loc == nil {
		return time.Local
	}
	return a.Loc
}

func (a *App) request(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 4<<10)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "formulário inválido", http.StatusBadRequest)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 90*time.Second)
	defer cancel()
	req := localapi.Request{Op: localapi.OpRequest, App: r.PostForm.Get("app"), Action: r.PostForm.Get("action"), Close: r.PostForm.Get("fechar") == "1"}
	back := tabUpdates
	switch req.Action {
	case protocol.SelfServiceInstall:
		back = tabStore
	case protocol.SelfServiceReboot:
		back = tabReboot
		at, ok := a.rebootAt(r.PostForm.Get("quando"))
		if !ok {
			a.setFlash(flash{"erro", "Escolha uma das horas da lista."})
			http.Redirect(w, r, a.base()+"?aba="+back, http.StatusSeeOther)
			return
		}
		req.At = at
	}
	if req.Close {
		back = tabRequests // o botão fica em Meus pedidos
	}
	resp, err := a.Call(ctx, req)
	var f flash
	switch {
	case err != nil:
		f = flash{"erro", "Não foi possível falar com o patchd neste computador: " + err.Error()}
	case !resp.OK:
		f = flash{"erro", userError(resp)}
	case resp.Result.Status == protocol.SelfServiceApproval: // Aula 18.4: guardado para a TI
		f = flash{"sucesso", resp.Result.Message}
		back = tabRequests
		a.kickWatch()
	case resp.Result.Status == protocol.SelfServiceCreated:
		f = flash{"sucesso", resp.Result.Message}
		if back != tabReboot {
			back = tabRequests // o pedido aceito é acompanhado em Meus pedidos
		}
		a.kickWatch() // e o aviso de "terminou" vem do ícone
	default:
		f = flash{"atencao", resp.Result.Message}
	}
	a.setFlash(f)
	// Recarregar a página não repete o pedido (POST, depois GET).
	http.Redirect(w, r, a.base()+"?aba="+back, http.StatusSeeOther)
}

func (a *App) setFlash(f flash) {
	a.mu.Lock()
	a.flash = &f
	a.mu.Unlock()
}

// rebootAt lê a hora escolhida: "agora" (nil) ou um instante da lista (segundos Unix), entre
// 1 minuto e 12 horas à frente. O servidor confere de novo.
func (a *App) rebootAt(v string) (*time.Time, bool) {
	if v == "agora" {
		return nil, true
	}
	n, err := strconv.ParseInt(v, 10, 64)
	if err != nil {
		return nil, false
	}
	at := time.Unix(n, 0).UTC()
	if d := at.Sub(a.now()); d < time.Minute || d > 12*time.Hour {
		return nil, false
	}
	return &at, true
}

// userError traduz o erro do canal para quem está na frente do computador.
func userError(r localapi.Response) string {
	switch r.Code {
	case localapi.CodeOff:
		return "O autoatendimento está desligado. Fale com o suporte."
	case localapi.CodeUnavailable:
		return "O servidor de atualizações não respondeu. Tente de novo em alguns minutos."
	case localapi.CodeLimit, localapi.CodeBusy:
		return sentence(r.Error)
	default:
		return "Não deu certo (" + r.Error + "). Se continuar, fale com o suporte."
	}
}

// sentence: primeira letra maiúscula e ponto final.
func sentence(s string) string {
	r := []rune(s)
	if len(r) == 0 {
		return ""
	}
	r[0] = unicode.ToUpper(r[0])
	return string(r) + "."
}

// Notice é o resumo para o aviso do ícone.
type Notice struct {
	Updates []string // nomes dos programas com atualização para o usuário
	Done    []string // pedidos que terminaram (17.5): "7-Zip 26.04: instalado"
	Reboot  bool     // reinício pendente sem hora escolhida (17.6)
	// Shield (shield.go): o aviso da "Minha Proteção" e o texto novo do ícone ("": o mesmo).
	Shield *protocol.ShieldNotice
	Tip    string
	Help   bool                        // os Done são todos de pedidos de ajuda
	IT     *protocol.SelfServiceNotice // um aviso da TI (notices.go)
	Mine   []protocol.MyItem           // o que precisa de ação neste computador (mycomputer.go)
	Mac    string                      // o lembrete da atualização do macOS (mac.go)
}

// Tab é a aba que o clique no aviso abre.
func (n Notice) Tab() string {
	switch {
	case n.Mac != "":
		return tabMac
	case len(n.Mine) > 0:
		return tabMine
	case n.Help && len(n.Done) > 0:
		return tabHelp
	case len(n.Done) > 0:
		return tabRequests
	case n.Reboot:
		return tabReboot
	case n.Shield != nil && len(n.Updates) == 0:
		return tabShield
	}
	return tabUpdates
}

// noticeText é o título e o texto do balão. O fim de um pedido vem antes: é a resposta ao
// que o usuário acabou de pedir.
func noticeText(n Notice) (title, text string) {
	title, text = noticeRaw(n)
	return clipBalloon(title, balloonTitle), clipBalloon(text, balloonText)
}

// O balão do Windows guarda até 63 unidades UTF-16 no título e 255 no texto (os campos de 64
// e 256 do NOTIFYICONDATA, com o zero do fim) e corta o resto sem aviso.
const (
	balloonTitle = 63
	balloonText  = 255
)

// clipBalloon corta s em max unidades UTF-16 sem partir caractere (o emoji ocupa duas), com
// "…" no fim quando corta.
func clipBalloon(s string, max int) string {
	units := 0
	for i, r := range s {
		units += utf16.RuneLen(r)
		if units > max {
			cut, n := s[:i], 0
			for _, r := range cut {
				n += utf16.RuneLen(r)
			}
			for n > max-1 { // a vaga do "…"
				r, size := utf8.DecodeLastRuneInString(cut)
				cut, n = cut[:len(cut)-size], n-utf16.RuneLen(r)
			}
			return strings.TrimRight(cut, " ") + "…"
		}
	}
	return s
}

func noticeRaw(n Notice) (title, text string) {
	switch {
	case n.Mac != "":
		return "Atualização do Mac", n.Mac
	case len(n.Mine) > 0:
		return mineNotice(n.Mine)
	case n.IT != nil:
		return "Aviso da TI", strings.Join(strings.Fields(n.IT.Text), " ")
	case len(n.Done) == 1 && (strings.Contains(n.Done[0], "pela TI") || strings.Contains(n.Done[0], "da TI")):
		return "Resposta da TI", n.Done[0] + "."
	case len(n.Done) == 1:
		return "Pedido concluído", n.Done[0] + "."
	case len(n.Done) > 1:
		return "Pedidos concluídos", strings.Join(n.Done, "; ") + "."
	case n.Reboot:
		return "Reinício pendente", "Para concluir as atualizações, este computador precisa reiniciar. Clique para escolher a hora."
	case n.Shield != nil && len(n.Updates) == 0:
		return n.Shield.Title, n.Shield.Text
	}
	switch len(n.Updates) {
	case 0:
		return "", ""
	case 1:
		if title, _, _ := strings.Cut(n.Updates[0], " ("); strings.HasPrefix(title, "Atualizações do ") { // do Windows, do sistema
			return title, n.Updates[0] + " liberadas pela TI para este computador. Clique para instalar."
		}
		return "Atualização disponível", n.Updates[0] + " tem uma versão nova para você. Clique para atualizar."
	default:
		return "Atualizações disponíveis", fmt.Sprintf("%d programas têm versão nova para você: %s. Clique para ver.",
			len(n.Updates), strings.Join(n.Updates, ", "))
	}
}

// FastCheck: com pedido em andamento, a conferência fica mais frequente, para o aviso de
// "terminou" chegar logo.
const FastCheck = 30 * time.Second

// ApprovalCheck (Aula 18.4): com pedido esperando a TI, a conferência é a cada 5 minutos —
// a decisão leva horas; não precisa de 30 s.
const ApprovalCheck = 5 * time.Minute

// doneText é como o fim do pedido aparece no balão.
func doneText(j protocol.SelfServiceJob) string {
	what := strings.TrimSpace(j.Name + " " + j.Version)
	switch j.State {
	case "concluido":
		return what + ": pronto"
	case "adiado":
		return what + ": adiado (feche o programa e peça de novo)"
	case "dispensado":
		return what + ": não foi necessário"
	case "recusado pela TI": // Aula 18.4
		if j.Detail != "" {
			return what + ": recusado pela TI (" + strings.TrimPrefix(j.Detail, "motivo: ") + ")"
		}
		return what + ": recusado pela TI"
	case "expirado sem aprovação":
		return what + ": expirou sem resposta da TI"
	default:
		return what + ": não deu certo (veja em Meus pedidos)"
	}
}

// Watch confere a loja depois de first e a cada every (FastCheck com pedido em andamento,
// ou logo depois de um pedido aceito) e avisa: atualização nova para o usuário (a mesma
// lista não é repetida), pedido que terminou e reinício pendente sem hora escolhida (a cada
// every, enquanto durar).
func (a *App) Watch(ctx context.Context, first, every time.Duration, out chan<- Notice) {
	fast := a.fast
	if fast == 0 {
		fast = FastCheck
	}
	wait := first
	var last []string
	open := map[int64]bool{} // pedidos em andamento na última conferência
	approval := a.approvalEvery
	if approval == 0 {
		approval = ApprovalCheck
	}
	waiting := map[int64]protocol.SelfServiceJob{} // Aula 18.4: pedidos com a TI na última conferência
	var rebootSaid time.Time                       // último aviso de reinício pendente (repete a cada every)
	var sugSeen map[int64]string                   // o estado das sugestões na última conferência (nil: ainda nenhuma)
	var helpSeen map[int64]string                  // os pedidos de ajuda na última conferência
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		case <-a.kicked():
		}
		wait = every
		cctx, cancel := context.WithTimeout(ctx, 90*time.Second)
		resp, err := a.Call(cctx, localapi.Request{Op: localapi.OpCatalog})
		cancel()
		if err != nil || !resp.OK {
			continue
		}
		a.remember(resp.Catalog) // quem nunca abriu a página também precisa dela sem a rede
		var n Notice
		var ids []string
		for _, it := range resp.Catalog.Items {
			if it.Action == protocol.SelfServiceUpdate {
				ids, n.Updates = append(ids, it.App), append(n.Updates, it.Name)
			}
		}
		if w := resp.Catalog.Windows; w != nil && len(w.Updates) > 0 && w.JobID == 0 && w.Problem == "" {
			kbs := make([]string, 0, len(w.Updates))
			for _, u := range w.Updates {
				kbs = append(kbs, u.KB)
			}
			ids = append(ids, "windows:"+strings.Join(kbs, ","))
			n.Updates = append(n.Updates, fmt.Sprintf("Atualizações do Windows (%d)", len(w.Updates)))
		}
		if o := resp.Catalog.OS; osReady(o) { // o Linux tem pacote novo quase todo dia: avisa quando passa a haver, e não a cada um
			ids = append(ids, "sistema")
			n.Updates = append(n.Updates, fmt.Sprintf("Atualizações do sistema (%d)", o.Total))
		}
		if slices.Equal(ids, last) {
			n.Updates = nil
		}
		last = ids
		now := map[int64]bool{}
		for _, j := range resp.Catalog.Requests {
			switch {
			case j.State == "pendente" || j.State == "entregue":
				now[j.ID] = true
			case open[j.ID]:
				n.Done = append(n.Done, doneText(j))
			}
		}
		open = now
		// Aula 18.4: o pedido que estava com a TI e saiu da fila. Se ele ainda aparece, foi
		// recusado ou expirou; se sumiu, virou job (aprovado) — o job entra no "open" acima.
		waitNow := map[int64]protocol.SelfServiceJob{}
		for _, j := range resp.Catalog.Requests {
			if j.ID == 0 && j.Request > 0 && j.State == "aguardando aprovação" {
				waitNow[j.Request] = j
			}
		}
		for id, prev := range waiting {
			if _, still := waitNow[id]; still {
				continue
			}
			i := slices.IndexFunc(resp.Catalog.Requests, func(j protocol.SelfServiceJob) bool { return j.ID == 0 && j.Request == id })
			if i >= 0 {
				n.Done = append(n.Done, doneText(resp.Catalog.Requests[i]))
			} else {
				n.Done = append(n.Done, strings.TrimSpace(prev.Name+" "+prev.Version)+": aprovado pela TI; a instalação começa em instantes")
			}
		}
		waiting = waitNow
		// A resposta da TI a uma sugestão (o estado mudou desde a última conferência). Na
		// primeira conferência só guarda: o que já estava respondido não vira aviso.
		sugNow := map[int64]string{}
		sugOpen := false
		for _, sg := range resp.Catalog.Suggestions {
			sugNow[sg.ID] = sg.State
			sugOpen = sugOpen || protocol.SuggestionOpen(sg.State)
			if prev, ok := sugSeen[sg.ID]; sugSeen != nil && (!ok && sg.State != protocol.SuggestionNew || ok && prev != sg.State) {
				if t := suggestionNotice(sg); t != "" {
					n.Done = append(n.Done, t)
				}
			}
		}
		sugSeen = sugNow
		// O mesmo com os pedidos de ajuda: a TI assumiu, respondeu ou resolveu.
		helpNow, others := map[int64]string{}, len(n.Done)
		if hs := resp.Catalog.Help; hs != nil {
			for _, t := range hs.Tickets {
				helpNow[t.ID] = helpKey(t)
				sugOpen = sugOpen || protocol.HelpOpen(t.State)
				if prev, ok := helpSeen[t.ID]; helpSeen != nil && ok && prev != helpNow[t.ID] {
					if s := helpNotice(t, prev); s != "" {
						n.Done = append(n.Done, s)
					}
				}
			}
		}
		helpSeen = helpNow
		n.Help = others == 0 && len(n.Done) > 0
		if sugOpen && wait > approval {
			wait = approval // a resposta leva horas, como a aprovação
		}
		if rb := resp.Catalog.Reboot; rb != nil && rb.Allowed && rb.Pending != nil && *rb.Pending && rb.JobID == 0 &&
			time.Since(rebootSaid) >= every-time.Minute {
			n.Reboot, rebootSaid = true, time.Now()
		}
		if len(waitNow) > 0 && wait > approval {
			wait = approval
		}
		if len(now) > 0 || resp.Catalog.OpenJob > 0 {
			wait = fast
		}
		if len(n.Updates) > 0 || len(n.Done) > 0 || n.Reboot {
			select {
			case out <- n:
			default: // o ícone ainda não leu o anterior
			}
		}
	}
}

// kick: um pedido aceito pela página antecipa a próxima conferência.
func (a *App) kickChan() chan struct{} {
	a.kickOnce.Do(func() { a.kick = make(chan struct{}, 1) })
	return a.kick
}

func (a *App) kicked() <-chan struct{} { return a.kickChan() }

func (a *App) kickWatch() {
	select {
	case a.kickChan() <- struct{}{}:
	default:
	}
}

var pageTmpl = template.Must(template.New("p").Parse(`<!doctype html>
<html lang="pt-BR"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<title>{{if .TabLabel}}{{.TabLabel}} · {{end}}{{.Title}}</title><link rel="stylesheet" href="{{.Base}}estilo.css">{{if .Dark}}<link rel="stylesheet" href="{{.Base}}escuro.css" media="(prefers-color-scheme: dark)">{{end}}</head><body>
<input type="checkbox" id="menu" class="menu-chk" aria-label="recolher ou abrir o menu lateral">
<aside class="lado" aria-label="menu lateral">
<a class="marca" href="{{.Base}}" title="{{.Title}}">{{if .Logo}}<img src="{{.Logo}}" alt="" width="36" height="36">{{else}}<span class="escudo">` + ui.ShieldSVG + `</span>{{end}}<span class="rot">{{.Title}}{{if .Brand}}<small>{{.Brand}}</small>{{end}}</span></a>
{{if .Account}}<div class="usuario" title="{{.Account}}"><span class="avatar" aria-hidden="true">{{.Initials}}</span><span class="rot">{{if .DisplayName}}<strong>{{.DisplayName}}</strong><small>({{.Account}}) · este computador</small>{{else}}<strong>{{.User}}</strong><small>{{if .Domain}}{{.Domain}} · {{end}}este computador</small>{{end}}</span></div>{{end}}
<nav aria-label="seções">
{{if .Protection}}<p class="grupo"><span class="rot">Proteção</span></p>
{{range .Protection}}{{template "item" .}}{{end}}{{end}}
<p class="grupo"><span class="rot">Software</span></p>
{{range .Tabs}}{{template "item" .}}{{end}}
{{if .Computer}}<p class="grupo"><span class="rot">Computador</span></p>
{{range .Computer}}{{template "item" .}}{{end}}{{end}}
{{if .Support}}<p class="grupo"><span class="rot">Equipe de TI</span></p>
{{range .Support}}{{template "item" .}}{{end}}{{end}}
</nav></aside>
<label for="menu" class="veu" aria-hidden="true"></label>
<div class="area">
<header class="barra-topo">
<label for="menu" class="hamb" title="Recolher ou abrir o menu">` + ui.IcMenu + `<span class="sr">menu</span></label>
<span class="trilha"><span class="secao">{{.Title}}</span>{{if .TabLabel}}<span class="sep" aria-hidden="true">›</span><span class="titulo">{{.TabLabel}}</span>{{end}}</span>
<span class="selos"><span class="consulta">Consultado às {{.Checked}}</span><a class="btn-atualizar" href="{{.Base}}?aba={{.Tab}}{{if .Offline}}&amp;de=novo{{end}}" title="consultar de novo">` + ui.IcAtualizar + `<span>Atualizar</span></a>{{if .Version}}<span class="selo" title="versão do patchd neste computador">Agente <b>{{.Version}}</b></span>{{end}}</span>
</header>
<main>
{{with .Flash}}<p class="aviso {{.Kind}}" role="status">{{.Text}}</p>{{end}}
{{if and .Mac .Error}}<p class="aviso atencao sem-ti" role="status">{{.Error}} <b>Atualizar o Mac funciona assim mesmo.</b></p>{{template "mac" .}}
{{else if and .Offline (or .Solve .Guides)}}<p class="aviso atencao sem-ti" role="status">Este computador não está falando com o servidor da TI. As atualizações, a loja e os pedidos voltam quando ele responder; <b>conferir o computador{{if .HasGuides}} e ler os guias{{end}} funciona assim mesmo.</b></p>{{if .Solve}}{{template "resolver" .}}{{else}}{{template "guias" .}}{{end}}
{{else if .Error}}<p class="aviso erro" role="alert">{{.Error}}</p>{{if .Offline}}<p class="botoes"><a class="btn" href="{{.Base}}?aba=resolver">Conferir este computador</a></p>{{end}}{{else}}
{{range .Notices}}{{if not (and .System (eq $.Tab "sistemas"))}}<p class="aviso {{.Class}} aviso-ti" role="status"><b>Aviso da TI</b> <small>{{.When}}{{with .Until}} · vale até {{.}}{{end}}</small><br>{{.Text}}</p>{{end}}{{end}}
{{with .MacAsk}}<p class="aviso atencao pedido-mac" role="status">{{.}} <a href="{{$.Base}}?aba=mac">Ver como fazer</a></p>{{end}}
{{if .Busy}}<p class="aviso andamento" role="status"><span class="gira" aria-hidden="true"></span>Há uma instalação em andamento neste computador (pedido nº {{.Busy}}). Esta página se atualiza sozinha.</p>{{end}}
{{if eq .Tab "atualizacoes"}}{{template "atualizacoes" .}}{{else if eq .Tab "loja"}}{{template "loja" .}}{{else if eq .Tab "reinicio"}}{{template "reinicio" .}}{{else if eq .Tab "protecao"}}{{template "protecao" .}}{{else if eq .Tab "ajuda"}}{{if .Desk}}{{template "chamado" .}}{{else}}{{template "ajuda" .}}{{end}}{{else if eq .Tab "computador"}}{{template "computador" .}}{{else if eq .Tab "guias"}}{{template "guias" .}}{{else if eq .Tab "impressoras"}}{{template "impressoras" .}}{{else if eq .Tab "espaco"}}{{template "espaco" .}}{{else if eq .Tab "sistemas"}}{{template "sistemas" .}}{{else if eq .Tab "resolver"}}{{template "resolver" .}}{{else if eq .Tab "mac"}}{{template "mac" .}}{{else}}{{template "pedidos" .}}{{end}}
{{end}}
</main></div></body></html>
{{define "icone"}}{{if eq . "atualizacoes"}}` + ui.IcAtualizar + `{{else if eq . "loja"}}` + ui.IcLoja + `{{else if eq . "pedidos"}}` + ui.IcPedidos + `{{else if eq . "reinicio"}}` + ui.IcReinicio + `{{else if eq . "protecao"}}` + IcEscudo + `{{else if eq . "ajuda"}}` + IcAjuda + `{{else if eq . "computador"}}` + ui.IcFrota + `{{else if eq . "guias"}}` + IcGuias + `{{else if eq . "impressoras"}}` + IcImpressora + `{{else if eq . "espaco"}}` + IcDisco + `{{else if eq . "sistemas"}}` + IcSistemas + `{{else if eq . "resolver"}}` + IcResolver + `{{else if eq . "mac"}}` + IcMac + `{{end}}{{end}}
{{define "item"}}<a href="{{.Href}}" title="{{.Label}}"{{if .Active}} class="ativo" aria-current="page"{{end}}>{{template "icone" .ID}}<span class="rot">{{.Label}}</span>{{if .Count}}<span class="cont" title="atualizações disponíveis">{{.Count}}</span>{{end}}{{if .Alert}}<span class="cont alerta" title="{{if eq .ID "protecao"}}ação sua pendente{{else if eq .ID "ajuda"}}a TI respondeu{{else if eq .ID "computador"}}algo precisa de você{{else if eq .ID "sistemas"}}há sistema fora do ar{{else if eq .ID "mac"}}é a sua vez{{else}}reinício pendente{{end}}">!</span>{{end}}</a>{{end}}
{{define "atualizacoes"}}{{with .Previous}}<p class="aviso andamento">Computador novo? {{if eq (len .Items) 1}}Falta um programa{{else}}Faltam {{len .Items}} programas{{end}} do que você usava antes ({{.Computer}}). <a href="{{$.Base}}?aba=loja#anterior">Ver a lista</a></p>{{end}}<section><div class="cab"><h1>Atualizações para você</h1>{{if .UpdateAll}}<form method="post" action="{{$.Base}}atualizar-tudo"><button type="submit">Atualizar tudo ({{.UpdateAll}})</button></form>{{end}}</div>
{{with .Queue}}{{if .Waiting}}<div class="fila" role="status"><span class="gira" aria-hidden="true"></span><span>Atualizando tudo, uma de cada vez: {{len .Waiting}} na fila. Deixe a Central aberta até terminar.</span><form method="post" action="{{$.Base}}cancelar-fila"><button class="sec" type="submit">Cancelar o restante</button></form></div>{{end}}
{{if .Failed}}<ul class="falhas">{{range .Failed}}<li>{{.}}</li>{{end}}</ul>{{end}}{{end}}
{{if .Updates}}<ul class="lista">{{range .Updates}}<li><div><strong>{{.Name}}</strong><span class="ver">{{.Installed}} → <b>{{.Target}}</b>{{if .Approval}} · com aprovação da TI{{end}}</span>{{if .Replaces}}<span class="det">Troca a instalação: a atual sai e o programa volta na versão nova em alguns minutos.</span>{{end}}</div>
{{if .Pending}}<span class="selo atencao">Com a TI (pedido nº {{.Pending}})</span>{{else if .Running}}<span class="selo andamento">Instalando</span>{{else if .Queued}}<span class="selo neutro">Na fila</span>{{else}}<form method="post" action="{{$.Base}}pedir"><input type="hidden" name="app" value="{{.App}}"><input type="hidden" name="action" value="atualizar">
<button type="submit"{{if $.Busy}} disabled{{end}}>{{if .Approval}}Pedir à TI{{else}}Atualizar{{end}}</button></form>{{end}}</li>{{end}}</ul>
<p class="nota">Feche o programa antes de atualizar. A instalação roda em segundo plano e leva poucos minutos.</p>
{{else}}<p class="vazio">Nenhum programa com atualização para você neste computador.</p>{{end}}
</section>
{{template "windows" .}}{{template "sistema" .}}
{{if .Awaiting}}<section><h2>Versão nova a caminho</h2><p class="nota">O fabricante já publicou uma versão mais nova destes programas; a equipe de TI confere e aprova antes de liberar. Depois disso, a atualização chega sozinha ou aparece acima para você atualizar.</p><ul class="lista">{{range .Awaiting}}<li><div><strong>{{.Name}}</strong><span class="ver">{{.Installed}} → {{.Newer}}</span></div><span class="selo atencao">aguardando a TI</span></li>{{end}}</ul></section>{{end}}
{{if .Current}}<section><h2>Em dia</h2><ul class="lista">{{range .Current}}<li><div><strong>{{.Name}}</strong><span class="ver">{{.Installed}}</span></div><span class="selo sucesso">✓ em dia</span></li>{{end}}</ul></section>{{end}}
{{end}}
{{define "loja"}}{{with .Confirm}}<section class="confirma"><h1>Instalar {{.Name}}?</h1>
{{if .Approval}}<p>O pedido{{if .Target}} da versão <b>{{.Target}}</b>{{end}} vai para a aprovação da equipe de TI. Aprovado, a instalação começa sozinha, em segundo plano; você acompanha em Meus pedidos.</p>
{{else if not .Target}}<p>O programa será instalado neste computador, em segundo plano, e aparece no menu quando terminar. Pode levar alguns minutos; você pode continuar trabalhando.</p>
{{else if .PerUser}}<p>A versão <b>{{.Target}}</b> será instalada só para você (no seu usuário), em segundo plano, aprovada pela equipe de TI. Fique conectado até terminar: leva poucos minutos, e você pode continuar trabalhando.</p>
{{else}}<p>A versão <b>{{.Target}}</b> será instalada neste computador, em segundo plano, aprovada pela equipe de TI. Leva poucos minutos; você pode continuar trabalhando.</p>{{end}}
<div class="botoes"><form method="post" action="{{$.Base}}pedir"><input type="hidden" name="app" value="{{.App}}"><input type="hidden" name="action" value="instalar">
<button type="submit"{{if and $.Busy (not .Approval)}} disabled{{end}}>{{if .Approval}}Pedir à TI{{else}}Instalar agora{{end}}</button></form><a class="sec" href="{{$.Base}}?aba=loja">Cancelar</a></div></section>{{end}}
{{if and .Previous (not .Filtered)}}<section id="anterior"><h1>Do seu computador anterior</h1><p class="nota">Estavam no {{.Previous.Computer}}, que você usou até {{.Previous.Last}}, e faltam neste. Instale só o que ainda precisa.</p><ul class="lista">{{range .Previous.Items}}<li><div><strong>{{.Name}}</strong><span class="ver">{{if .Target}}versão {{.Target}}{{else}}na versão deste sistema{{end}}{{if .PerUser}} · só no seu usuário{{end}}{{if .Approval}} · com aprovação da TI{{end}}</span></div>
{{if .Pending}}<span class="selo atencao">Com a TI (pedido nº {{.Pending}})</span>{{else}}<a class="btn" href="{{$.Base}}?aba=loja&amp;confirmar={{.App}}">{{if .Approval}}Pedir à TI{{else}}Instalar{{end}}</a>{{end}}</li>{{end}}</ul></section>{{end}}
{{if or .Cats .Install .Installed .Unavailable .Search}}<div class="loja-filtro">{{if .Cats}}<nav class="cats" aria-label="categorias da loja">{{range .Cats}}<a href="{{.Href}}"{{if .Active}} class="ativa" aria-current="page"{{end}}>{{.Label}}<span class="n">{{.Count}}</span></a>{{end}}</nav>{{end}}
<form class="busca-loja" method="get" action="{{$.Base}}" role="search"><input type="hidden" name="aba" value="loja">{{if .Category}}<input type="hidden" name="categoria" value="{{.Category}}">{{end}}<label for="busca-loja" class="sr">Buscar programa pelo nome</label><input id="busca-loja" type="search" name="busca" value="{{.Search}}" placeholder="Buscar programa pelo nome" maxlength="60"><button type="submit">Buscar</button>{{if .Search}}<a class="sec" href="{{.StoreClear}}">Limpar</a>{{end}}</form></div>{{end}}
<section><h1>Programas para instalar</h1>
{{if .Install}}<ul class="lista">{{range .Install}}<li><div><strong>{{.Name}}</strong><span class="ver">{{if .Target}}versão {{.Target}}{{else}}na versão deste sistema{{end}}{{if .PerUser}} · só no seu usuário{{end}}{{if .Approval}} · com aprovação da TI{{end}}</span></div>
{{if .Pending}}<span class="selo atencao">Com a TI (pedido nº {{.Pending}})</span>{{else}}<a class="btn" href="{{$.Base}}?aba=loja&amp;confirmar={{.App}}">{{if .Approval}}Pedir à TI{{else}}Instalar{{end}}</a>{{end}}</li>{{end}}</ul>
{{else if .Filtered}}<p class="vazio">Nenhum programa para instalar {{if .Search}}com “{{.Search}}” no nome{{if .Category}} nesta categoria{{end}}{{else}}nesta categoria{{end}}. <a href="{{.StoreAll}}">Ver todos</a></p>
{{else}}<p class="vazio">Nenhum programa novo disponível para você neste computador.</p>{{end}}
</section>
{{if .Installed}}<section><h2>Já instalados</h2><ul class="lista">{{range .Installed}}<li><div><strong>{{.Name}}</strong><span class="ver">{{.Installed}}</span></div><span class="selo sucesso">instalado</span></li>{{end}}</ul></section>{{end}}
{{if .Unavailable}}<section><h2>Indisponíveis agora</h2><ul class="lista">{{range .Unavailable}}<li><div><strong>{{.Name}}</strong><span class="ver">{{.Reason}}</span></div><span class="selo neutro">indisponível</span></li>{{end}}</ul></section>{{end}}
{{if not .Error}}<section id="sugerir" class="sugerir"><h2>Não achou o programa de que precisa?</h2><p class="nota">Sugira à equipe de TI. Ela avalia (licença, segurança, compatibilidade) e responde em Meus pedidos. A sugestão não instala nada.</p>
<form method="post" action="{{$.Base}}sugerir"><label for="sug-nome">Nome do programa</label><input id="sug-nome" type="text" name="nome" value="{{.SuggestName}}" minlength="2" maxlength="100" required autocomplete="off" placeholder="Ex.: editor de diagramas">
<label for="sug-detalhe">Para que você precisa <span class="opc">(opcional)</span></label><textarea id="sug-detalhe" name="detalhe" maxlength="500" rows="3" placeholder="Ex.: abrir os arquivos que recebo do fornecedor">{{.SuggestDetail}}</textarea>
<button type="submit">Sugerir à TI</button></form></section>{{end}}
{{end}}
{{define "reinicio"}}{{with .Reboot}}<section><h1>Reinício do computador</h1>
{{if not .Allowed}}<p class="vazio">Neste computador (um servidor), o reinício é feito pela equipe de TI.</p>
{{else if .JobID}}<p class="aviso agendado">{{if .At}}Reinício agendado para as <b>{{.At}}</b>{{else}}Reinício a caminho{{end}} (pedido nº {{.JobID}}{{if .By}}, por {{.By}}{{end}}). Salve seu trabalho antes; um aviso aparece na tela perto da hora.</p>
{{template "reinicio-porque" .}}
{{else if .Options}}<p>Atualizações instaladas neste computador só terminam de valer depois de reiniciar. Escolha a melhor hora para você:</p>
<form method="post" action="{{$.Base}}pedir" class="horas"><input type="hidden" name="action" value="reiniciar">
<fieldset><legend>Quando reiniciar</legend>{{range .Options}}<label><input type="radio" name="quando" value="{{.Value}}"{{if .First}} checked{{end}}> {{.Label}}</label>{{end}}</fieldset>
<button type="submit">Agendar o reinício</button></form>
<p class="nota">Antes da hora marcada, um aviso aparece na tela; o computador reinicia na hora. Se houver outro reinício marcado para mais cedo (pela equipe de TI, por exemplo), vale o mais cedo.</p>
{{template "reinicio-porque" .}}
{{else if .Known}}<p class="vazio">✓ Nenhum reinício pendente neste computador.</p>
{{else}}<p class="vazio">O patchd ainda não sabe se este computador precisa reiniciar.</p>{{end}}
</section>{{end}}{{end}}
{{define "reinicio-porque"}}{{if .Reasons}}<section><h2>Por que reiniciar</h2><ul class="motivos">{{range .Reasons}}<li>{{.}}</li>{{end}}</ul></section>{{end}}
{{if .Updates}}<section><h2>O que foi atualizado{{if .Boot}} desde o último início ({{.Boot}}){{end}}</h2><ul class="lista">{{range .Updates}}<li><div><strong>{{.Name}}</strong><span class="ver">{{if .When}}{{.When}} · {{end}}{{.Source}}</span></div><span class="selo atencao">espera o reinício</span></li>{{end}}</ul></section>
{{else if or .Reasons .JobID}}<p class="nota">A lista do que foi instalado ainda não chegou ao servidor (ela vem com a próxima busca de atualizações{{if .Boot}}; último início: {{.Boot}}{{end}}).</p>{{end}}{{end}}
{{define "pedidos"}}<section><h1>Meus pedidos neste computador</h1>
{{if .Requests}}<ul class="lista">{{range .Requests}}<li><div><strong>{{.Name}} {{.Version}}</strong><span class="ver">{{if .ID}}pedido nº {{.ID}}{{else}}pedido à TI nº {{.Request}}{{end}} · {{.When}}</span>{{if .Detail}}<span class="det">{{.Detail}}</span>{{end}}{{if .CloseAction}}<form method="post" action="{{$.Base}}pedir"><input type="hidden" name="app" value="{{.App}}"><input type="hidden" name="action" value="{{.CloseAction}}"><input type="hidden" name="fechar" value="1"><button type="submit"{{if $.Busy}} disabled{{end}}>Fechar o programa e instalar agora</button></form>{{end}}</div>
<span class="selo {{.Class}}">{{.Label}}</span></li>{{end}}</ul>
{{else}}<p class="vazio">Você ainda não fez pedidos neste computador.</p>{{end}}
</section>
{{if .Suggestions}}<section id="sugestoes"><h2>Minhas sugestões de programa</h2><ul class="lista">{{range .Suggestions}}<li><div><strong>{{.Name}}</strong><span class="ver">sugestão nº {{.ID}} · {{.When}}</span>{{if .Detail}}<span class="det">Você escreveu: {{.Detail}}</span>{{end}}{{if .Answer}}<span class="resposta">Resposta da TI: {{.Answer}}</span>{{end}}</div>
<span class="selo {{.Class}}">{{.Label}}</span></li>{{end}}</ul></section>{{end}}
{{end}}` + helpTmpl + deskTmpl + mineTmpl + guidesTmpl + printersTmpl + spaceTmpl + systemsTmpl + solveTmpl + macTmpl))

// pageCSS: o arquivo estilo.css da Central (Aula 20.6): o layout do painel e o da Central.
var pageCSS = ui.LayoutCSS + css + solveCSS + changesCSS + macCSS + shieldCSS + ui.AskCSS(protocol.HelpAskCategories())

// darkCSS: o modo escuro da Central, gerado do mesmo CSS.
var darkCSS = sync.OnceValue(func() string { return ui.Dark(pageCSS) })

// css: o que é da Central, por cima do layout do painel (ui.LayoutCSS, Aula 19.1b).
const css = `
body{font-size:15px}
.lado .marca{font-size:1rem}
main{max-width:52rem;margin:0 auto;padding:1.5rem 1.5rem 3rem}
@media (max-width:600px){main{padding:1rem .9rem 2rem}.barra-topo{padding:0 .8rem}.trilha .secao,.trilha .sep{display:none}}
.consulta{color:var(--muted);font-size:.8rem;white-space:nowrap;align-self:center}
a.btn-atualizar{display:inline-flex;align-items:center;gap:.35rem;padding:.2rem .65rem;border:1px solid var(--borda);border-radius:999px;color:var(--texto);
text-decoration:none;font-size:.8rem;background:#fff;white-space:nowrap}a.btn-atualizar:hover{background:#f1f3f7}a.btn-atualizar .ic{width:14px;height:14px}
.selos{align-items:center}
@media (max-width:960px){.selos{display:flex}.consulta,.selos .selo{display:none}}
.lado .cont.alerta{background:#b45309}
.cab{display:flex;align-items:center;justify-content:space-between;gap:1rem;margin:0 0 .75rem}.cab h1{margin:0}
.fila{display:flex;align-items:center;gap:.7rem;padding:.65rem .85rem;border:1px solid #c3dbf5;background:#eef5fd;color:#0b3f73;border-radius:var(--raio);margin:0 0 .75rem}
a.btn-ir{flex:none;padding:.45rem 1rem;border:1px solid var(--azul);border-radius:6px;color:var(--azul);background:#fff;text-decoration:none;white-space:nowrap}a.btn-ir:hover{background:#eef5fd}
ul.lista+h2{margin-top:1.4rem}ul.em-ordem{list-style:none;margin:0 0 1rem;padding:0;line-height:1.9;color:#14532d}
.fila form{margin-left:auto}button.sec{background:#fff;color:var(--azul)}button.sec:hover{background:#eef5fd}
ul.falhas{margin:0 0 .75rem;padding:.6rem .9rem .6rem 2rem;background:#fff6e0;border:1px solid #f6d68b;border-radius:var(--raio);color:#7a4b00;font-size:.88rem}
section{background:#fff;border:1px solid var(--borda);border-radius:var(--raio);box-shadow:var(--sombra);padding:1rem 1.25rem;margin:0 0 1rem}
h1{font-size:1.15rem;font-weight:600;margin:0 0 .75rem}h2{font-size:1rem;font-weight:600;margin:0 0 .5rem;color:var(--muted)}
ul.lista{list-style:none;margin:0;padding:0}
ul.lista li{display:flex;align-items:center;justify-content:space-between;gap:1rem;padding:.7rem 0;border-top:1px solid var(--borda)}
ul.lista li:first-child{border-top:0}
ul.lista li div{display:flex;flex-direction:column;min-width:0}
.ver{color:var(--muted);font-size:.85rem}.ver b{color:var(--texto)}
form{margin:0}
button{font:inherit;font-size:.9rem;padding:.45rem 1.1rem;border-radius:6px;border:1px solid var(--azul);background:var(--azul);color:#fff;cursor:pointer;white-space:nowrap}
button:hover{background:var(--azul-2)}button:disabled{background:#c7d2df;border-color:#c7d2df;cursor:not-allowed}
.selo{font-size:.82rem;font-weight:600;padding:.15rem .6rem;border-radius:999px;white-space:nowrap;text-align:right;border:0}
.barra-topo .selo{font-size:.74rem;font-weight:400;border:1px solid var(--borda);background:#f7f8fb;color:var(--muted)}
.selo.sucesso{color:#14532d;background:#eaf7ee}.selo.andamento{color:#0b3f73;background:#eef5fd}.selo.atencao{color:#7a4b00;background:#fff6e0}
.selo.erro{color:#7f1d1d;background:#fbe9e9}.selo.neutro{color:var(--muted);background:#f1f3f5}
ul.motivos{margin:.25rem 0 0;padding-left:1.2rem}ul.motivos li{margin:.2rem 0}
.det{color:var(--muted);font-size:.8rem;margin-top:.15rem;overflow-wrap:anywhere;white-space:normal}
a.btn{display:inline-block;padding:.45rem 1.1rem;border:1px solid var(--azul);border-radius:6px;color:var(--azul);text-decoration:none;font-size:.9rem;background:#fff;white-space:nowrap}
a.btn:hover{background:#eef5fd}
section.confirma{border-color:#9cc3ec;background:#f7fbff}.confirma p{margin:.25rem 0 1rem}
.botoes{display:flex;align-items:center;gap:1rem}a.sec{color:var(--muted)}
.aviso.agendado{background:#eef5fd;border-color:#c3dbf5;color:#0b3f73}
form.horas fieldset{border:0;margin:0 0 1rem;padding:0;display:flex;flex-direction:column;gap:.35rem}
form.horas legend{font-weight:600;margin-bottom:.35rem}
form.horas label{display:flex;align-items:center;gap:.55rem;padding:.55rem .75rem;border:1px solid var(--borda);border-radius:6px;cursor:pointer;background:#fff}
form.horas label:has(input:checked){border-color:var(--azul);background:#eef5fd}
.vazio,.nota{color:var(--muted);margin:.25rem 0 0}.nota{font-size:.85rem;margin-top:.75rem}
.aviso{padding:.75rem .9rem;border-radius:var(--raio);margin:0 0 1rem;border:1px solid transparent}
.aviso.sucesso{background:#eaf7ee;border-color:#bfe5c9;color:#14532d}.aviso.atencao{background:#fff6e0;border-color:#f6d68b;color:#7a4b00}.aviso.neutro{background:#f3f5f8;border-color:var(--borda)}
.aviso.erro{background:#fbe9e9;border-color:#ecb3b3;color:#7f1d1d}.aviso.andamento{background:#eef5fd;border-color:#c3dbf5;color:#0b3f73;display:flex;align-items:center;gap:.6rem}
.gira{width:14px;height:14px;border:2px solid #9cc3ec;border-top-color:var(--azul);border-radius:50%;animation:g 1s linear infinite;flex:none}
@keyframes g{to{transform:rotate(360deg)}}
.loja-filtro{display:flex;flex-direction:column;gap:.6rem;margin:0 0 1rem}
nav.cats{display:flex;flex-wrap:wrap;gap:.4rem}
nav.cats a{display:inline-flex;align-items:center;gap:.4rem;padding:.3rem .8rem;border:1px solid var(--borda);border-radius:999px;background:#fff;color:var(--texto);text-decoration:none;font-size:.88rem}
nav.cats a:hover{background:#f1f3f7}nav.cats a.ativa{background:var(--azul);border-color:var(--azul);color:#fff}
nav.cats .n{font-size:.75rem;color:var(--muted)}nav.cats a.ativa .n{color:#dbe9fb}
form.busca-loja{display:flex;align-items:center;gap:.5rem}
section.sugerir form{display:flex;flex-direction:column;gap:.35rem;margin-top:.75rem;max-width:36rem}
section.sugerir label{font-weight:600;font-size:.9rem;margin-top:.35rem}section.sugerir .opc{font-weight:400;color:var(--muted)}section.sugerir .perg label,section.sugerir .perg input{display:block;width:100%}section.sugerir .perg label{margin:.35rem 0}
section.sugerir input,section.sugerir textarea{font:inherit;font-size:.9rem;padding:.45rem .7rem;border:1px solid var(--borda);border-radius:6px;min-width:0}
section.sugerir select{font:inherit;font-size:.9rem;padding:.45rem .7rem;border:1px solid var(--borda);border-radius:6px;background:#fff;color:inherit;max-width:100%}.help-aviso,.aviso-ti{white-space:pre-line}.aviso.aviso-ti,.aviso.sem-ti{display:block}.lista li form{margin-top:.5rem}section.sugerir textarea{resize:vertical}section.sugerir button{align-self:flex-start;margin-top:.5rem}
.resposta{font-size:.85rem;margin-top:.25rem;overflow-wrap:anywhere;white-space:pre-line}.det{white-space:pre-line}
pre.copiar{font:inherit;font-size:.9rem;white-space:pre-wrap;overflow-wrap:anywhere;user-select:all;-webkit-user-select:all;margin:.4rem 0 0;padding:.7rem .9rem;border:1px solid var(--borda);border-radius:6px;background:#f7f8fb;cursor:copy}
.lista li.ajuda{align-items:flex-start}.lista li.ajuda>div{flex:1 1 auto;min-width:0}
.lista .conversa{list-style:none;margin:.6rem 0;padding:0}.lista .conversa li{display:block;padding:.45rem .75rem;margin:0 0 .4rem;border:0;border-left:3px solid var(--borda);background:#f7f8fa;border-radius:4px;font-size:.88rem;overflow-wrap:anywhere;white-space:pre-line}.lista .conversa li.ti{border-left-color:var(--azul)}.lista .conversa small{display:block;margin:0 0 .15rem;font-size:.78rem}
.espaco,.fatias meter{width:100%;height:.8rem}.fatias meter::-webkit-meter-optimum-value{background:var(--azul)}.fatias meter::-moz-meter-bar{background:var(--azul)}.fatias{list-style:none;margin:.5rem 0 0;padding:0}.fatias li{display:grid;grid-template-columns:minmax(6rem,11rem) 1fr 4.5rem;gap:.8rem;align-items:center;padding:.3rem 0;overflow-wrap:anywhere}.fatias b{text-align:right;font-variant-numeric:tabular-nums}
.nota+.busca-loja{margin:.7rem 0 1rem}.guias{list-style:none;margin:.6rem 0 0;padding:0}.guias>li{padding:.7rem 0;border-top:1px solid var(--borda)}.guias summary{cursor:pointer;font-weight:600}.guias .passos{white-space:pre-line;overflow-wrap:anywhere;margin:.6rem 0;line-height:1.6}.guias form{display:flex;flex-wrap:wrap;gap:.5rem;align-items:center}
.talvez{margin:.6rem 0;padding:.5rem .8rem;border-left:3px solid var(--azul);background:#f7f8fa;border-radius:4px;font-size:.9rem}
.responder .nota{margin:0 0 .5rem}.foto-pronta img{display:block;max-width:100%;height:auto;border:1px solid var(--borda);border-radius:6px;margin:.6rem 0}.foto-acoes{display:flex;flex-wrap:wrap;gap:.5rem}.responder input[type=file]{display:block;margin:.4rem 0;max-width:100%}
.responder{margin:.5rem 0}.responder summary{cursor:pointer;font-weight:600;font-size:.9rem}.responder form{margin:.4rem 0 0}.responder textarea{display:block;width:100%;max-width:36rem;margin:0 0 .5rem;padding:.5rem .7rem;border:1px solid var(--borda);border-radius:6px;font:inherit}
.avaliar{margin-top:1rem}.avaliar p{margin:.5rem 0}.avaliar input[type=text]{font:inherit;font-size:.9rem;padding:.45rem .7rem;border:1px solid var(--borda);border-radius:6px;width:100%;max-width:26rem;box-sizing:border-box}
form.busca-loja input[type=search]{flex:1;font:inherit;font-size:.9rem;padding:.45rem .7rem;border:1px solid var(--borda);border-radius:6px;min-width:0}
@media (max-width:600px){form.busca-loja{flex-wrap:wrap}form.busca-loja input[type=search]{flex:1 1 100%}}
`

// windowsCount: as atualizações do Windows que contam no número do menu.
func windowsCount(w *winView) int {
	if w == nil || w.JobID > 0 || w.Problem != "" {
		return 0
	}
	return len(w.Updates)
}

// osCount: as do sistema contam como uma só, sejam quantos pacotes forem.
func osCount(v *osView) int {
	if v == nil || v.Total == 0 || v.JobID > 0 || v.Problem != "" {
		return 0
	}
	return 1
}
