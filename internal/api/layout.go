package api

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/tasantiago/patchd/internal/campaign"
	"github.com/tasantiago/patchd/internal/helpdesk"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/ui"
)

// Layout do painel (Aula 19.1): o padrão das aplicações do tribunal. Barra lateral fixa com o
// logotipo e os grupos do menu. A barra superior reúne a busca, a trilha, a ajuda e a conta.
// Sem JavaScript (a CSP proíbe): o recolher é um checkbox com <label>, o menu
// da conta é um <details>. Os contadores do menu e o logotipo ficam num cache curto, para cada
// página não custar três consultas a mais.

var (
	icPlanilha   = ui.Icon(`<rect x="4" y="3" width="16" height="18" rx="2"/><path d="M4 9h16M4 15h16M10 9v12"/>`)
	icServidores = ui.Icon(`<rect x="3" y="4" width="18" height="6" rx="2"/><rect x="3" y="14" width="18" height="6" rx="2"/><path d="M7 7h1M7 17h1"/>`)
	icGuia       = ui.Icon(`<path d="M12 6C9 4 6 4 2 4.5v14C6 18 9 18 12 20c3-2 6-2 10-1.5v-14C18 4 15 4 12 6zm0 0v14"/>`)
	icFecharMenu = ui.Icon(`<path d="m6 6 12 12M6 18 18 6"/>`)
)

const (
	chromeTTL = 20 * time.Second // contadores do menu
	logoTTL   = time.Minute      // logotipo (outro servidor no mesmo banco vê a troca em até 1 min)
	logoName  = "logo"
)

// navCounts: os números ao lado dos itens do menu. Zero não aparece.
type navCounts struct {
	Requests int // pedidos do autoatendimento esperando a TI (Aula 18.3) e sugestões de programa sem resposta
	Paused   int // campanhas pausadas
	Sources  int // máquinas com a fonte de busca falhando (Aula 16.2), sem o catálogo offline
	Alerts   int // alertas de desempenho abertos e não reconhecidos (docs/monitoramento.md)
	// ThirdParty: programas de terceiros com versão nova para baixar ou com a guardada mais
	// nova aguardando aprovação (tpbatch.go).
	ThirdParty int
	Help       int        // pedidos de ajuda que ninguém assumiu (helpdesk.go)
	Down       systemsOut // sistemas da instituição fora do ar agora (systems.go)
	Macs       int        // quantos Macs há: sem nenhum, a página deles não aparece no menu (macs.go)
	Linux      int        // idem, os computadores com Linux (linuxfleet.go)
}

// Updates: o número ao lado de Atualizações, um só. Eram dois, lado a lado, e ninguém sabia qual era qual: o texto separa.
func (n navCounts) Updates() int { return n.Sources + n.ThirdParty }

func (n navCounts) UpdatesText() string {
	var out []string
	if n.Sources > 0 {
		out = append(out, counted(n.Sources, "máquina com a fonte de busca falhando", "máquinas com a fonte de busca falhando"))
	}
	if n.ThirdParty > 0 {
		out = append(out, counted(n.ThirdParty, "programa com versão nova para baixar ou aguardando aprovação", "programas com versão nova para baixar ou aguardando aprovação"))
	}
	return strings.Join(out, "; ")
}

// chromeCache guarda os contadores, a versão publicada do agente e o logotipo.
type chromeCache struct {
	mu      sync.Mutex
	at      time.Time
	counts  navCounts
	agent   string
	logoMu  sync.Mutex
	logoAt  time.Time
	logo    *store.PanelAsset // nil: sem logotipo
	logoErr bool              // a última leitura falhou (o log já disse)
}

// chromeFor devolve os contadores e a versão do agente, refazendo a conta depois de chromeTTL.
// Falha numa consulta mantém o número anterior: o menu não é lugar de erro.
func (a *api) chromeFor(ctx context.Context) (navCounts, string) {
	c := &a.chrome
	c.mu.Lock()
	defer c.mu.Unlock()
	if now := a.now(); c.at.IsZero() || now.Sub(c.at) >= chromeTTL || now.Before(c.at) {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
		defer cancel()
		if err := a.countNav(ctx, &c.counts); err != nil {
			a.logger.Debug("menu: contadores não atualizados", "error", err)
		}
		c.agent, _ = a.publishedVersion()
		c.at = now
	}
	return c.counts, c.agent
}

// chromeStale faz a próxima página refazer os contadores (depois de aprovar um pedido, por
// exemplo, o número tem que baixar na volta).
func (a *api) chromeStale() {
	a.chrome.mu.Lock()
	a.chrome.at = time.Time{}
	a.chrome.mu.Unlock()
}

// staleAfter: a ação muda um contador do menu (pedido decidido, campanha retomada).
func (a *api) staleAfter(next func(http.ResponseWriter, *http.Request, panel.Session)) func(http.ResponseWriter, *http.Request, panel.Session) {
	return func(w http.ResponseWriter, r *http.Request, s panel.Session) {
		next(w, r, s)
		a.chromeStale()
	}
}

func (a *api) countNav(ctx context.Context, n *navCounts) error {
	var errs []error
	if l, err := a.store.SelfServiceRequests(ctx, store.RequestFilter{Waiting: true, Limit: 500}); err == nil {
		n.Requests = len(l)
	} else {
		errs = append(errs, err)
	}
	if l, err := a.store.SelfServiceSuggestions(ctx, store.SuggestionFilter{Open: true, Limit: 500}); err == nil {
		for _, s := range l {
			if s.State == protocol.SuggestionNew { // a sugestão que ninguém da TI respondeu conta junto
				n.Requests++
			}
		}
	} else {
		errs = append(errs, err)
	}
	if l, err := a.store.HelpTickets(ctx, store.HelpFilter{Open: true, Limit: 500}); err == nil {
		n.Help = 0
		for _, t := range l {
			if t.State == protocol.HelpNew || helpdesk.Due(t, a.now()) {
				n.Help++
			}
		}
	} else {
		errs = append(errs, err)
	}
	if l, err := a.store.Campaigns(ctx, 200); err == nil {
		n.Paused = 0
		for _, c := range l {
			if c.State == campaign.StatePaused {
				n.Paused++
			}
		}
	} else {
		errs = append(errs, err)
	}
	if l, err := a.store.SourceFailures(ctx, ""); err == nil {
		seen := map[string]bool{}
		for _, f := range l {
			if !auxSource(f.Source) {
				seen[f.MachineID] = true
			}
		}
		n.Sources = len(seen)
	} else {
		errs = append(errs, err)
	}
	if l, err := a.systemsDown(ctx); err == nil {
		n.Down = l
	} else {
		errs = append(errs, err)
	}
	if _, unacked, err := a.store.PerfAlertCounts(ctx); err == nil {
		n.Alerts = unacked
	} else {
		errs = append(errs, err)
	}
	if _, unacked, err := a.store.AntivirusCounts(ctx); err == nil {
		n.Alerts += unacked
	} else {
		errs = append(errs, err)
	}
	if k, err := a.store.MacCount(ctx); err == nil {
		n.Macs = k
	} else {
		errs = append(errs, err)
	}
	if k, err := a.store.LinuxCount(ctx); err == nil {
		n.Linux = k
	} else {
		errs = append(errs, err)
	}
	if inst, err := a.tpInstallers(ctx); err == nil {
		n.ThirdParty = 0
		for _, in := range inst {
			if in.Download || in.State == tpInstWaiting {
				n.ThirdParty++
			}
		}
	} else {
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

// panelLogo devolve o logotipo (nil: nenhum), do cache.
func (a *api) panelLogo(ctx context.Context) *store.PanelAsset {
	c := &a.chrome
	c.logoMu.Lock()
	defer c.logoMu.Unlock()
	if now := a.now(); c.logoAt.IsZero() || now.Sub(c.logoAt) >= logoTTL || now.Before(c.logoAt) {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
		defer cancel()
		l, ok, err := a.store.PanelAsset(ctx, logoName)
		switch {
		case err != nil:
			if !c.logoErr {
				a.logger.Warn("painel: não deu para ler o logotipo; fica o anterior", "error", err)
			}
			c.logoErr = true
		case ok:
			c.logo, c.logoErr = &l, false
		default:
			c.logo, c.logoErr = nil, false
		}
		c.logoAt = now
	}
	return c.logo
}

// logoURL: o endereço do logotipo com a versão (o navegador guarda e só pede de novo quando
// o arquivo muda); "" sem logotipo.
func (a *api) logoURL(ctx context.Context) string {
	if l := a.panelLogo(ctx); l != nil {
		return "/painel/logo?v=" + l.SHA256[:16]
	}
	return ""
}

// logoChanged esquece o logotipo do cache: a próxima página lê de novo do banco.
func (a *api) logoChanged() {
	a.chrome.logoMu.Lock()
	a.chrome.logoAt = time.Time{}
	a.chrome.logoMu.Unlock()
}

// logoFile: GET /painel/logo. Sem sessão: a tela de login também mostra. Só os bytes que o
// admin enviou e que passaram pela conferência, com o tipo conferido.
func (a *api) logoFile(w http.ResponseWriter, r *http.Request) {
	l := a.panelLogo(r.Context())
	h := w.Header()
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Content-Security-Policy", defaultCSP+"; sandbox")
	if l == nil {
		h.Set("Cache-Control", "no-store")
		http.NotFound(w, r)
		return
	}
	etag := `"` + l.SHA256[:32] + `"`
	h.Set("ETag", etag)
	if v := r.URL.Query().Get("v"); v != "" && strings.HasPrefix(l.SHA256, v) && len(v) >= 16 {
		h.Set("Cache-Control", "public, max-age=31536000, immutable")
	} else {
		h.Set("Cache-Control", "no-cache")
	}
	if r.Header.Get("If-None-Match") == etag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	h.Set("Content-Type", l.ContentType)
	h.Set("Content-Length", fmt.Sprint(len(l.Data)))
	_, _ = w.Write(l.Data)
}

// logoMaxBody: o arquivo e a moldura do multipart.
const logoMaxBody = store.MaxPanelAsset + 16<<10

// logoAction: POST /painel/configuracao/aparencia/logo, só admin. op=enviar (com o arquivo)
// ou op=remover.
func (a *api) logoAction(w http.ResponseWriter, r *http.Request, s panel.Session) {
	back := func(q string) { http.Redirect(w, r, "/painel/configuracao?"+q, http.StatusSeeOther) }
	r.Body = http.MaxBytesReader(w, r.Body, logoMaxBody)
	if err := parseUpload(r, logoMaxBody); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			back("erro=logo&motivo=" + url.QueryEscape(fmt.Sprintf("o arquivo passa de %d KB", store.MaxPanelAsset/1024)))
			return
		}
		back("erro=logo&motivo=" + url.QueryEscape("formulário inválido"))
		return
	}
	defer func() { _ = r.MultipartForm.RemoveAll() }()
	if r.FormValue("op") == "remover" {
		ok, err := a.store.DeletePanelAsset(r.Context(), logoName)
		if err != nil {
			a.internalError(w, r, "remover o logotipo", err)
			return
		}
		a.logoChanged()
		if ok {
			a.audit(r, s, "aparencia.logo_remover", "logotipo", "")
			a.logger.Info("logotipo do painel removido", "username", s.Username, "request_id", RequestID(r.Context()))
		}
		back("logo=removido")
		return
	}
	f, _, err := r.FormFile("arquivo")
	if err != nil {
		back("erro=logo&motivo=" + url.QueryEscape("escolha um arquivo"))
		return
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, store.MaxPanelAsset+1))
	if err != nil {
		back("erro=logo&motivo=" + url.QueryEscape("não deu para ler o arquivo"))
		return
	}
	ct, width, height, err := ui.CheckLogo(data)
	if err != nil {
		back("erro=logo&motivo=" + url.QueryEscape(err.Error()))
		return
	}
	if err := a.store.SetPanelAsset(r.Context(), store.PanelAsset{Name: logoName, ContentType: ct, Data: data, UpdatedBy: s.Username}); err != nil {
		a.internalError(w, r, "gravar o logotipo", err)
		return
	}
	a.logoChanged()
	detail := fmt.Sprintf("%s · %d KB · %dx%d", strings.TrimPrefix(ct, "image/"), (len(data)+1023)/1024, width, height)
	a.audit(r, s, "aparencia.logo", "logotipo", detail)
	a.logger.Info("logotipo do painel trocado", "username", s.Username, "detail", detail, "request_id", RequestID(r.Context()))
	back("logo=gravado")
}

// logoView: o cartão Aparência da aba Sistema.
type logoView struct {
	URL       string // vazio: sem logotipo
	Type      string
	KB        int
	UpdatedAt string
	UpdatedBy string
	MaxKB     int
	MaxSide   int
}

func (a *api) logoCard(ctx context.Context) (*logoView, error) {
	v := &logoView{MaxKB: store.MaxPanelAsset / 1024, MaxSide: ui.MaxLogoSide}
	l, ok, err := a.store.PanelAsset(ctx, logoName)
	if err != nil || !ok {
		return v, err
	}
	v.URL = "/painel/logo?v=" + l.SHA256[:16]
	v.Type = strings.ToUpper(strings.TrimPrefix(l.ContentType, "image/"))
	v.KB = (len(l.Data) + 1023) / 1024
	v.UpdatedAt = a.stamp(l.UpdatedAt)
	v.UpdatedBy = l.UpdatedBy
	return v, nil
}

// logoFlash: o resultado do envio, na volta para a aba Sistema.
func logoFlash(q url.Values, v *pageBase) {
	switch {
	case q.Get("logo") == "gravado":
		v.Flash = "Logotipo gravado. Ele aparece no menu lateral e na tela de login (em até 1 minuto em outro servidor no mesmo banco)."
	case q.Get("logo") == "removido":
		v.Flash = "Logotipo removido: o painel volta ao ícone padrão."
	case q.Get("erro") == "logo":
		v.Error = "O logotipo não foi gravado: " + shortError(q.Get("motivo"), 160) + "."
	}
}

// Section: o grupo do menu da página, para a trilha da barra superior. As de "Visão geral" não têm grupo a mostrar: o nome delas basta.
func (b pageBase) Section() string {
	switch b.Nav {
	case "patch":
		return "Atualizações"
	case "frota", "inventario", "servidores", "excecoes", "aposentadas", "lentidao", "visita", "renovacao", "bios", "macs", "linux":
		return "Computadores"
	case "shield", "visionone", "seguranca", "desaparecidos", "pen-drives":
		return "Proteção"
	case "pessoas", "atendimento", "comunicacao", "autoatendimento", "erros":
		return "Atendimento"
	case "scripts":
		return "Ferramentas avançadas"
	case "campanhas", "jobs", "aneis", "padronizacao", "provisionamento", "apple":
		if b.Sub == "perguntas" {
			return "Ferramentas avançadas"
		}
		return "Gerenciar"
	case "configuracao":
		return "Administração"
	}
	return ""
}

// crumb: um degrau da trilha que leva de volta à lista de onde a página saiu.
type crumb struct{ Label, Href string }

// navHome: a página de entrada de cada item do menu, com os títulos que ela usa. Quem
// tem outro título é uma tela de dentro (uma máquina, uma campanha, uma conferência) e
// ganha na trilha o link de volta.
var navHome = map[string]struct {
	crumb
	roots []string
}{
	"frota":           {crumb{"Situação do parque", "/painel/parque"}, nil},
	"inventario":      {crumb{"Inventário", "/painel/inventario"}, []string{"Equipamentos"}},
	"aposentadas":     {crumb{"Aposentadas", "/painel/aposentadas"}, []string{"Máquinas aposentadas"}},
	"visita":          {crumb{"Visita ao prédio", "/painel/visita"}, nil},
	"resumo":          {crumb{"Resumo e planilhas", "/painel/resumo"}, nil},
	"mes":             {crumb{"Relatório do mês", "/painel/mes"}, nil},
	"renovacao":       {crumb{"Renovação", "/painel/renovacao"}, nil},
	"servidores":      {crumb{"Servidores e VMs", "/painel/servidores"}, nil},
	"excecoes":        {crumb{"Exceções", "/painel/excecoes"}, nil},
	"bios":            {crumb{"Controle da BIOS", "/painel/bios"}, nil},
	"macs":            {crumb{"Macs", "/painel/macs"}, nil},
	"linux":           {crumb{"Linux", "/painel/linux"}, nil},
	"pessoas":         {crumb{"Pessoas", "/painel/pessoas"}, []string{"Quem está ligando?"}},
	"atendimento":     {crumb{"Pedidos de ajuda", "/painel/atendimento"}, nil},
	"comunicacao":     {crumb{"Avisos e guias", "/painel/avisos"}, []string{"Avisos para quem usa os computadores"}},
	"lentidao":        {crumb{"Lentidão e quedas", "/painel/lentidao"}, nil},
	"alertas":         {crumb{"Alertas", "/painel/alertas"}, nil},
	"shield":          {crumb{"Shield", "/painel/shield"}, nil},
	"pen-drives":      {crumb{"Pen drives", "/painel/seguranca/pen-drives"}, []string{"Pen drives"}},
	"desaparecidos":   {crumb{"Desaparecidos", "/painel/desaparecidos"}, []string{"Computadores desaparecidos"}},
	"patch":           {crumb{"Atualizações", "/painel/patch?aba=geral"}, []string{"Patch", "Patch · Terceiros"}},
	"campanhas":       {crumb{"Campanhas", "/painel/campanhas"}, []string{"Perguntas ao parque"}},
	"jobs":            {crumb{"Execuções", "/painel/jobs"}, nil},
	"aneis":           {crumb{"Prédios e horários", "/painel/implantacao"}, []string{"Prédios e horários"}},
	"autoatendimento": {crumb{"Pedidos de software", "/painel/autoatendimento"}, []string{"Autoatendimento"}},
	"provisionamento": {crumb{"Provisionamento", "/painel/provisionamento"}, nil},
	"padronizacao":    {crumb{"Padronização", "/painel/padronizacao"}, nil},
	"scripts":         {crumb{"Pacotes de scripts", "/painel/scripts"}, nil},
	"descoberta":      {crumb{"Descoberta", "/painel/descoberta"}, []string{"Descoberta de rede"}},
	"configuracao":    {crumb{"Configuração", "/painel/configuracao"}, nil},
	"erros":           {crumb{"Códigos de erro", "/painel/erros"}, []string{"O que quer dizer este erro?"}},
}

// Parent: o degrau de volta, nas telas de dentro. Vazio na página de entrada do menu.
func (b pageBase) Parent() *crumb {
	// As perguntas ao parque moram nas Ferramentas avançadas: a volta é para a lista de perguntas.
	if b.Nav == "campanhas" && b.Sub == "perguntas" {
		if b.Title == "Perguntas ao parque" {
			return nil
		}
		return &crumb{Label: "Perguntas ao parque", Href: "/painel/perguntas"}
	}
	h, ok := navHome[b.Nav]
	if !ok || b.Title == h.Label || slices.Contains(h.roots, b.Title) {
		return nil
	}
	// O grupo "Patch" já é o degrau: repetir daria "Patch › Patch › Item".
	if h.Label == b.Section() {
		return nil
	}
	return &h.crumb
}

// Leaf: o nome da página na trilha. As três telas do Patch têm o mesmo título e se
// distinguem pela aba, como no menu.
func (b pageBase) Leaf() string {
	if b.Nav == "patch" && (b.Title == "Patch" || b.Title == "Patch · Terceiros") {
		switch b.Sub {
		case "geral":
			return "Visão geral"
		case "terceiros":
			return "Programas de terceiros"
		}
		return "Sistema operacional"
	}
	return b.Title
}

// Initials: as iniciais do nome, no lugar da foto (o painel não guarda foto).
func (b pageBase) Initials() string {
	var out []rune
	words := strings.FieldsFunc(b.Session.Greeting(), func(r rune) bool { return unicode.IsSpace(r) || r == '.' || r == '_' || r == '-' })
	for i, w := range words {
		if i != 0 && i != len(words)-1 {
			continue
		}
		if r := []rune(w); len(r) > 0 && unicode.IsLetter(r[0]) {
			out = append(out, unicode.ToUpper(r[0]))
		}
	}
	if len(out) == 0 {
		return "?"
	}
	return string(out)
}

// RoleLabel: o perfil como a tela fala.
func (b pageBase) RoleLabel() string {
	switch b.Session.Role {
	case panel.RoleAdmin:
		return "Administrador"
	case panel.RoleSupport:
		return "Atendimento"
	}
	return "Leitura"
}

// kpiColor: a cor do número de um indicador. Zero não é problema nem conquista: sai neutro,
// para a cor chamar a atenção só onde há o que ver.
func kpiColor(class string, n any) string {
	switch v := n.(type) {
	case int:
		if v == 0 {
			return "v-zero"
		}
	case int64:
		if v == 0 {
			return "v-zero"
		}
	case string:
		if v == "0" {
			return "v-zero"
		}
	}
	return class
}

// MoreUsers: quantos usuários conectados além do primeiro, para o cabeçalho da máquina.
func (v machineView) MoreUsers() int { return max(len(v.Host.Users)-1, 0) }
