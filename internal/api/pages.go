package api

import (
	"context"
	"errors"
	"fmt"
	"html/template"
	"net/http"
	"net/url"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/tasantiago/patchd/internal/compliance"
	ab "github.com/tasantiago/patchd/internal/integrations/applebusiness"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/texto"
	"github.com/tasantiago/patchd/internal/ui"
)

// As telas do painel (Aula 7.6): a frota, o detalhe de uma máquina e as aposentadas.
// Tudo é montado no servidor com html/template, que escapa cada valor conforme o lugar
// (texto, atributo, URL): nenhum nome de máquina ou motivo vira HTML. Sem JavaScript.

const (
	maxItemsShown   = 300 // pendências mostradas no detalhe (a API devolve todas)
	maxReasonLength = 200
	minReasonLength = 3
)

// pageBase é o que toda página tem: a sessão e o menu.
type pageBase struct {
	AppleOn     bool
	VisionOneOn bool
	Brand       string // nome no topo (Aula 11.3)
	Title       string
	Session     panel.Session
	Admin       bool
	// TelegramMine: a conta pode usar o robô do Telegram, e o robô está ligado.
	TelegramMine bool
	Support      bool   // pode atender: o admin e o atendimento (docs/perfis.md)
	Tickets      bool   // os pedidos de ajuda do patchd estão ligados (docs/itsm.md)
	Nav          string // o item do menu: frota, inventario, patch, campanhas, jobs, aneis, autoatendimento...
	Sub          string // Aula 19.1: o subitem (geral, so, terceiros em Patch; auditoria em Configuração)
	Flash        string // mensagem de sucesso (de uma lista fixa)
	Error        string // mensagem de erro (de uma lista fixa)
	// Aula 19.1: o resto do layout.
	Logo          string    // endereço do logotipo; vazio: o ícone padrão
	Badges        navCounts // os números do menu
	ServerVersion string
	AgentVersion  string // a versão publicada do agente
	ParamsOn      bool   // Aula 19.2: a aba Parâmetros existe (servidor com o serviço de parâmetros)
	Refresh       int    // Aula 23.3: recarrega a página a cada N segundos (sem JavaScript); 0: não
	// CheckinWait: quanto um job pode esperar o check-in ("cerca de 15 min"), pelo intervalo de
	// Configuração › Parâmetros › Agentes.
	CheckinWait string
	// Evaluating: o aviso de que parte do parque ainda está em avaliação (evaluatingNotice).
	Evaluating string
}

func (a *api) base(r *http.Request, title, nav string) pageBase {
	s, _ := SessionFrom(r.Context())
	return a.baseFor(r.Context(), s, title, nav)
}

// baseFor: a base de uma página, para quem já tem a sessão na mão.
func (a *api) baseFor(ctx context.Context, s panel.Session, title, nav string) pageBase {
	a.syncPlaceAcronyms() // os nomes de prédio e sala com as siglas do parâmetro
	b := pageBase{Brand: a.brandName(), Title: title, Session: s, Admin: s.Role == panel.RoleAdmin, Support: s.Role == panel.RoleAdmin || s.Role == panel.RoleSupport, Nav: nav,
		ServerVersion: a.serverVersion, Logo: a.logoURL(ctx), ParamsOn: a.params != nil, CheckinWait: a.checkinWait(), Tickets: a.helpOn()}
	if b.Nav == "atendimento" && !b.Tickets {
		b.Nav = "comunicacao" // sem os pedidos, sobram os avisos, os guias e as impressoras
	}
	b.AppleOn = a.apple != nil
	b.TelegramMine = a.telegramOn() && a.tgMayUse(s.Role)
	b.VisionOneOn = a.visionOne != nil
	if b.ServerVersion == "" && a.system != nil {
		b.ServerVersion = a.system.Version
	}
	b.Badges, b.AgentVersion = a.chromeFor(ctx)
	return b
}

func (a *api) render(w http.ResponseWriter, r *http.Request, status int, name string, data any) {
	a.renderWith(w, r, status, name, data, func(http.Header) {})
}

// renderWith: change muda os cabeçalhos de sempre, para a página que os quer diferentes.
func (a *api) renderWith(w http.ResponseWriter, r *http.Request, status int, name string, data any, change func(http.Header)) {
	pageHeaders(w)
	change(w.Header())
	w.WriteHeader(status)
	if err := pages.ExecuteTemplate(w, name, data); err != nil {
		a.logger.Error("falha ao montar a página", "page", name, "error", err, "request_id", RequestID(r.Context()))
	}
}

// ago escreve há quanto tempo, como na linha de comando.
func ago(d time.Duration) string {
	switch {
	case d < time.Minute:
		return "agora"
	case d < time.Hour:
		return fmt.Sprintf("há %d min", int(d.Minutes()))
	case d < 48*time.Hour:
		return fmt.Sprintf("há %d h", int(d.Hours()))
	}
	return fmt.Sprintf("há %d dias", int(d.Hours()/24))
}

func short(id string) string {
	if len(id) > 8 {
		return id[:8]
	}
	return id
}

func dash(s string) string {
	if s == "" {
		return "—"
	}
	return s
}

// --- Frota -------------------------------------------------------------------------

type countView struct {
	State, Label, Color string
	N                   int
	Active              bool
}

type fleetRow struct {
	ID, Short, Name, OS, State, Label, Pending, Seen string
	Exploited                                        int
	Reasons                                          []string
}

type fleetView struct {
	pageBase
	Unavailable string // sem estado de compliance (memória) ou avaliação com erro
	Counts      []countView
	Filter      string
	Total       int
	Rows        []fleetRow
	EvaluatedAt string
	FilterLabel string
	Exploited   int    // máquinas com alguma pendência explorada (Aula 11.3)
	HTTP        int    // máquinas cujo último check-in veio sem TLS
	Q           string // a busca da lista: nome, começo do ID ou sistema
	Shown       int    // linhas na tela, depois do estado e da busca
	Query       string // o filtro como parâmetros, para o CSV e os links
	Clear       string // a lista sem a busca (mantém o estado)
	Range       string // "101–200 de 4000", quando a lista passa de uma página
	Prev, Next  string
}

// fleetPerPage: máquinas por página do Parque. A lista inteira de um parque de 4.000 máquinas
// eram 1,8 MB de HTML e uma tabela que o navegador demorava a desenhar; o filtro e a busca
// rápida acham a máquina, e o CSV continua trazendo todas.
const fleetPerPage = 100

// fleetMatch: se a máquina casa com a busca do Parque (nome, começo do ID, sistema).
func fleetMatch(m protocol.ComplianceStatus, needle string) bool {
	return needle == "" || strings.Contains(strings.ToLower(m.Hostname), needle) ||
		strings.HasPrefix(strings.ToLower(m.MachineID), needle) || strings.Contains(strings.ToLower(m.OS), needle)
}

// fleetNeedle: a busca do Parque como veio na URL, aparada e em minúsculas.
func fleetNeedle(q url.Values) (shown, needle string) {
	shown = texto.Clip(strings.TrimSpace(q.Get("q")), maxSearchLen)
	return shown, strings.ToLower(shown)
}

// stateColor: a cor do número no cartão de cada estado.
func stateColor(s compliance.State) string {
	switch s {
	case compliance.StateMissing:
		return "v-vermelho"
	case compliance.StateReboot, compliance.StateStale:
		return "v-laranja"
	case compliance.StateOK:
		return "v-verde"
	}
	return ""
}

// fleetPage lista a frota com o estado de cada máquina; ?estado= filtra.
func (a *api) fleetPage(w http.ResponseWriter, r *http.Request) {
	v := fleetView{pageBase: a.base(r, "Situação do parque", "frota")}
	filter := compliance.State(r.URL.Query().Get("estado"))
	if filter.Rank() < len(compliance.States) {
		v.Filter = string(filter)
	}
	var needle string
	v.Q, needle = fleetNeedle(r.URL.Query())
	params := url.Values{}
	if v.Filter != "" {
		params.Set("estado", v.Filter)
	}
	v.Clear = "/painel/parque"
	if len(params) > 0 {
		v.Clear += "?" + params.Encode()
	}
	if v.Q != "" {
		params.Set("q", v.Q)
	}
	if len(params) > 0 {
		v.Query = "?" + params.Encode()
	}
	if a.compliance == nil {
		v.Unavailable = "O estado de compliance exige o PostgreSQL com o catálogo."
		a.render(w, r, http.StatusOK, "frota", v)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), complianceTimeout)
	defer cancel()
	fleet, err := a.compliance.Fleet(ctx)
	if a.canceled(r, err) {
		return
	}
	if err != nil {
		a.logger.Error("falha interna", "op", "avaliar o parque", "error", err, "request_id", RequestID(r.Context()))
		v.Unavailable = "A avaliação do parque falhou; veja o log do servidor."
		a.render(w, r, http.StatusOK, "frota", v)
		return
	}
	evaluatingNotice(&v.pageBase, fleet)
	v.Total, v.EvaluatedAt = len(fleet.Machines), a.stamp(fleet.EvaluatedAt)
	// O canal de cada máquina: a avaliação não traz, a lista de máquinas traz.
	summaries, err := a.store.Machines(r.Context())
	if err != nil {
		a.internalError(w, r, "listar máquinas", err)
		return
	}
	for _, m := range summaries {
		if m.CheckinTLS != nil && !*m.CheckinTLS {
			v.HTTP++
		}
	}
	for _, m := range fleet.Machines {
		if m.Exploited > 0 {
			v.Exploited++
		}
	}
	for _, st := range compliance.States {
		v.Counts = append(v.Counts, countView{State: string(st), Label: st.Label(), Color: stateColor(st), N: fleet.Counts[string(st)], Active: v.Filter == string(st)})
		if v.Filter == string(st) {
			v.FilterLabel = st.Label()
		}
	}
	for _, m := range fleet.Machines {
		if v.Filter != "" && m.State != v.Filter || !fleetMatch(m, needle) {
			continue
		}
		pend := "—"
		if m.Pending > 0 {
			pend = fmt.Sprintf("%d %s", m.Pending, compliance.Unit(m.Pending, m.PendingUnit))
		}
		v.Rows = append(v.Rows, fleetRow{ID: m.MachineID, Short: short(m.MachineID), Name: dash(m.Hostname), OS: dash(m.OS),
			State: m.State, Label: compliance.State(m.State).Label(), Pending: pend, Exploited: m.Exploited,
			Seen: ago(fleet.EvaluatedAt.Sub(m.LastSeenAt)), Reasons: m.Reasons})
	}
	v.Shown = len(v.Rows)
	if page, pages := pageOf(r.URL.Query().Get("pagina"), len(v.Rows), fleetPerPage); pages > 1 {
		from, to := (page-1)*fleetPerPage, min(page*fleetPerPage, len(v.Rows))
		at := func(n int) string {
			p := url.Values{}
			if v.Filter != "" {
				p.Set("estado", v.Filter)
			}
			if v.Q != "" {
				p.Set("q", v.Q)
			}
			if n > 1 {
				p.Set("pagina", strconv.Itoa(n))
			}
			if len(p) == 0 {
				return "/painel/parque"
			}
			return "/painel/parque?" + p.Encode()
		}
		v.Range = fmt.Sprintf("%d–%d de %d", from+1, to, len(v.Rows))
		if page > 1 {
			v.Prev = at(page - 1)
		}
		if page < pages {
			v.Next = at(page + 1)
		}
		v.Rows = v.Rows[from:to]
	}
	a.render(w, r, http.StatusOK, "frota", v)
}

// --- Detalhe da máquina ------------------------------------------------------------

type linkView struct {
	ID, Short, Relation string
	Retired             bool
}

type machineView struct {
	Apple                     *ab.Device
	VisionOne                 *machineVisionOne // o que o Trend Vision One sabe da máquina (visionone.go)
	Screen                    *screenCard       // a Tela remota do patchd (screen.go)
	Talk                      *talkCard         // a conversa com quem está nele (talkpanel.go)
	Neighbors                 *neighborsCard    // os vizinhos na rede (neighbors.go)
	MergedRecords, MergedBIOS int
	pageBase
	D                                    protocol.ComplianceDetail
	Name, Label, Seen, Collected, Reboot string
	SeenAgo, ShortID                     string // o cabeçalho: "há 12 min" e o começo do ID
	Pending                              string
	Links                                []linkView
	Items                                []pendingRow // com a aprovação de cada uma (Aula 13.2)
	More                                 int
	MinReason, MaxReason                 int
	Jobs                                 jobTable
	JobsOn                               bool           // o servidor tem a chave: o admin pode pedir a busca
	WindowBuilding                       string         // o prédio da máquina (a janela é a dele)
	CanUpdate                            bool           // admin, chave de jobs e pendências do Linux aprovadas (Aulas 8.4 e 13.2)
	NeedApproval                         bool           // há pendências do Linux, mas nenhuma aprovada
	ThirdParty                           []tpMachineRow // programas de terceiros com problema (Aula 13.3)
	ThirdPartyCurrent                    int
	TPUpdate                             *tpUpdateCard // o plano de terceiros e o botão Atualizar (Aula 14.6)
	CanReboot                            bool          // admin, chave, Linux com reinício pendente (Aula 8.6)
	MacRestart, FileVault                bool          // o reinício que a TI pede num Mac, e se o disco dele pede a senha antes (docs/macos.md)
	Delays                               []int
	RebootAt                             string           // sugestão do horário marcado (a próxima 02:00), como o datetime-local
	RebootValid                          []durationOption // por quanto tempo o reinício marcado vale
	PanelTZ                              string
	Window, NextWindow                   string
	Channel                              string // canal do último check-in (Aula 9.2)
	RealTime                             string // o canal em tempo real (vazio: desligado)
	Network                              string // docs/rele.md: dentro da rede ou pelo relé (vazio: sem check-in desde a 0064)
	CanHTTPS                             bool   // admin, chave, URL pública e último check-in sem TLS
	PublicURL                            string
	Host                                 hostView       // rede e discos (Aula 12.1)
	SourceAlerts                         []sourceAlert  // fontes de busca falhando (Aula 16.2)
	WinUpdate                            *winUpdateCard // atualizações do Windows pelo patchd (Aula 16.3)
	MacUpdate                            *macUpdateCard // atualizações do macOS pelo agente (docs/macos.md)
	DeliveryText                         string         // o que a entrega automática diz deste computador (delivery.go)
	DeliveryWarn                         bool
	// Abas (Aula 12.3).
	Tab           string
	Tabs          []tabView
	HasInventory  bool
	OSParams      []paramRow
	HWParams      []paramRow
	FWParams      []fwRow         // Aula 21.1
	BIOS          *biosCard       // Aula 21.4: a guarda da senha (só na aba Hardware)
	Boot          *bootCard       // por onde o computador inicia (só na aba BIOS; docs/bios-inicializacao.md)
	Into          *intoCard       // reiniciar e parar na tela da BIOS (só na aba BIOS)
	BIOSConfig    *biosConfigCard // as configurações da BIOS (só na aba BIOS; docs/bios-config.md)
	Perf          *perfCard       // o desempenho (só na aba Desempenho; docs/monitoramento.md)
	Security      postureTab      // a segurança do dispositivo (só na aba Segurança; docs/seguranca-dispositivos.md)
	Diag          diagTab         // o diagnóstico do atendimento (só na aba Diagnóstico; docs/diagnostico.md)
	Terminal      *terminalView   // o terminal do administrador (só admin, na aba Terminal; docs/terminal.md)
	Wake          *wakeCard       // Aula 22.1: ligar pela rede
	WakeOn        *wakeAction     // Aula 22.2: o botão Ligar e os pedidos
	HWSources     []string
	Category      string
	Model, Serial string
	SoftwareCount int
	Software      softwareView
	Forbidden     []softFindingRow
	Notes         []noteRow      // anotações fixadas, no topo de todas as abas
	Isolated      string         // isolada da rede: a faixa no topo
	Missing       *missingBanner // marcada como roubada, perdida ou não localizada
	MissingKinds  []struct{ ID, Label string }
	Time          *timelineView
	Help          []helpRow    // pedidos de ajuda abertos desta máquina
	Outages       []outageView // o lugar dela está sem contato
	Stalled       string       // está ligada, com o agente parado (coverage.go)
	SameName      []sameName   // outros computadores do parque com o nome deste
	Recovery      string       // o agente parou e não voltou, ou para a toda hora (docs/recuperacao.md)
	CentralGone   string       // o arquivo da Central sumiu dela (docs/antivirus.md)
	Donuts        []donut
}

func relationLabel(r string) string {
	switch r {
	case "reenrollment":
		return "mesma instalação"
	case "clone":
		return "clone (mesma instalação, outro hardware)"
	case "same_hardware":
		return "mesmo hardware"
	}
	return r
}

// machinePage mostra o estado de uma máquina, as pendências e os alertas de identidade.
func (a *api) machinePage(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	v := machineView{pageBase: a.base(r, "Máquina", "inventario"), MinReason: minReasonLength, MaxReason: maxReasonLength,
		Tab: machineTab(r.URL.Query())}
	if !machineIDPattern.MatchString(id) || a.compliance == nil {
		a.render(w, r, http.StatusNotFound, "nao-encontrada", v.pageBase)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), complianceTimeout)
	defer cancel()
	d, found, err := a.compliance.Detail(ctx, id)
	if a.canceled(r, err) {
		return
	}
	if err != nil {
		a.internalError(w, r, "avaliar a máquina", err)
		return
	}
	if !found {
		a.render(w, r, http.StatusNotFound, "nao-encontrada", v.pageBase)
		return
	}
	v.D, v.Name, v.Label = d, dash(d.Hostname), compliance.State(d.State).Label()
	members, err := a.store.MachineMergeMembers(ctx, id)
	if err != nil {
		a.internalError(w, r, "ler registros incorporados", err)
		return
	}
	for _, member := range members {
		if member.SourceID == id {
			continue
		}
		v.MergedRecords++
		guards, e := a.store.BIOSPasswords(ctx, member.SourceID)
		if e != nil {
			a.internalError(w, r, "ler guarda histórica", e)
			return
		}
		v.MergedBIOS += len(guards)
	}
	v.Title = "Máquina " + short(d.MachineID)
	if d.Hostname != "" {
		v.Title = d.Hostname
	}
	v.SeenAgo, v.ShortID = ago(d.EvaluatedAt.Sub(d.LastSeenAt)), short(d.MachineID)
	v.Seen = v.SeenAgo + " (" + a.stamp(d.LastSeenAt) + ")"
	v.Collected = "—"
	if d.InventoryCollectedAt != nil {
		v.Collected = a.stamp(*d.InventoryCollectedAt)
	}
	if d.Pending > 0 {
		v.Pending = fmt.Sprintf("%d %s (%d com exploração conhecida)", d.Pending, compliance.Unit(d.Pending, d.PendingUnit), d.Exploited)
	}
	approvals, err := a.store.PatchApprovals(r.Context())
	if err != nil {
		a.internalError(w, r, "listar aprovações", err)
		return
	}
	v.Items = pendingRows(d.Items, approvals)
	if v.DeliveryText, v.DeliveryWarn, err = a.machineDelivery(r.Context(), d, approvals); err != nil {
		a.internalError(w, r, "ler a entrega automática", err)
		return
	}
	v.ThirdParty, v.ThirdPartyCurrent = thirdPartyRows(d.ThirdParty)
	if len(v.Items) > maxItemsShown {
		v.More = len(v.Items) - maxItemsShown
		v.Items = v.Items[:maxItemsShown]
	}
	switch q := r.URL.Query(); {
	case q.Has("restaurada"):
		v.Flash = "Máquina devolvida ao parque; a credencial dela voltou a valer."
	case q.Get("erro") == "motivo":
		v.Error = fmt.Sprintf("Informe o motivo da aposentadoria (de %d a %d caracteres).", minReasonLength, maxReasonLength)
	case q.Get("erro") == "desaparecida":
		v.Error = "Não foi aposentado: este computador está marcado como desaparecido, e a credencial dele deixaria de valer. Encerre o caso antes."
	case q.Get("desaparecido-erro") != "":
		v.Error = "Não foi marcado: " + shortError(q.Get("desaparecido-erro"), 200) + "."
	case biosFlash(q, &v):
	case biosConfigFlash(q, &v):
	case bootFlash(q, &v):
	case wakeFlash(q, &v.pageBase):
	default:
		jobFlash(q, &v.pageBase, a.panelLocation())
	}
	v.JobsOn = a.jobKey != nil
	if err := a.windowView(r, id, &v); err != nil {
		a.internalError(w, r, "ler a janela do prédio", err)
		return
	}
	if v.Admin && v.JobsOn {
		v.CanUpdate = slices.ContainsFunc(v.Items, func(it pendingRow) bool { return it.CanPick })
		v.NeedApproval = !v.CanUpdate && slices.ContainsFunc(v.Items, func(it pendingRow) bool { return len(it.Packages) > 0 })
		if v.CanReboot, v.MacRestart, err = a.canRestart(r.Context(), id); err != nil {
			a.internalError(w, r, "conferir reinício pendente", err)
			return
		}
		if v.MacRestart {
			if v.FileVault, err = a.fileVaultOn(r.Context(), id); err != nil {
				a.internalError(w, r, "ler a cifra do disco", err)
				return
			}
		}
		v.Delays = rebootDelays
		loc := a.panelLocation()
		v.RebootAt, v.PanelTZ = nextNight(a.now(), loc).Format(scheduleInput), loc.String()
		for _, m := range rebootValidities {
			v.RebootValid = append(v.RebootValid, durationOption{Minutes: m, Label: durationLabel(m)})
		}
	}
	if err := a.channelView(r, id, &v); err != nil {
		a.internalError(w, r, "ler canal do check-in", err)
		return
	}
	if err := a.hostView(r, id, &v); err != nil {
		a.internalError(w, r, "ler rede e discos", err)
		return
	}
	if v.SourceAlerts, err = a.machineSourceAlerts(r, id); err != nil {
		a.internalError(w, r, "ler as fontes de busca", err)
		return
	}
	if v.WinUpdate, err = a.winUpdateView(r.Context(), d, v.Admin); err != nil {
		a.internalError(w, r, "montar as atualizações do Windows", err)
		return
	}
	if v.MacUpdate, err = a.macUpdateView(r.Context(), d, v.Admin); err != nil {
		a.internalError(w, r, "montar as atualizações do macOS", err)
		return
	}
	v.Donuts = donuts(v.Host.Disks)
	if err := a.inventoryView(r, id, &v); err != nil {
		a.internalError(w, r, "ler o inventário", err)
		return
	}
	if v.Tab == "bios" {
		if text, bad := exceptionFlash(r.URL.Query()); bad {
			v.Error = text
		} else if text != "" {
			v.Flash = text
		}
		if v.BIOS, err = a.biosView(r, id, v.Admin); err != nil {
			a.internalError(w, r, "ler a guarda da BIOS", err)
			return
		}
	}
	if v.Tab == "desempenho" {
		if v.Perf, err = a.perfView(r, id); err != nil {
			a.internalError(w, r, "ler o desempenho", err)
			return
		}
		if v.Perf.Live {
			v.Refresh = perfLiveEvery
		}
	}
	if v.Tab == "terminal" && !v.Admin {
		v.Tab = "resumo" // o terminal é só do administrador
	}
	if v.Tab == "terminal" {
		if v.Terminal, err = a.terminalTabView(r, v.Session, id); err != nil {
			a.internalError(w, r, "ler o terminal", err)
			return
		}
		if v.Terminal.Refresh {
			v.Refresh = terminalRefresh
		}
		terminalFlash(r.URL.Query(), &v.pageBase)
	}
	if v.Tab == "seguranca" {
		if v.Security, err = a.postureTabView(ctx, id, v.Admin); err != nil {
			a.internalError(w, r, "ler a segurança da máquina", err)
			return
		}
		waiting := false
		if v.Security.Isolation, waiting, err = a.isolationView(ctx, id, v.Admin); err != nil {
			a.internalError(w, r, "ler o isolamento da máquina", err)
			return
		}
		v.Security.Refresh = v.Security.Refresh || waiting
		if v.Security.LocalAdmin, waiting, err = a.localAdminView(ctx, id, v.Admin); err != nil {
			a.internalError(w, r, "ler a senha do administrador local", err)
			return
		}
		v.Security.Refresh = v.Security.Refresh || waiting
		if v.Security.Ready, err = a.macReadyOf(ctx, id); err != nil {
			a.internalError(w, r, "ler o que falta neste Mac", err)
			return
		}
		if v.Security.FileVault, waiting, err = a.fileVaultView(ctx, id, v.Admin); err != nil {
			a.internalError(w, r, "ler o FileVault", err)
			return
		}
		v.Security.Refresh = v.Security.Refresh || waiting
		if v.Security.TempAdmin, waiting, err = a.tempAdminTab(ctx, id, v.Admin); err != nil {
			a.internalError(w, r, "ler o administrador por tempo limitado", err)
			return
		}
		v.Security.Refresh = v.Security.Refresh || waiting
		if e := r.URL.Query().Get("admin-tempo-erro"); e != "" {
			v.Security.TempAdmin.Error = shortError(e, 250)
		}
		if e := r.URL.Query().Get("admin-local-erro"); e != "" {
			v.Security.LocalAdmin.Error = shortError(e, 250)
		}
		if e := r.URL.Query().Get("filevault-erro"); e != "" {
			v.Security.FileVault.Error = shortError(e, 250)
		}
		if v.Security.Baits, err = a.baitRows(ctx, id, map[string]string{id: v.Title}); err != nil {
			a.internalError(w, r, "ler as iscas mexidas", err)
			return
		}
		if v.Support {
			if v.Security.PenDrives, err = a.machinePenDrives(ctx, id); err != nil {
				a.internalError(w, r, "ler os pen drives", err)
				return
			}
		}
		if e := r.URL.Query().Get("isolar-erro"); e != "" {
			v.Security.Isolation.Error = shortError(e, 250)
		}
		if r.URL.Query().Get("isolar-recado") == "nao" {
			v.Security.Isolation.Untold = isolationUntold
		}
		if v.Security.Refresh {
			v.Refresh = diagnosisRefresh
		}
	}
	if v.Tab == "diagnostico" {
		dv, refresh, err := a.diagnosisView(r, id, v.Support)
		if err != nil {
			a.internalError(w, r, "ler o diagnóstico", err)
			return
		}
		v.Diag = diagTab{ID: id, V: dv}
		if refresh {
			v.Refresh = diagnosisRefresh
		}
	}
	if v.Tab == "bios" {
		if v.BIOSConfig, err = a.biosConfigView(r, id, v.Admin); err != nil {
			a.internalError(w, r, "ler as configurações da BIOS", err)
			return
		}
		if v.Boot, err = a.bootView(r.Context(), id, v.Admin); err != nil {
			a.internalError(w, r, "ler a ordem de inicialização", err)
			return
		}
		if v.Admin && v.JobsOn && v.BIOS.Outside == "" { // um servidor não para na tela da BIOS, sem ninguém na frente
			if v.Into, err = a.rebootInto(r.Context(), id); err != nil {
				a.internalError(w, r, "ler o que a máquina sabe fazer", err)
				return
			}
		}
	}
	if err := a.tpUpdateView(r, id, &v); err != nil {
		a.internalError(w, r, "montar o plano de terceiros", err)
		return
	}
	v.Jobs = jobTable{Admin: v.Admin, MachineID: d.MachineID}
	if v.Jobs.Rows, err = a.machineJobs(r, id, v.Admin); err != nil {
		a.internalError(w, r, "listar jobs da máquina", err)
		return
	}

	links, err := a.store.IdentityLinks(r.Context())
	if err != nil {
		a.internalError(w, r, "listar alertas de identidade", err)
		return
	}
	retired, err := a.store.RetiredMachines(r.Context())
	if err != nil {
		a.internalError(w, r, "listar aposentadas", err)
		return
	}
	isRetired := map[string]bool{}
	for _, m := range retired {
		isRetired[m.ID] = true
	}
	for _, l := range links {
		other := ""
		switch id {
		case l.MachineID:
			other = l.RelatedMachineID
		case l.RelatedMachineID:
			other = l.MachineID
		default:
			continue
		}
		v.Links = append(v.Links, linkView{ID: other, Short: short(other), Relation: relationLabel(l.Relation), Retired: isRetired[other]})
	}
	notes, err := a.store.MachineNotes(r.Context(), id)
	if err != nil {
		a.internalError(w, r, "ler as anotações", err)
		return
	}
	if v.Tab == "tempo" {
		if v.Time, err = a.timelineTab(r.Context(), id, v.Admin, v.Support, notes, r.URL.Query()); err != nil {
			a.internalError(w, r, "montar a linha do tempo", err)
			return
		}
		if e := r.URL.Query().Get("nota-erro"); e != "" {
			v.Error = "Nada foi gravado: " + shortError(e, 200) + "."
		}
	} else {
		v.Notes = a.noteRows(notes, true)
	}
	miss, err := a.machineMissing(ctx, id)
	if err != nil {
		a.internalError(w, r, "ler se a máquina está desaparecida", err)
		return
	}
	if miss != nil {
		v.Missing = a.missingBanner(*miss)
	}
	v.MissingKinds = missingKinds
	if v.Isolated, err = a.isolationBanner(ctx, id); err != nil {
		a.internalError(w, r, "ler se a máquina está isolada", err)
		return
	}
	v.Outages = a.outagesNow(id)
	if v.Stalled, err = a.stalledNote(ctx, id, d.LastSeenAt); err != nil {
		a.logger.Warn("conferir se o agente parou", "machine_id", id, "error", err)
		v.Stalled = "Sem contato há 24 h ou mais, e não deu para conferir agora se o computador foi visto depois."
	}
	if v.SameName, err = a.sameNameAs(ctx, id); err != nil {
		a.internalError(w, r, "procurar outro computador com este nome", err)
		return
	}
	if v.Help, err = a.machineHelp(r.Context(), id); err != nil {
		a.internalError(w, r, "ler os pedidos de ajuda", err)
		return
	}
	v.Tabs = tabsView(id, v.Tab, v.SoftwareCount, d.Pending+len(v.ThirdParty), len(v.Jobs.Rows))
	if !v.Admin || !a.terminalOn() { // a aba Terminal: só para o admin, e só com o terminal ligado
		v.Tabs = slices.DeleteFunc(v.Tabs, func(t tabView) bool { return t.Label == "Terminal" })
	}
	if a.apple != nil {
		if session, ok := SessionFrom(r.Context()); ok && a.appleAllowed(r.Context(), session, ab.PermissionInventory) {
			if reader, ok := a.apple.Repo.(interface {
				AppleDeviceForMachine(context.Context, string) (ab.Device, bool, error)
			}); ok {
				device, found, e := reader.AppleDeviceForMachine(r.Context(), id)
				if e == nil && found {
					v.Apple = &device
				}
			}
		}
	}
	if v.Tab == "resumo" {
		v.VisionOne = a.visionOneOf(r.Context(), id)
		if v.Screen, err = a.screenView(r, id, d.OS, v.Admin); err != nil {
			a.internalError(w, r, "ler a tela remota", err)
			return
		}
		if v.Talk, err = a.talkCard(r, id, v.Host, v.Support); err != nil {
			a.internalError(w, r, "ler as conversas", err)
			return
		}
		if v.Neighbors, err = a.neighborsMachineCard(r.Context(), id, v.Admin); err != nil {
			a.internalError(w, r, "ler os vizinhos", err)
			return
		}
	}
	a.render(w, r, http.StatusOK, "maquina", v)
}

// --- Aposentadas -------------------------------------------------------------------

type retiredRow struct {
	ID, Short, Name, OS, When, By, Reason string
}

type retiredView struct {
	pageBase
	Rows []retiredRow
}

func (a *api) retiredPage(w http.ResponseWriter, r *http.Request) {
	v := retiredView{pageBase: a.base(r, "Máquinas aposentadas", "aposentadas")}
	if q := r.URL.Query(); q.Has("aposentada") {
		v.Flash = "Máquina aposentada: saiu do parque, e a credencial dela deixou de valer."
	} else {
		retiredFlash(q, &v.pageBase)
	}
	list, err := a.store.RetiredMachines(r.Context())
	if err != nil {
		a.internalError(w, r, "listar aposentadas", err)
		return
	}
	sort.Slice(list, func(i, j int) bool { return list[i].RetiredAt.After(list[j].RetiredAt) })
	for _, m := range list {
		v.Rows = append(v.Rows, retiredRow{ID: m.ID, Short: short(m.ID), Name: dash(m.Hostname),
			OS: dash(strings.TrimSpace(m.OSName + " " + m.OSVersion)), When: a.stamp(m.RetiredAt),
			By: dash(m.RetiredBy), Reason: m.Reason})
	}
	a.render(w, r, http.StatusOK, "aposentadas", v)
}

// --- Ações do admin ----------------------------------------------------------------

// supportAction exige o perfil atendimento ou admin (docs/perfis.md). Só as rotas do atendimento
// a usam: tudo o mais continua sendo adminAction, que recusa o atendimento como recusa a leitura.
func (a *api) supportAction(next func(http.ResponseWriter, *http.Request, panel.Session)) http.HandlerFunc {
	return a.roleAction([]string{panel.RoleAdmin, panel.RoleSupport}, next)
}

// adminAction exige sessão com o perfil admin. Leitura recebe 403, e a tentativa vai
// para o log (alguém montou o pedido à mão: o botão nem aparece para esse perfil).
func (a *api) adminAction(next func(http.ResponseWriter, *http.Request, panel.Session)) http.HandlerFunc {
	return a.roleAction([]string{panel.RoleAdmin}, next)
}

// ownAction exige só a sessão: é o que cada pessoa muda na própria conta (o segundo fator). Quem usa
// não aceita do formulário o nome de outra conta.
func (a *api) ownAction(next func(http.ResponseWriter, *http.Request, panel.Session)) http.HandlerFunc {
	return a.roleAction([]string{panel.RoleAdmin, panel.RoleSupport, panel.RoleRead}, next)
}

func (a *api) roleAction(roles []string, next func(http.ResponseWriter, *http.Request, panel.Session)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s, session, ok, err := a.currentSession(r)
		if err != nil {
			a.internalError(w, r, "conferir sessão", err)
			return
		}
		if !ok {
			a.toLogin(w, r)
			return
		}
		if !slices.Contains(roles, s.Role) {
			a.forbidden(w, r, s, "")
			return
		}
		r = r.WithContext(context.WithValue(r.Context(), sessionKey{}, s)) // a página refeita com um erro também sabe quem é a pessoa
		if key, ok := repeatKey(r, session); ok {                          // o clique duplo não faz duas vezes (repeat.go)
			a.repeats.do(w, r, key, func(w http.ResponseWriter) { next(w, r, s) })
			return
		}
		next(w, r, s)
	}
}

// forbidden responde 403 e deixa a tentativa no log e na auditoria. what: o que foi pedido,
// quando o caminho não basta.
func (a *api) forbidden(w http.ResponseWriter, r *http.Request, s panel.Session, what string) {
	a.logger.Warn("ação recusada pelo perfil", "username", s.Username, "role", s.Role, "path", r.URL.Path,
		"request_id", RequestID(r.Context()))
	detail := "perfil " + s.Role
	if what != "" {
		detail += " · " + what
	}
	a.audit(r, s, "acesso.negado", r.URL.Path, detail)
	a.render(w, r, http.StatusForbidden, "proibido", a.baseFor(r.Context(), s, "Sem permissão", "frota"))
}

func machinePath(id string) string { return "/painel/maquinas/" + url.PathEscape(id) }

// retireAction aposenta a máquina pelo painel, com o motivo e o usuário registrados.
func (a *api) retireAction(w http.ResponseWriter, r *http.Request, s panel.Session) {
	id := r.PathValue("id")
	if !machineIDPattern.MatchString(id) {
		http.NotFound(w, r)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxLoginBody)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "formulário inválido", http.StatusBadRequest)
		return
	}
	reason := strings.TrimSpace(r.PostFormValue("motivo"))
	if n := utf8.RuneCountInString(reason); n < minReasonLength || n > maxReasonLength {
		http.Redirect(w, r, machinePath(id)+"?erro=motivo", http.StatusSeeOther)
		return
	}
	changed, err := a.store.RetireMachine(r.Context(), id, reason, s.Username)
	if errors.Is(err, store.ErrMissing) {
		http.Redirect(w, r, machinePath(id)+"?erro=desaparecida", http.StatusSeeOther)
		return
	}
	if err != nil {
		a.internalError(w, r, "aposentar máquina", err)
		return
	}
	a.creds.reset() // a credencial da aposentada deixa de valer já
	if changed {
		a.logger.Info("máquina aposentada pelo painel", "machine_id", id, "username", s.Username, "reason", reason,
			"request_id", RequestID(r.Context()))
		a.audit(r, s, "maquina.aposentar", id, reason)
	}
	http.Redirect(w, r, "/painel/aposentadas?aposentada=1", http.StatusSeeOther)
}

// restoreAction devolve a máquina à frota.
func (a *api) restoreAction(w http.ResponseWriter, r *http.Request, s panel.Session) {
	id := r.PathValue("id")
	if !machineIDPattern.MatchString(id) {
		http.NotFound(w, r)
		return
	}
	changed, err := a.store.RestoreMachine(r.Context(), id)
	if err != nil {
		a.internalError(w, r, "restaurar máquina", err)
		return
	}
	if !changed {
		http.Redirect(w, r, "/painel/aposentadas", http.StatusSeeOther)
		return
	}
	a.logger.Info("máquina restaurada pelo painel", "machine_id", id, "username", s.Username, "request_id", RequestID(r.Context()))
	a.audit(r, s, "maquina.restaurar", id, "")
	http.Redirect(w, r, machinePath(id)+"?restaurada=1", http.StatusSeeOther)
}

// --- Modelos -----------------------------------------------------------------------

var pages = template.Must(template.New("").Funcs(template.FuncMap{"leia": leiaMais, "codigo": codeLink, "cor": kpiColor, "localNome": texto.PlaceName, "appleBool": appleBool, "appleStatus": appleStateLabel, "abasProvisionamento": provisionTabs, "instaladoresPendentes": pendingInstallersHref}).Parse(`
{{define "leia-mais"}}{{if .Long}}<details class="leia-mais"><summary><span class="curto">{{.Short}}</span> <span class="mais">leia mais</span><span class="menos">mostrar menos</span></summary><div class="todo">{{.Full}}</div></details>{{else}}{{.Full}}{{end}}{{template "que-erro" .Full}}{{end}}
{{define "que-erro"}}{{with codigo .}} <a class="que-erro" href="{{.}}">o que quer dizer?</a>{{end}}{{end}}
{{define "topo"}}<!doctype html>
<html lang="pt-BR"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<title>{{.Title}} · {{.Brand}}</title>{{if .Refresh}}<meta http-equiv="refresh" content="{{.Refresh}}">{{end}}` + faviconLink + `
` + styleLink + `</head><body>
<a class="pular" href="#conteudo">Pular para o conteúdo</a>
<input type="checkbox" id="menu" class="menu-chk" aria-controls="menu-principal" aria-label="recolher ou abrir o menu lateral">
<aside class="lado" id="menu-principal" aria-label="menu lateral">
<a class="marca" href="/painel/" title="{{.Brand}}" aria-label="{{.Brand}} · Início">{{if .Logo}}<img src="{{.Logo}}" alt="" width="36" height="36">{{else}}<span class="escudo">` + shieldSVG + `</span>{{end}}<span class="rot">{{.Brand}}</span></a>
<label class="fechar-menu" for="menu" title="Fechar menu" aria-hidden="true">` + icFecharMenu + `</label>
<form class="busca-lado" method="get" action="/painel/buscar" role="search"><label for="busca-lado" class="sr">Buscar computador, pessoa ou código de erro</label>` + ui.IcBusca + `<input id="busca-lado" type="search" name="q" placeholder="Computador, pessoa, tela, erro…" maxlength="300" autocomplete="off"></form>
<nav aria-label="principal">
<div class="nav-lista">
<p class="grupo"><span class="rot">Visão geral</span></p>
<a href="/painel/" title="Início" {{if eq .Nav "inicio"}}class="ativo" aria-current="page"{{end}}>` + ui.IcSistema + `<span class="rot">Início</span></a>
<a href="/painel/ao-vivo" title="Ao vivo: o parque agora, com gráficos e mostradores" {{if eq .Nav "aovivo"}}class="ativo" aria-current="page"{{end}}>` + ui.IcAoVivo + `<span class="rot">Ao vivo</span></a>
<a href="/painel/alertas" title="Alertas de desempenho e antivírus" {{if eq .Nav "alertas"}}class="ativo" aria-current="page"{{end}}>` + ui.IcAlertas + `<span class="rot">Alertas</span>{{with .Badges.Alerts}}<span class="cont" title="alertas de desempenho e de antivírus abertos e não reconhecidos">{{.}}</span>{{end}}</a>
<a href="/painel/sistemas" title="Os sistemas da instituição estão no ar?" {{if eq .Nav "sistemas"}}class="ativo" aria-current="page"{{end}}>` + icServidores + `<span class="rot">Sistemas</span>{{with .Badges.Down.Surprise}}<span class="cont" title="sistemas fora do ar agora">{{.}}</span>{{end}}</a>
<a href="/painel/resumo" title="Resumo e planilhas: os números do parque, para baixar em Excel ou CSV" {{if eq .Nav "resumo"}}class="ativo" aria-current="page"{{end}}>` + icPlanilha + `<span class="rot">Resumo e planilhas</span></a>
<a href="/painel/mes" title="Relatório do mês" {{if eq .Nav "mes"}}class="ativo" aria-current="page"{{end}}>` + ui.IcGeral + `<span class="rot">Relatório do mês</span></a>
<p class="grupo"><span class="rot">Parque</span></p>
<a href="/painel/parque" title="Computadores" {{if or (eq .Nav "frota") (eq .Nav "inventario") (eq .Nav "aposentadas") (eq .Nav "lentidao") (eq .Nav "visita") (eq .Nav "renovacao") (eq .Nav "bios") (eq .Nav "macs") (eq .Nav "linux") (eq .Nav "servidores") (eq .Nav "excecoes")}}class="ativo" aria-current="location"{{end}}>` + ui.IcFrota + `<span class="rot">Computadores</span></a>
{{if or (eq .Nav "frota") (eq .Nav "inventario") (eq .Nav "aposentadas") (eq .Nav "lentidao") (eq .Nav "visita") (eq .Nav "renovacao") (eq .Nav "bios") (eq .Nav "macs") (eq .Nav "linux") (eq .Nav "servidores") (eq .Nav "excecoes")}}<div class="nav-context" role="group" aria-label="Computadores">
<span class="nav-section">Todos os sistemas</span>
<a href="/painel/parque"{{if eq .Nav "frota"}} class="sub-ativo" aria-current="page"{{end}}>Situação do parque</a>
<a href="/painel/inventario"{{if and (eq .Nav "inventario") (ne .Sub "windows")}} class="sub-ativo" aria-current="page"{{end}}>Inventário e programas</a>
<a href="/painel/servidores"{{if eq .Nav "servidores"}} class="sub-ativo" aria-current="page"{{end}}>Servidores e VMs</a>
<span class="nav-section">Por sistema</span>
<a href="/painel/inventario?so=windows"{{if and (eq .Nav "inventario") (eq .Sub "windows")}} class="sub-ativo" aria-current="page"{{end}}>Windows</a>
{{if or .Badges.Macs (eq .Nav "macs")}}<a href="/painel/macs"{{if eq .Nav "macs"}} class="sub-ativo" aria-current="page"{{end}}>Macs</a>{{end}}
{{if or .Badges.Linux (eq .Nav "linux")}}<a href="/painel/linux"{{if eq .Nav "linux"}} class="sub-ativo" aria-current="page"{{end}}>Linux</a>{{end}}
<span class="nav-section">Manutenção</span>
<a href="/painel/lentidao"{{if eq .Nav "lentidao"}} class="sub-ativo" aria-current="page"{{end}}>Lentidão e quedas</a>
{{if .Support}}<a href="/painel/visita"{{if eq .Nav "visita"}} class="sub-ativo" aria-current="page"{{end}}>Visita ao prédio</a>{{end}}
<a href="/painel/renovacao"{{if eq .Nav "renovacao"}} class="sub-ativo" aria-current="page"{{end}}>Renovação</a>
<a href="/painel/bios"{{if eq .Nav "bios"}} class="sub-ativo" aria-current="page"{{end}}>Controle da BIOS</a>
{{if .Admin}}<a href="/painel/excecoes"{{if eq .Nav "excecoes"}} class="sub-ativo" aria-current="page"{{end}}>Exceções</a>{{end}}
<a href="/painel/aposentadas"{{if eq .Nav "aposentadas"}} class="sub-ativo" aria-current="page"{{end}}>Aposentadas</a>
</div>{{end}}
<a href="/painel/shield" title="Proteção" {{if or (eq .Nav "shield") (eq .Nav "visionone") (eq .Nav "seguranca") (eq .Nav "desaparecidos") (eq .Nav "pen-drives")}}class="ativo" aria-current="location"{{end}}>` + ui.IcEscudo + `<span class="rot">Proteção</span></a>
{{if or (eq .Nav "shield") (eq .Nav "visionone") (eq .Nav "seguranca") (eq .Nav "desaparecidos") (eq .Nav "pen-drives")}}<div class="nav-context" role="group" aria-label="Proteção"><a href="/painel/shield"{{if eq .Nav "shield"}} class="sub-ativo" aria-current="page"{{end}}>Indicadores e Shield</a><a href="/painel/seguranca"{{if eq .Nav "seguranca"}} class="sub-ativo" aria-current="page"{{end}}>Segurança dos dispositivos</a><a href="/painel/desaparecidos"{{if eq .Nav "desaparecidos"}} class="sub-ativo" aria-current="page"{{end}}>Desaparecidos</a>{{if .Support}}<a href="/painel/seguranca/pen-drives"{{if eq .Nav "pen-drives"}} class="sub-ativo" aria-current="page"{{end}}>Pen drives</a>{{end}}{{if .VisionOneOn}}<a href="/painel/visionone"{{if eq .Nav "visionone"}} class="sub-ativo" aria-current="page"{{end}}>Antivírus e risco</a>{{end}}</div>{{end}}
{{if .Admin}}<a href="/painel/descoberta" title="Descoberta de rede" {{if eq .Nav "descoberta"}}class="ativo" aria-current="page"{{end}}>` + ui.IcDescoberta + `<span class="rot">Descoberta de rede</span></a>{{end}}
<p class="grupo"><span class="rot">Atendimento</span></p>
{{if .Support}}<a href="/painel/pessoas" title="Quem está ligando? Ache a pessoa, os computadores dela e o resumo para o chamado" {{if eq .Nav "pessoas"}}class="ativo" aria-current="page"{{end}}>` + ui.IcPessoas + `<span class="rot">Pessoas</span></a>{{end}}
{{if .Tickets}}<a href="/painel/atendimento" title="Pedidos de ajuda" {{if eq .Nav "atendimento"}}class="ativo" aria-current="page"{{end}}>` + ui.IcPedidos + `<span class="rot">Pedidos de ajuda</span>{{with .Badges.Help}}<span class="cont" title="pedidos de ajuda que ninguém assumiu">{{.}}</span>{{end}}</a>{{else}}<a href="/painel/avisos" title="Avisos e guias" {{if eq .Nav "comunicacao"}}class="ativo" aria-current="page"{{end}}>` + ui.IcPedidos + `<span class="rot">Avisos e guias</span></a>{{end}}
<a href="/painel/autoatendimento" title="Pedidos de software" {{if eq .Nav "autoatendimento"}}class="ativo" aria-current="page"{{end}}>` + ui.IcLoja + `<span class="rot">Pedidos de software</span>{{with .Badges.Requests}}<span class="cont" title="pedidos e sugestões aguardando a TI">{{.}}</span>{{end}}</a>
<a href="/painel/erros" title="O que quer dizer este erro? Os códigos do Windows, dos instaladores, da impressora, da VPN e do navegador" {{if eq .Nav "erros"}}class="ativo" aria-current="page"{{end}}>` + ui.IcErros + `<span class="rot">Códigos de erro</span></a>
<a href="/painel/ajuda" title="Ajuda e primeiros passos" {{if eq .Nav "ajuda"}}class="ativo" aria-current="page"{{end}}>` + icGuia + `<span class="rot">Ajuda e primeiros passos</span></a>
<p class="grupo"><span class="rot">Gerenciar</span></p>
<a href="/painel/patch?aba=geral" title="Atualizações" {{if eq .Nav "patch"}}class="ativo" aria-current="location"{{end}}>` + ui.IcAtualizar + `<span class="rot">Atualizações</span></a>
{{if or .Badges.Sources .Badges.ThirdParty}}<div class="nav-context nav-pendencias" role="group" aria-label="Pendências de atualizações">
{{with .Badges.Sources}}<a href="/painel/patch?aba=fontes"{{if and (eq $.Nav "patch") (eq $.Sub "fontes")}} class="sub-ativo" aria-current="page"{{end}}>Falhas na busca<span class="cont" title="{{$.Badges.SourcesText}}">{{.}}</span></a>{{end}}
{{with .Badges.ThirdParty}}<a href="{{instaladoresPendentes}}"{{if and (eq $.Nav "patch") (eq $.Sub "pendentes")}} class="sub-ativo" aria-current="page"{{end}}>Instaladores<span class="cont" title="{{$.Badges.ThirdPartyText}}">{{.}}</span></a>{{end}}
</div>{{end}}
<a href="/painel/campanhas" title="Campanhas" {{if and (eq .Nav "campanhas") (ne .Sub "perguntas")}}class="ativo" aria-current="page"{{end}}>` + ui.IcCampanhas + `<span class="rot">Campanhas</span>{{with .Badges.Paused}}<span class="cont" title="campanhas pausadas">{{.}}</span>{{end}}</a>
<a href="/painel/jobs" title="Execuções" {{if eq .Nav "jobs"}}class="ativo" aria-current="page"{{end}}>` + ui.IcJobs + `<span class="rot">Execuções</span></a>
<a href="/painel/implantacao" title="Prédios e horários" {{if eq .Nav "aneis"}}class="ativo" aria-current="page"{{end}}>` + ui.IcAneis + `<span class="rot">Prédios e horários</span></a>
<a href="/painel/provisionamento" title="Provisionamento de computadores" {{if eq .Nav "provisionamento"}}class="ativo" aria-current="location"{{end}}>` + ui.IcProvisionar + `<span class="rot">Provisionamento</span></a>
{{if .AppleOn}}<a href="/painel/apple" title="Apple Business"{{if eq .Nav "apple"}} class="ativo" aria-current="page"{{end}}>` + ui.IcFrota + `<span class="rot">Apple Business</span></a>{{end}}
{{if .Admin}}<a href="/painel/padronizacao" title="Padronização" {{if eq .Nav "padronizacao"}}class="ativo" aria-current="page"{{end}}>` + ui.IcTerceiros + `<span class="rot">Padronização</span></a>
<details class="nav-tools"{{if or (eq .Nav "scripts") (and (eq .Nav "campanhas") (eq .Sub "perguntas"))}} open{{end}}><summary title="Ferramentas avançadas">` + ui.IcScripts + `<span class="rot">Ferramentas avançadas</span><span class="nav-chevron" aria-hidden="true">›</span></summary><div class="nav-context"><a href="/painel/scripts"{{if eq .Nav "scripts"}} class="ativo" aria-current="page"{{end}}>Pacotes de scripts</a><a href="/painel/perguntas"{{if and (eq .Nav "campanhas") (eq .Sub "perguntas")}} class="ativo" aria-current="page"{{end}}>Perguntas ao parque</a></div></details>{{end}}
</div>
{{if .Admin}}<div class="nav-admin"><p class="grupo"><span class="rot">Administração</span></p>
<a href="/painel/configuracao" title="Configuração" {{if eq .Nav "configuracao"}}class="ativo" aria-current="location"{{end}}>` + ui.IcConfig + `<span class="rot">Configuração</span></a></div>{{end}}
</nav></aside>
<label for="menu" class="veu" aria-hidden="true"></label>
<div class="area">
<header class="barra-topo">
<label for="menu" class="hamb" title="Recolher ou abrir o menu">` + ui.IcMenu + `<span class="sr">menu</span></label>
<nav class="trilha" aria-label="onde você está">{{with .Section}}<span class="secao">{{.}}</span><span class="sep" aria-hidden="true">›</span>{{end}}{{with .Parent}}<a class="secao" href="{{.Href}}">{{.Label}}</a><span class="sep" aria-hidden="true">›</span>{{end}}<span class="titulo">{{.Leaf}}</span></nav>
<form class="busca-topo" method="get" action="/painel/buscar" role="search"><label for="busca-topo" class="sr">Buscar computador ou pessoa por nome, IP, série, tombo ou ID, ou um código de erro</label>` + ui.IcBusca + `<input id="busca-topo" type="search" name="q" placeholder="Buscar: computador, pessoa, tela, erro…" maxlength="300" autocomplete="off" accesskey="k" title="Nome do computador, IP, pessoa, número de série, tombo ou começo do ID; o nome de uma tela do painel (ex.: senha da BIOS); ou um código de erro. Um resultado só abre direto."><button type="submit" class="sr">Buscar</button></form>
{{template "page-guide" .}}
<details class="conta" name="atalho-painel"><summary title="{{.Session.Username}}"><span class="avatar" aria-hidden="true">{{.Initials}}</span><span class="nome"><strong>{{.Session.Greeting}}</strong><small>{{.RoleLabel}} · {{.Session.SourceLabel}}</small></span>` + ui.IcAbaixo + `</summary>
<div class="conta-menu"><p><strong>{{.Session.Greeting}}</strong><span>{{.Session.Username}} · {{.Session.SourceLabel}} · {{.Session.Role}}</span></p>
<a href="/painel/autenticador">Segundo fator</a>{{if .TelegramMine}}<a href="/painel/telegram">Meu Telegram</a>{{end}}
{{if or .ServerVersion .AgentVersion}}<span class="selos">{{if .ServerVersion}}<span class="selo" title="versão do servidor">Servidor <b>{{.ServerVersion}}</b></span>{{end}}{{if .AgentVersion}}<span class="selo" title="versão do agente publicada para as máquinas">Agente <b>{{.AgentVersion}}</b></span>{{end}}</span>{{end}}
<form method="post" action="/painel/sair"><button type="submit" class="sair">` + ui.IcSair + `Sair</button></form></div></details>
</header>
<main id="conteudo" tabindex="-1">
{{if .Flash}}<p class="aviso ok" role="status">{{.Flash}}</p>{{end}}{{if .Evaluating}}<p class="aviso atencao" role="status">{{.Evaluating}}</p>{{end}}
{{if .Error}}<p class="aviso erro" role="alert">{{.Error}}</p>{{end}}
{{end}}

{{define "fim"}}</main></div></body></html>{{end}}

{{define "parametros"}}<details class="settings-explanation"><summary>Como salvar e restaurar preferências</summary><p class="muted">A tela vence: o valor gravado aqui vale no lugar do .env, em todos os servidores do mesmo banco (os outros percebem em até 30 segundos). "Restaurar o padrão" apaga o valor da tela e o .env volta a valer. Cada mudança vai para a auditoria com o antes e o depois{{if .NotifyOn}} e, por e-mail, para a equipe{{end}}. Banco, portas, TLS, chaves e segredos continuam no ambiente.</p></details>
{{range .Params}}<div class="card"><div class="card-cab"><h2>{{.Name}}</h2></div>
<form method="post" action="/painel/configuracao/parametros"><input type="hidden" name="grupo" value="{{.Name}}">
{{range .Fields}}<div class="param{{if .Problem}} problema{{end}}"><label for="p-{{.Key}}">{{.Label}}</label>
<div class="campo">{{if eq .Kind "multi"}}<input type="hidden" name="{{.Key}}" value="">{{$k := .Key}}{{$l := .Locked}}{{range .Options}}<label class="caixa"><input type="checkbox" name="{{$k}}" value="{{.Value}}"{{if .Selected}} checked{{end}}{{if $l}} disabled{{end}}> {{.Label}}</label>{{end}}
{{else if eq .Kind "select"}}<select id="p-{{.Key}}" name="{{.Key}}"{{if .Locked}} disabled{{end}}>{{range .Options}}<option value="{{.Value}}"{{if .Selected}} selected{{end}}>{{.Label}}</option>{{end}}</select>
{{else}}<input id="p-{{.Key}}" name="{{.Key}}" type="{{.Kind}}" value="{{.Value}}" maxlength="500"{{if .Locked}} disabled{{end}}>{{end}}{{if .Unit}}<span class="muted">{{.Unit}}</span>{{end}}</div>
<div class="info">{{if .Problem}}<span class="erro-campo" role="alert">{{.Problem}}</span>{{end}}{{if .Locked}}<span>{{.Locked}}</span>{{end}}
<details class="param-source"><summary>Origem e restauração</summary><span class="origem"><span class="fonte {{if eq .Source "tela"}}tela{{else if eq .Source ".env"}}env{{else}}padrao{{end}}">{{.Source}}</span>vale <b>{{.Show}}</b>{{if .Who}} · gravado por {{.Who}}{{end}}</span>
{{if .CanReset}}<span>Sem a tela: {{.EnvShow}} ({{.EnvSource}}) · <button class="link" type="submit" formaction="/painel/configuracao/parametros/restaurar" name="parametro" value="{{.Key}}">restaurar o padrão</button></span>{{end}}</details>
{{if or .Help .Effect}}<span>{{.Help}}{{if .Effect}} Vale {{.Effect}}.{{end}}</span>{{end}}</div></div>
{{end}}<div class="param-salvar"><button type="submit">Salvar {{.Name}}</button>{{if and (eq .Name "Notificações") $.NotifyOn}}<button class="sec" type="submit" formaction="/painel/configuracao/notificacoes/teste" name="volta" value="parametros">Mandar e-mail de teste</button>{{end}}<span class="muted">grava só o que mudou neste cartão{{if eq .Name "Notificações"}}; o teste usa o que já está gravado{{end}}</span></div></form></div>
{{end}}{{end}}

{{define "frota"}}{{template "topo" .}}
<h1>Situação do parque</h1>
{{if .Unavailable}}<p class="aviso erro">{{.Unavailable}}</p>{{else}}
<ul class="kpis">
<li><a class="kpi{{if not .Filter}} ativo{{end}}" href="/painel/parque"><span class="kpi-rot">Máquinas ativas</span><span class="kpi-val">{{.Total}}</span></a></li>
{{range .Counts}}<li><a class="kpi{{if .Active}} ativo{{end}}" href="/painel/parque?estado={{.State}}"><span class="kpi-rot">{{.Label}}</span><span class="kpi-val {{cor .Color .N}}">{{.N}}</span></a></li>{{end}}
<li><div class="kpi"><span class="kpi-rot">Com exploração conhecida</span><span class="kpi-val {{cor "v-vermelho" .Exploited}}">{{.Exploited}}</span><span class="kpi-sub">máquinas com CVE explorada pendente</span></div></li>
<li><div class="kpi"><span class="kpi-rot">Ainda por HTTP</span><span class="kpi-val {{cor "v-laranja" .HTTP}}">{{.HTTP}}</span><span class="kpi-sub">último check-in sem TLS</span></div></li>
</ul>
<div class="card"><div class="card-cab"><h2>Máquinas{{if .Filter}} · {{.FilterLabel}}{{end}} <span class="muted">({{.Shown}})</span></h2>
<span><span class="muted">Avaliado em {{.EvaluatedAt}}</span> <span class="grupo-btn"><a class="btn" href="/painel/parque.csv{{.Query}}">CSV</a><a class="btn" href="/api/v1/compliance">JSON</a></span></span></div>
<form class="busca" method="get" action="/painel/parque" role="search">{{if .Filter}}<input type="hidden" name="estado" value="{{.Filter}}">{{end}}
<input type="search" name="q" value="{{.Q}}" maxlength="100" placeholder="Nome, começo do ID ou sistema" aria-label="filtrar as máquinas da lista"><button type="submit">Filtrar</button>{{if .Q}}<a href="{{.Clear}}">Limpar</a>{{end}}</form>
{{if .Rows}}<div class="tabela"><table>
<thead><tr><th>Computador</th><th>Estado, e por quê</th><th>Sistema</th><th>Pendentes</th><th>Exploradas</th><th>Último contato</th></tr></thead>
<tbody>{{range .Rows}}<tr>
<td class="nowrap"><a href="/painel/maquinas/{{.ID}}">{{.Name}}</a><br><small class="muted"><code>{{.Short}}</code></small></td>
<td class="col-texto"><span class="estado {{.State}}">{{.Label}}</span>{{if .Reasons}}<br><small class="muted">{{range $i, $r := .Reasons}}{{if $i}} · {{end}}{{$r}}{{end}}</small>{{end}}</td>
<td class="nowrap">{{.OS}}</td><td class="nowrap">{{.Pending}}</td>
<td class="num">{{if .Exploited}}<span class="expl">{{.Exploited}}</span>{{else}}0{{end}}</td><td class="nowrap">{{.Seen}}</td></tr>
{{end}}</tbody></table></div>
{{if .Range}}<nav class="paginas" aria-label="páginas"><span class="muted">{{.Range}}</span>{{if .Prev}}<a href="{{.Prev}}">‹ anterior</a>{{end}}{{if .Next}}<a href="{{.Next}}">próxima ›</a>{{end}}</nav>{{end}}
{{else if .Q}}<p class="vazio"><strong>Nenhuma máquina com "{{.Q}}"{{if .Filter}} no estado {{.FilterLabel}}{{end}}.</strong> A busca olha o nome, o começo do ID e o sistema. <a href="{{.Clear}}">Limpar a busca</a> ou procurar por IP, usuário e série no <a href="/painel/inventario">Inventário</a>.</p>
{{else if .Filter}}<p class="vazio"><strong>Nenhuma máquina neste estado.</strong> <a href="/painel/parque">Ver todas as máquinas</a></p>
{{else}}<p class="vazio"><strong>Nenhuma máquina no parque ainda.</strong> A primeira aparece aqui quando um agente se registrar.{{if .Admin}} O token de registro e o comando de instalação ficam em <a href="/painel/configuracao?aba=agente">Configuração › Agente</a>.{{end}}</p>{{end}}
</div>
{{end}}
{{template "fim"}}{{end}}

{{define "inventario"}}{{template "topo" .}}
{{if eq .Sub "windows"}}
<h1>Windows <span class="muted">› Equipamentos</span></h1>
<nav class="abas" aria-label="Windows"><a class="ativa" aria-current="page" href="/painel/inventario?so=windows">Equipamentos</a><a href="/painel/inventario/programas?so=windows">Programas instalados</a><a href="/painel/patch?sistema=windows">Atualizações do Windows</a><a href="/painel/inventario">Todos os sistemas</a></nav>
{{else}}
<h1>Inventário <span class="muted">› Equipamentos</span></h1>
{{template "inventario-abas" "equipamentos"}}{{end}}{{template "telas-achadas" .}}
<ul class="kpis">
<li><a class="kpi{{if not .Status}} ativo{{end}}" href="{{.KPIAll}}"><span class="kpi-rot">Equipamentos</span><span class="kpi-val">{{.Total}}</span></a></li>
<li><a class="kpi{{if eq .Status "online"}} ativo{{end}}" href="{{.KPIOnline}}"><span class="kpi-rot">Online</span><span class="kpi-val {{cor "v-verde" .Online}}">{{.Online}}</span><span class="kpi-sub">check-in nas últimas 2 h</span></a></li>
<li><a class="kpi{{if eq .Status "offline"}} ativo{{end}}" href="{{.KPIOff}}"><span class="kpi-rot">Offline</span><span class="kpi-val {{cor "v-laranja" .Offline}}">{{.Offline}}</span><span class="kpi-sub">sem check-in há mais de 2 h</span></a></li>
{{if .NoInventory}}<li><a class="kpi{{if eq .Status "sem-inventario"}} ativo{{end}}" href="{{.KPINoInv}}"><span class="kpi-rot">Sem inventário</span><span class="kpi-val v-laranja">{{.NoInventory}}</span><span class="kpi-sub">registraram e nunca mandaram o inventário</span></a></li>{{end}}
</ul>
<ul class="kpis" aria-label="firmware">{{range .FWCards}}
<li><a class="kpi{{if .Active}} ativo{{end}}" href="{{.Href}}"><span class="kpi-rot">{{.Label}}</span><span class="kpi-val {{cor .Class .N}}">{{.N}}</span><span class="kpi-sub">{{.Sub}}</span></a></li>{{end}}
</ul>
<div class="card"><div class="card-cab"><h2>Equipamentos</h2><span class="grupo-btn"><a class="btn" href="{{.Labels}}" title="Etiquetas com QR para imprimir, dos computadores deste filtro">Etiquetas</a><a class="btn" href="{{.CSV}}">CSV</a></span></div>
<form class="busca" method="get" action="/painel/inventario">
{{if eq .Sub "windows"}}<input type="hidden" name="so" value="windows">{{end}}
{{if .Status}}<input type="hidden" name="status" value="{{.Status}}">{{end}}{{if .Firmware}}<input type="hidden" name="firmware" value="{{.Firmware}}">{{end}}
{{if .Buildings}}<select name="predio" aria-label="prédio"><option value="">Todos os prédios</option>{{range .Buildings}}<option value="{{.Value}}" {{if .Selected}}selected{{end}}>{{.Label}}</option>{{end}}</select>{{else if .Building}}<input type="hidden" name="predio" value="{{.Building}}">{{end}}
{{if ne .Order "nome"}}<input type="hidden" name="ordem" value="{{.Order}}">{{end}}{{if .Dir}}<input type="hidden" name="dir" value="{{.Dir}}">{{end}}
<select name="campo" aria-label="campo da busca">{{range .Fields}}<option value="{{.Value}}" {{if .Selected}}selected{{end}}>{{.Label}}</option>{{end}}</select>
<input type="search" name="q" value="{{.Q}}" maxlength="100" placeholder="Buscar" aria-label="texto da busca">
<label>Por página <select name="por">{{range .Pers}}<option value="{{.Value}}" {{if .Selected}}selected{{end}}>{{.Label}}</option>{{end}}</select></label>
<button type="submit">Buscar</button>{{if .HasFilter}} <a href="/painel/inventario{{if eq .Sub "windows"}}?so=windows{{end}}">Limpar</a>{{end}}
</form>
<p class="muted nota">No campo IP, a busca aceita uma faixa: <code>10.1.2.0/24</code>, <code>10.1.2.10-10.1.2.50</code>, <code>10.1.2.10-50</code> ou <code>10.1.2.*</code>.{{if .Range}} Mostrando a {{.Range}}.{{end}}</p>
{{with .Retire}}<details class="excluir"><summary>Aposentar {{if eq .Offline .N}}as {{.N}} encontradas{{else}}as {{.Offline}} encontradas que estão offline{{end}}</summary><form class="lote" method="post" action="/painel/inventario/aposentar">{{if .OS}}<input type="hidden" name="so" value="{{.OS}}">{{end}}{{if .Q}}<input type="hidden" name="q" value="{{.Q}}"><input type="hidden" name="campo" value="{{.Field}}">{{end}}{{if .Status}}<input type="hidden" name="status" value="{{.Status}}">{{end}}{{if .Firmware}}<input type="hidden" name="firmware" value="{{.Firmware}}">{{end}}{{if .Building}}<input type="hidden" name="predio" value="{{.Building}}">{{end}}<input type="hidden" name="n" value="{{.N}}">
<input name="motivo" required minlength="3" maxlength="200" placeholder="Motivo, ex.: registro sem inventário, agente não volta" aria-label="motivo"> <button class="perigo" type="submit">Aposentar {{.Offline}}</button>
<span class="muted">todas as do filtro que estão offline, não só as desta página; as online ficam. Saem do parque, a credencial deixa de valer e dá para restaurar em <a href="/painel/aposentadas">Aposentadas</a> (onde também se excluem de vez).</span></form></details>{{end}}
{{if .Rows}}<div class="tabela"><table>
<thead><tr>{{range .Cols}}<th{{if .Sort}} aria-sort="{{.Sort}}"{{end}}><a href="{{.Href}}">{{.Label}}{{if .Arrow}} {{.Arrow}}{{end}}</a></th>{{end}}</tr></thead>
<tbody>{{range .Rows}}<tr>
<td class="nowrap"><a href="/painel/maquinas/{{.ID}}">{{.Name}}</a></td>
<td>{{if .Tombo}}<code>{{.Tombo}}</code>{{else}}<span class="muted">—</span>{{end}}</td>
<td{{if .AssetHint}} title="{{.AssetHint}}"{{end}}>{{if .Building}}{{localNome .Building}}{{if .Room}}<div class="muted nota">{{localNome .Room}}</div>{{end}}{{else if .Room}}{{localNome .Room}}{{else}}<span class="muted">—</span>{{end}}</td>
<td>{{if .Online}}<span class="estado em_dia">online</span>{{else}}<span class="estado sem_dado_recente">offline</span>{{end}}</td>
<td>{{.Agent}}</td>
<td>{{.IP}}{{if .IPFromCheckin}} <span class="muted" title="O agente ainda não manda as interfaces: é o endereço de onde veio o check-in.">(check-in)</span>{{end}}</td>
<td{{if .UserAll}} title="{{.UserAll}}"{{end}}>{{.User}}{{if .UserMore}} <span class="muted">+{{.UserMore}}</span>{{end}}</td>
<td class="nowrap">{{.Collected}}</td><td class="nowrap">{{.Seen}}</td><td>{{.Channel}}</td><td class="nowrap">{{.OS}}</td><td>{{.Category}}</td><td><code>{{.Serial}}</code></td><td{{if .BIOSMissing}} class="nivel-erro"{{end}}>{{.BIOS}}</td>
</tr>{{end}}</tbody></table></div>
<nav class="paginas" aria-label="páginas"><span class="muted">{{.Shown}}</span>
{{if .Prev}}<a href="{{.Prev}}">‹ anterior</a>{{end}}
{{range .Pages}}{{if .Gap}}<span>…</span>{{else if .Current}}<span class="atual" aria-current="page">{{.N}}</span>{{else}}<a href="{{.Href}}">{{.N}}</a>{{end}}{{end}}
{{if .Next}}<a href="{{.Next}}">próxima ›</a>{{end}}</nav>
{{else if .HasFilter}}<p class="vazio"><strong>Nenhum equipamento com esse filtro.</strong> Confira a grafia ou troque o campo da busca. <a href="/painel/inventario{{if eq .Sub "windows"}}?so=windows{{end}}">Limpar os filtros</a></p>
{{else if eq .Sub "windows"}}<p class="vazio"><strong>Nenhum equipamento Windows identificado.</strong> <a href="/painel/inventario">Ver todos os sistemas</a></p>
{{else}}<p class="vazio"><strong>Nenhum equipamento ainda.</strong> O inventário chega no primeiro contato de cada agente.{{if .Admin}} O token de registro fica em <a href="/painel/configuracao?aba=agente">Configuração › Agente</a>.{{end}}</p>{{end}}
</div>
{{template "fim"}}{{end}}

{{define "inventario-abas"}}<nav class="abas" aria-label="abas do Inventário"><a href="/painel/inventario"{{if eq . "equipamentos"}} class="ativa" aria-current="page"{{end}}>Equipamentos</a><a href="/painel/inventario/sem-agente"{{if eq . "sem-agente"}} class="ativa" aria-current="page"{{end}}>Sem o agente</a><a href="/painel/inventario/programas"{{if eq . "programas"}} class="ativa" aria-current="page"{{end}}>Programas instalados</a><a href="/painel/inventario/duplicados"{{if eq . "duplicados"}} class="ativa" aria-current="page"{{end}}>Programas duplicados</a><a href="/painel/inventario/nao-autorizados"{{if eq . "nao-autorizados"}} class="ativa" aria-current="page"{{end}}>Não autorizados</a><a href="/painel/inventario/acesso-remoto"{{if eq . "acesso"}} class="ativa" aria-current="page"{{end}}>Acesso remoto</a></nav>{{end}}

{{define "programas"}}{{template "topo" .}}
<h1>Inventário <span class="muted">› Programas instalados</span></h1>
{{template "inventario-abas" "programas"}}
<nav class="abas" aria-label="sistema operacional">{{range .Tabs}}<a href="{{.Href}}"{{if .Active}} class="ativa" aria-current="page"{{end}}>{{.Label}} <span class="muted">{{.Count}}</span></a>{{end}}</nav>
<div class="card"><div class="card-cab"><h2>Programas no {{.OSLabel}}</h2><span><span class="muted">do inventário atual de cada máquina · calculado {{.At}}</span>{{if .Rows}} <a class="btn" href="{{.CSVHref}}">CSV</a>{{end}}</span></div>
<p class="muted">Cada linha junta as entradas do mesmo programa e fabricante, de qualquer versão ou arquitetura. Clique no programa para ver as versões e as máquinas.{{if .Hidden}} {{if .System}}<a href="{{.SystemHref}}">Esconder os {{.Hidden}} componentes do sistema e atualizações</a>.{{else if eq .OS "linux"}}Aqui estão os que aparecem no menu; os outros {{.Hidden}} pacotes são peças do sistema e ferramentas sem janela: <a href="{{.SystemHref}}">mostrar todos</a>. A busca procura em todos.{{else}}{{.Hidden}} componente(s) do sistema e atualizações ficam fora: <a href="{{.SystemHref}}">mostrar</a>.{{end}}{{end}}</p>
<form class="busca" method="get" action="/painel/inventario/programas"><input type="hidden" name="so" value="{{.OS}}">{{if .System}}<input type="hidden" name="sistema" value="1">{{end}}
<input type="search" name="q" value="{{.Q}}" maxlength="100" placeholder="Programa ou fabricante (chrome, adobe…)" aria-label="buscar programa"><button type="submit">Buscar</button>{{if .Q}} <a href="{{.ClearHref}}">Limpar</a>{{end}}</form>
{{if .Rows}}<div class="tabela"><table><thead><tr><th>Programa</th><th>Fabricante</th><th>Instalações</th><th>Versões</th>{{if ne .OS "linux"}}<th>Remoção</th>{{end}}</tr></thead>
<tbody>{{range .Rows}}<tr><td><a href="{{.Href}}">{{.Name}}</a>{{if .System}} <span class="muted">(sistema)</span>{{end}}{{if .Store}} <span class="muted">· {{.Store}}</span>{{end}}{{if .Package}}<div class="muted nota"><code>{{.Package}}</code></div>{{end}}</td><td>{{.Publisher}}</td><td class="num">{{.Installs}}</td><td class="detalhe"><code>{{.Versions}}</code></td>{{if ne $.OS "linux"}}<td class="muted">{{.Removal}}</td>{{end}}</tr>{{end}}</tbody></table></div>
<nav class="paginas" aria-label="páginas"><span class="muted">{{.Shown}}</span>{{if .Prev}}<a href="{{.Prev}}">‹ anterior</a>{{end}}{{if .Next}}<a href="{{.Next}}">próxima ›</a>{{end}}</nav>
{{else}}<p class="vazio"><strong>Nenhum programa{{if .Q}} com “{{.Q}}”{{end}} no {{.OSLabel}}.</strong>{{if .Q}} <a href="{{.ClearHref}}">Ver todos</a>{{end}}</p>{{end}}
</div>
{{template "fim"}}{{end}}

{{define "programa-instalado"}}{{template "topo" .}}
<p><a href="{{.BackHref}}">← Programas instalados no {{.OSLabel}}</a></p>
{{if .NotFound}}<h1>Programa não encontrado</h1><p class="muted">Ele não está mais no inventário atual de nenhuma máquina do {{.OSLabel}} (a lista é de {{.At}}).</p>
{{else}}<h1>{{.Name}}</h1>
<div class="card"><dl class="dados"><dt>Sistema</dt><dd>{{.OSLabel}}{{if .Store}} · pelo {{.Store}}{{end}}</dd><dt>Fabricante</dt><dd>{{if .Publisher}}{{.Publisher}}{{else}}—{{end}}</dd><dt>Instalações</dt><dd>{{.Installs}}{{if .User}} ({{.User}} por usuário){{end}}{{if .SilentL}} · {{.SilentL}}{{end}}</dd>
<dt>Como aparece no inventário</dt><dd>{{range $i, $n := .Names}}{{if $i}}; {{end}}<code>{{$n}}</code>{{end}}</dd></dl>
<p class="muted">Do inventário atual de cada máquina (calculado {{.At}}).</p></div>
<div class="card"><div class="card-cab"><h2>Versões</h2></div><div class="tabela"><table><thead><tr><th>Versão</th><th>Instalações</th></tr></thead>
<tbody>{{range .Versions}}<tr><td><code>{{.Version}}</code></td><td class="num">{{.Installs}}</td></tr>{{end}}</tbody></table></div></div>
<div class="card"><div class="card-cab"><h2>Máquinas</h2><span><span class="muted">{{.Shown}}</span>{{if .Machines}} <a class="btn" href="{{.CSVHref}}">CSV</a>{{end}}</span></div>
{{if .Machines}}<div class="tabela"><table><thead><tr><th>Máquina</th><th>Versão</th><th>Escopo</th>{{if ne .OS "linux"}}<th>Remoção</th>{{end}}{{if .CanRemove}}<th></th>{{end}}</tr></thead>
<tbody>{{range .Machines}}<tr><td><a href="{{.Href}}">{{if .Hostname}}{{.Hostname}}{{else}}<code>{{.MachineID}}</code>{{end}}</a></td><td><code>{{.Version}}</code></td><td>{{.Scope}}</td>{{if ne $.OS "linux"}}<td class="muted">{{.Removal}}</td>{{end}}{{if $.CanRemove}}<td>{{if .Removable}}<details class="excluir"><summary>Remover</summary><form method="post" action="/painel/maquinas/{{.MachineID}}/software/remover"><input type="hidden" name="nome" value="{{.Name}}"><input type="hidden" name="chave" value="{{.Source}}"><input type="hidden" name="voltar" value="{{$.Self}}"><button class="perigo" type="submit">Remover desta máquina</button></form></details>{{end}}</td>{{end}}</tr>{{end}}</tbody></table></div>
<nav class="paginas" aria-label="páginas">{{if .Prev}}<a href="{{.Prev}}">‹ anterior</a>{{end}}{{if .Next}}<a href="{{.Next}}">próxima ›</a>{{end}}</nav>
{{else}}<p class="muted">Nenhuma máquina com ele agora.</p>{{end}}</div>
{{with .Campaign}}<div class="card" id="campanha"><div class="card-cab"><h2>Campanha de remoção</h2><span class="muted">por prédios e andares</span></div>
<p class="muted">Tira o programa das máquinas do escopo: com piloto, ele primeiro; o resto só recebe quando o piloto termina sem falha e a observação passa. Cada máquina recebe o job na hora em que a etapa dela é liberada, se o inventário mostrar o programa instalado para a máquina toda e {{if eq $.OS "darwin"}}na pasta Aplicativos. Aberto, o programa fecha com aviso; com algo por salvar, nada sai, e o Mac tenta de novo mais tarde{{else}}com desinstalação silenciosa{{end}}. Nada é criado antes da conferência.</p>
<form class="campanha" method="post" action="/painel/campanhas/nova">
<input type="hidden" name="tipo" value="desinstalar"><input type="hidden" name="remover_so" value="{{$.OS}}"><input type="hidden" name="remover_nome" value="{{$.Key}}"><input type="hidden" name="remover_fab" value="{{$.Publisher}}">
<div class="campo"><label for="rc-nome">Nome</label><input id="rc-nome" name="nome" value="{{.Name}}" maxlength="100" required></div>
<fieldset class="campo"><legend>Versões a remover</legend><div class="chips">{{range $.Versions}}<label class="anel"><input type="checkbox" name="versao" value="{{.Version}}" checked> <code>{{.Version}}</code> <span class="muted">· {{.Installs}}</span></label>{{end}}</div>
<small class="muted">todas marcadas: todas as versões, também as que aparecerem depois</small></fieldset>
{{template "campanha-escopo" .Scope}}
<div class="campo"><label for="rc-reenvios">Reenvios automáticos das falhas</label><select id="rc-reenvios" name="reenvios">{{range $n := .Resends}}<option value="{{$n}}" {{if eq $n $.Campaign.Resend}}selected{{end}}>{{if eq $n 0}}nenhum: a primeira falha pausa a campanha{{else}}até {{$n}} vez(es) por máquina{{end}}</option>{{end}}</select></div>
<div class="campo"><label for="rc-observacao">Observação</label><select id="rc-observacao" name="observacao">{{range .Observe}}<option value="{{.Hours}}" {{if .Selected}}selected{{end}}>{{.Label}}</option>{{end}}</select></div>
<fieldset class="campo quando"><legend>Quando</legend>
<label class="opcao"><input type="radio" name="quando" value="horario" checked><span><b>Em horário fixo, todo dia</b>
<small class="linha">às <input type="time" name="hora" value="{{.DailyStart}}" aria-label="hora"> por <select name="duracao" aria-label="duração">{{range .Durations}}<option value="{{.Minutes}}" {{if eq .Minutes $.Campaign.DailyDur}}selected{{end}}>{{.Label}}</option>{{end}}</select></small>
<small>de madrugada, com o programa fechado (fuso {{.TZ}})</small></span></label>
<label class="opcao"><input type="radio" name="quando" value="janela"><span><b>Na janela de cada prédio</b></span></label>
<label class="opcao"><input type="radio" name="quando" value="prazo"><span><b>Já, com prazo de</b>
<select name="prazo" aria-label="prazo">{{range .TTL}}<option value="{{.Hours}}" {{if .Selected}}selected{{end}}>{{.Label}}</option>{{end}}</select></span></label>
</fieldset>
<div class="acoes"><button type="submit">Conferir</button></div>
</form></div>{{end}}{{end}}
{{template "fim"}}{{end}}

{{define "patch-abas"}}<nav class="abas" aria-label="abas de Patch"><a href="/painel/patch?aba=geral"{{if eq . "geral"}} class="ativa" aria-current="page"{{end}}>Visão geral</a><a href="/painel/patch"{{if eq . "so"}} class="ativa" aria-current="page"{{end}}>Sistema operacional</a><a href="/painel/patch?aba=terceiros"{{if eq . "terceiros"}} class="ativa" aria-current="page"{{end}}>Programas de terceiros</a><a href="/painel/patch?aba=fontes"{{if eq . "fontes"}} class="ativa" aria-current="page"{{end}}>Falhas na busca</a></nav>{{end}}

{{/* As telas que andam juntas: o que se manda, o que saiu e a janela de cada prédio. */}}
{{define "automacao-abas"}}<nav class="abas" aria-label="telas ligadas a esta">{{if or (eq . "scripts") (eq . "perguntas")}}<a href="/painel/scripts"{{if eq . "scripts"}} class="ativa" aria-current="page"{{end}}>Pacotes de scripts</a><a href="/painel/perguntas"{{if eq . "perguntas"}} class="ativa" aria-current="page"{{end}}>Perguntas ao parque</a>{{else}}<a href="/painel/campanhas"{{if eq . "campanhas"}} class="ativa" aria-current="page"{{end}}>Campanhas</a><a href="/painel/jobs"{{if eq . "jobs"}} class="ativa" aria-current="page"{{end}}>Execuções</a><a href="/painel/implantacao"{{if eq . "aneis"}} class="ativa" aria-current="page"{{end}}>Prédios e horários</a>{{end}}</nav>{{end}}

{{define "configuracao"}}{{template "topo" .}}
<h1>Configuração</h1>
{{template "settings-navigation" .}}
{{if eq .Tab "integracoes"}}<div class="card"><h2>Trend Vision One</h2><p>Só leitura: o inventário do antivírus (agente de proteção e sensor), as CVEs que a Trend vê em cada dispositivo, com o KB ou o pacote que corrige, e o risco de cada um, cruzados com as máquinas do patchd.</p><a class="btn" href="/painel/visionone?aba=config">Configurar o Vision One</a> <a href="/painel/visionone">Visão geral</a></div>
<div class="card"><h2>Apple Business</h2><p>Inventário e atualização de Macs pelo MDM da Apple, com o agente PatchD como complemento.</p><a class="btn" href="/painel/apple?tab=settings">Configurar Apple Business</a> <a href="/painel/apple">Visão geral</a></div>{{end}}
{{if eq .Tab "saude"}}{{with .Health}}
<div class="card saude-veredito borda-{{.Report.Level}}"><div class="card-cab"><h2>{{.Report.Verdict}}</h2><span class="muted">medindo desde {{.Since}}</span></div>
{{if .Report.Detail}}<p>{{.Report.Detail}}</p>{{end}}
{{if .Report.Advice}}<ol class="saude-recs">{{range .Report.Advice}}<li class="rec rec-{{.Level}}"><span class="rec-tag">{{.LevelText}}</span><div class="rec-corpo"><strong>{{.Resource}}: {{.Title}}</strong><p>{{.Why}}</p><p class="rec-acao"><b>O que fazer:</b> {{.Action}}</p></div></li>{{end}}</ol>{{end}}
{{if or .Report.Capacity .Report.Growth}}<p class="muted">{{.Report.Capacity}}{{if and .Report.Capacity .Report.Growth}} {{end}}{{.Report.Growth}}</p>{{end}}
</div>
<ul class="kpis saude-kpis" aria-label="recursos do servidor">{{range .Report.Gauges}}<li><div class="kpi"><span class="kpi-rot">{{.Resource}} <span class="saude-nivel nivel-{{.Level}}">{{.LevelText}}</span></span><span class="kpi-val">{{.Value}}</span>{{if ge .Pct 0}}<span class="medidor" aria-hidden="true"><span class="medidor-p med-{{.Level}} w{{.Pct}}"></span></span>{{end}}<span class="kpi-sub">{{.Sub}}</span></div></li>{{end}}</ul>
<div class="card"><div class="card-cab"><h2>Ao longo do tempo</h2><span class="muted">{{if .NoHistory}}sem banco: só as 24 horas deste processo{{else}}24 horas por minuto (memória do processo); 7 a 90 dias por hora (banco){{end}}</span></div>
<nav class="abas" aria-label="período">{{range .Periods}}<a href="{{.Href}}"{{if .Active}} class="ativa" aria-current="page"{{end}}>{{.Label}}</a>{{end}}</nav>
<div class="graficos">{{range .Charts}}{{template "perf-grafico" .}}{{end}}</div>
<p class="muted legenda-geral">{{if .Hourly}}Média por hora (a memória da máquina e o tempo de resposta, o pico da hora); a dica mostra também o pico do intervalo.{{else}}Uma medida por minuto; reiniciar o servidor zera as 24 horas (as horas fechadas ficam no banco).{{end}} A linha tracejada é a referência das regras. O tempo de resposta não conta os downloads de arquivo (catálogo, pacotes, versões do agente).</p>
</div>
<div class="card"><div class="card-cab"><h2>Onde o servidor gasta tempo</h2><span class="muted">desde a partida · {{.RoutesAll}} rotas</span></div>
{{if .Routes}}<div class="tabela"><table><thead><tr><th>Rota</th><th class="num">Requisições</th><th class="num">Média</th><th class="num">Maior</th><th class="num">Acima de 1 s</th><th class="num">Erros 5xx</th><th class="num">Do tempo total</th></tr></thead>
<tbody>{{range .Routes}}<tr><td><code>{{.Route}}</code></td><td class="num">{{.Count}}</td><td class="num{{if .Level}} nivel-{{.Level}}{{end}}">{{.Avg}}</td><td class="num">{{.Max}}</td><td class="num">{{.Slow}}</td><td class="num">{{.Errors}}</td><td class="num">{{.Share}}</td></tr>{{end}}</tbody></table></div>
{{else}}<p class="muted">Nenhuma requisição desde a partida.</p>{{end}}</div>
{{if .QueriesNote}}<div class="card" id="consultas"><div class="card-cab"><h2>O que o banco está executando</h2><span class="muted">{{.QueriesNote}}</span></div>
{{if .Queries}}<div class="tabela"><table><thead><tr><th>Consulta (o começo)</th><th class="num">Em execução, em média</th><th class="num">Do total</th><th>Onde mais fica</th></tr></thead>
<tbody>{{range .Queries}}<tr><td class="detalhe"><code>{{.Query}}</code></td><td class="num">{{.Avg}}</td><td class="num">{{.Share}}</td><td>{{.Wait}}</td></tr>{{end}}</tbody></table></div>
<p class="muted">Cada linha é uma consulta do patchd, vista de 5 em 5 segundos. "Em execução, em média" de 1,00 é uma conexão do banco ocupada o tempo todo por ela: as do topo são onde o banco gasta o tempo. Os valores não aparecem (só $1, $2).</p>
{{else}}<p class="muted">Nenhuma consulta foi vista em execução nas amostras: o banco está folgado.</p>{{end}}</div>{{end}}
<div class="duas-col">
{{if .DB}}<div class="card"><div class="card-cab"><h2>Banco</h2><span class="muted">PostgreSQL</span></div>
<dl class="dados">{{range .DB}}<dt>{{.Label}}</dt><dd{{if .Level}} class="nivel-{{.Level}}"{{end}}>{{.Value}}</dd>{{end}}</dl>
{{if .Tables}}<div class="tabela"><table><thead><tr><th>Maiores tabelas</th><th class="num">Tamanho</th></tr></thead><tbody>{{range .Tables}}<tr><td><code>{{.Name}}</code></td><td class="num">{{.Size}}</td></tr>{{end}}</tbody></table></div>{{end}}
</div>{{end}}
<div class="card"><div class="card-cab"><h2>Processo e disco</h2></div>
<dl class="dados">{{range .Process}}<dt>{{.Label}}</dt><dd{{if .Level}} class="nivel-{{.Level}}"{{end}}>{{.Value}}</dd>{{end}}</dl>
{{if .Disks}}<div class="tabela"><table><thead><tr><th>Pasta</th><th class="num">Livre</th><th class="num">Total</th><th class="num">%</th></tr></thead>
<tbody>{{range .Disks}}<tr><td>{{.Name}}<br><code class="muted">{{.Dir}}</code></td>{{if .Note}}<td colspan="3" class="muted">{{.Note}}</td>{{else}}<td class="num">{{.Free}}</td><td class="num">{{.Total}}</td><td class="num{{if .Level}} nivel-{{.Level}}{{end}}">{{.Pct}}</td>{{end}}</tr>{{end}}</tbody></table></div>
{{else}}<p class="muted">Nenhuma pasta de dados configurada (PATCHD_RELEASES_DIR, PATCHD_CONTENT_DIR, PATCHD_REPO_CACHE_DIR).</p>{{end}}
</div>
</div>
{{end}}{{end}}
{{if eq .Tab "telegram"}}{{with .Telegram}}
<div class="card"><div class="card-cab"><h2>Robô de aprovação</h2><span class="muted">{{if .BotOn}}ligado{{else}}desligado{{end}}{{if .ChatOn}} · alertas no canal{{end}}</span></div>
<p class="muted">Pelo Telegram, um admin vinculado aprova correções do sistema, atualizações de terceiros e pedidos do autoatendimento: só na conversa privada com o robô, com confirmação e o código do autenticador (Google Authenticator ou outro TOTP) a cada aprovação. Cada aprovação entra no Histórico de alterações como sua, marcada "via Telegram". O vínculo vale {{.LinkDays}} dias; desfazer aqui corta o acesso na hora.</p>
{{if not .BotOn}}<p class="aviso atencao">Robô desligado: configure <code>PATCHD_TELEGRAM_TOKEN</code> (ou <code>PATCHD_TELEGRAM_TOKEN_FILE</code>) no servidor. O token fica só no servidor e não aparece no painel.</p>{{end}}
{{template "telegram-codigo" .}}
</div>
{{if and .BotOn (not .ChatOn)}}<div class="card" id="canal-telegram"><div class="card-cab"><h2>Canal dos avisos</h2><span class="muted">sem canal</span></div>
<p class="aviso atencao">Sem canal, as aprovações novas, o resumo das pendências e os alertas não saem. Crie o canal (ou grupo) da equipe, ponha o robô como <strong>administrador</strong> e informe o ID (<code>-100…</code>) em Configuração › Parâmetros › Telegram › Canal dos avisos.</p></div>{{end}}
{{with .Channel}}<div class="card" id="canal-telegram"><div class="card-cab"><h2>Canal dos avisos</h2><span class="muted"><code>{{.Target}}</code></span></div>
{{if .Public}}<p class="aviso atencao" role="alert"><strong>Este canal é público.</strong> Qualquer pessoa do Telegram o encontra e lê os nomes dos computadores e o que falta corrigir neles. No Telegram, abra o canal › Editar › Tipo de canal › <strong>Privado</strong>, e informe aqui o ID (<code>-100…</code>) no lugar do <code>@nome</code>.</p>{{end}}
{{if .Failing}}<p class="aviso atencao" role="alert"><strong>O canal não está recebendo.</strong> {{.Hint}}<br><span class="muted">Última falha em {{.ErrAt}}: {{.Err}}</span></p>{{else if .OKAt}}<p class="aviso ok" role="status">Última entrega ao canal em {{.OKAt}}.</p>{{else}}<p class="muted">Nenhuma mensagem mandada ao canal desde que o servidor subiu: use o teste abaixo para conferir.</p>{{end}}
<dl class="resumo"><dt>Avisos</dt><dd>{{if .Kinds}}{{.Kinds}}{{else}}—{{end}}; as aprovações novas (correções graves e versões de terceiros) vão sempre, com o botão Aprovar</dd>
<dt>Resumo das pendências</dt><dd>{{if eq .Digest "desligado"}}desligado{{else}}às {{.Digest}} (no fuso do painel), quando houver o que aprovar{{end}}</dd></dl>
<p class="muted">O canal, os avisos e o horário do resumo ficam em Configuração › Parâmetros › Telegram. O robô tem de ser <strong>administrador</strong> do canal, com permissão de publicar.</p>
<form class="inline" method="post" action="/painel/configuracao/telegram/canal-teste"><button type="submit">Mandar mensagem de teste</button> <span class="muted">Publica uma mensagem no canal agora (fica na auditoria).</span></form>
</div>{{end}}
{{template "telegram-minha-conta" .}}
<div class="card"><div class="card-cab"><h2>Contas vinculadas</h2><span class="muted">{{.Linked}} ativa(s){{if .NeedRelink}} · {{.NeedRelink}} vencida(s){{end}}{{if .NBlocked}} · {{.NBlocked}} bloqueada(s){{end}}</span></div>
{{if .Rows}}<div class="tabela"><table><thead><tr><th>Conta do painel</th><th>Telegram</th><th>Vínculo</th><th>Autenticador</th><th>Desfazer</th></tr></thead><tbody>
{{range .Rows}}<tr><td>{{.Username}} <span class="muted">({{.Source}})</span>{{if .Mine}} <span class="muted">· você</span>{{end}}</td>
<td>{{if .Linked}}{{.Telegram}}{{else if .Pending}}<span class="muted">código esperando</span>{{else}}—{{end}}</td>
<td>{{if .Blocked}}<span class="nivel-atencao">bloqueado: conta {{.Blocked}} no AD desde {{.BlockedAt}}</span><br><span class="muted">volta sozinho quando a conta for reativada</span>{{else if .Linked}}{{if .Expired}}<span class="nivel-atencao">vencido em {{.Expires}}</span>{{else}}desde {{.LinkedAt}}, até {{.Expires}}{{end}}{{else}}—{{end}}</td>
<td>{{if .LockedUntil}}<span class="nivel-atencao">travado até {{.LockedUntil}}</span>{{else if .HasTOTP}}cadastrado{{else}}<span class="muted">sem autenticador</span>{{end}}</td>
<td><form class="inline" method="post" action="/painel/telegram/desvincular"><input type="hidden" name="source" value="{{.Source}}"><input type="hidden" name="usuario" value="{{.Username}}"><button class="perigo" type="submit">Desvincular</button></form></td></tr>{{end}}
</tbody></table></div>{{else}}<p class="muted">Nenhuma conta cadastrou autenticador ou vínculo ainda.</p>{{end}}
</div>
{{end}}{{end}}
{{if eq .Tab "bios"}}{{with .Fleet}}
<div class="card"><div class="card-cab"><h2>Padrão da BIOS</h2></div>
<p class="muted">Três objetivos para a frota inteira, de qualquer marca e modelo: senha de administrador pela guarda, Wake on LAN ligado e boot por USB desligado. A tela mostra quantas máquinas já estão conformes e aplica o que falta em lote, com conferência antes.</p>
<p><a href="/painel/bios/padrao">Abrir o padrão da BIOS →</a> <span class="muted">·</span> <a href="/painel/bios/lote">Senha da BIOS em lote →</a> <span class="muted">·</span> <a href="/painel/bios/versoes">Versões da BIOS →</a></p>
</div>
<div class="card" id="senha-padrao"><div class="card-cab"><h2>Senha padrão da BIOS</h2>{{if .On}}<span class="muted">chave de guarda <code>{{.KeyID}}</code></span>{{end}}</div>
<p class="muted">A senha que as máquinas de um fabricante já têm antes da primeira troca pela guarda (posta à mão ou pelo <code>.bat</code>). Com ela aqui, a primeira troca de cada máquina usa esta senha como a atual, sem digitar máquina por máquina. Fica cifrada para a chave de guarda, não aparece de novo nesta tela e só sai do servidor cifrada para a máquina, no job de troca. Depois da troca, cada máquina passa a ter a própria senha.</p>
{{if not .On}}<p class="aviso atencao">Guarda desligada: o servidor está sem a chave de guarda (<code>PATCHD_BIOS_ESCROW_KEY_FILE</code>; crie com <code>patchd-server bios keygen</code>).</p>{{end}}
<div class="tabela"><table><thead><tr><th>Fabricante</th><th>Senha padrão</th><th>Remover</th></tr></thead><tbody>
{{range .Rows}}<tr><td>{{.Label}}</td><td>{{if .Set}}cadastrada em {{.SetAt}} por {{.SetBy}}{{if .OtherKey}} <span class="nivel-atencao">· fechada com outra chave de guarda (<code>{{.OtherKey}}</code>): cadastre de novo</span>{{end}}{{else}}<span class="muted">não cadastrada</span>{{end}}</td>
<td>{{if .Set}}<form class="inline" method="post" action="/painel/configuracao/bios/senha-padrao/remover"><input type="hidden" name="fabricante" value="{{.Vendor}}"><input name="motivo" required minlength="{{$.Fleet.MinReason}}" maxlength="{{$.Fleet.MaxReason}}" placeholder="motivo" aria-label="motivo da remoção da senha padrão da {{.Label}}"> <button class="perigo" type="submit">Remover</button></form>{{else}}—{{end}}</td></tr>{{end}}
</tbody></table></div>
{{if .On}}<h3>Cadastrar ou trocar</h3><form class="grade" method="post" action="/painel/configuracao/bios/senha-padrao" autocomplete="off">
<label for="padrao-fabricante">Fabricante</label><select id="padrao-fabricante" name="fabricante" required>{{range .Rows}}<option value="{{.Vendor}}"{{if eq .Vendor "lenovo"}} selected{{end}}>{{.Label}}</option>{{end}}</select>
<label for="padrao-senha">Senha padrão</label><input id="padrao-senha" type="password" name="senha" required maxlength="{{.MaxPassword}}" autocomplete="new-password">
<label for="padrao-confirmacao">Confirme a senha</label><input id="padrao-confirmacao" type="password" name="confirmacao" required maxlength="{{.MaxPassword}}" autocomplete="new-password">
<label for="padrao-motivo">Motivo</label><input id="padrao-motivo" name="motivo" required minlength="{{.MinReason}}" maxlength="{{.MaxReason}}" placeholder="chamado, ordem de serviço...">
<span></span><span><button type="submit">Salvar senha padrão</button> <span class="muted">Gravar de novo troca a anterior. Na Lenovo: só letras sem acento, números e símbolos, sem espaço, vírgula ou ponto e vírgula.</span></span>
</form>{{end}}
</div>
{{end}}{{end}}
{{if eq .Tab "descoberta"}}{{with .Discovery}}{{template "descoberta-credencial" .}}{{end}}{{end}}
{{if eq .Tab "localizacoes"}}{{template "localizacoes" .}}{{end}}
{{if eq .Tab "patrimonio"}}{{with .Assets}}
<div class="card"><div class="card-cab"><h2>Localização física</h2><span class="muted">do sistema de patrimônio, para o Inventário</span></div>
<p class="muted">O CSV que o sistema de patrimônio exporta, com o cabeçalho na primeira linha: <code>DEPREDIO</code>, <code>DESALA</code>, <code>UO</code>, <code>TOMBO</code>, <code>DEBEM</code>, <code>DESUBGRUPOBEM</code> (em qualquer ordem; só o <code>TOMBO</code> é obrigatório). Vírgula ou ponto e vírgula; UTF-8 ou o CSV do Excel. Cada importação <strong>substitui</strong> a anterior inteira. A máquina é ligada ao bem pelo nome: os dígitos do hostname, sem os zeros à esquerda, iguais ao tombo (EQ077001 é o tombo 77001; letras antes e depois variam).</p>
<form class="acao" method="post" action="/painel/configuracao/patrimonio" enctype="multipart/form-data"><input type="file" name="arquivo" accept=".csv,text/csv" required aria-label="arquivo CSV do patrimônio"><button type="submit">Importar</button><span class="muted">até {{.MaxMB}} MB</span></form>
</div>
<div class="card"><div class="card-cab"><h2>Ligação com o inventário</h2></div>
<dl class="dados"><dt>Bens no patrimônio</dt><dd>{{.Assets}}{{if .Assets}} <span class="muted">({{.AssetsWithMachine}} com máquina no inventário)</span>{{end}}</dd>
<dt>Máquinas no inventário</dt><dd>{{.Machines}} <span class="muted">({{.Matched}} com tombo ligado)</span></dd></dl>
{{if and .Assets .Unmatched}}<p class="muted">Máquinas sem tombo ligado (o nome não tem um número que esteja no patrimônio):</p>
<p>{{range $i, $m := .Unmatched}}{{if $i}}, {{end}}<a href="/painel/maquinas/{{$m.ID}}">{{$m.Name}}</a>{{end}}{{if .UnmatchedMore}} <span class="muted">e mais {{.UnmatchedMore}}</span>{{end}}</p>{{end}}
</div>
<div class="card"><div class="card-cab"><h2>Importações</h2><span class="muted">as últimas 5</span></div>
{{if .Imports}}<div class="tabela"><table><thead><tr><th>Quando</th><th>Quem</th><th>Arquivo</th><th>Bens</th><th>Sem tombo</th><th>Repetidos</th></tr></thead>
<tbody>{{range .Imports}}<tr><td>{{.At}}</td><td>{{.By}}</td><td>{{.File}}</td><td class="num">{{.Kept}}</td><td class="num">{{.Skipped}}</td><td class="num">{{.Duplicates}}</td></tr>{{end}}</tbody></table></div>
{{else}}<p class="muted">Nenhuma importação ainda.</p>{{end}}</div>
{{end}}{{end}}
{{if eq .Tab "autoatendimento"}}{{with .SelfService}}
{{if .NoManifest}}<p class="aviso atencao">O servidor está sem as regras de terceiros: o autoatendimento depende delas.</p>{{else}}
<div class="card"><div class="card-cab"><h2>O que o usuário pode pedir</h2></div>
<p class="muted">Os pedidos feitos e as recusas ficam em <a href="/painel/autoatendimento">Atendimento › Pedidos de software</a>. Por programa com instalação pelo patchd. Atualizar: quem já tem o programa leva para a versão aprovada mais nova. Instalar: quem não tem instala essa versão. Grupos do AD pelo sAMAccountName (GG-Exemplo ou DOMINIO\GG-Exemplo), separados por vírgula; vazio: qualquer usuário da máquina. O agente confere pelos grupos do token do Windows de quem pede, inclusive os aninhados. A versão vem sempre da aprovação em Patch: a oferta não aprova nada. No Linux não há versão a aprovar: marcar Instalar basta, o programa vem dos repositórios do computador e se atualiza com o sistema. Aprovação da TI (Aula 18.3): cada pedido espera alguém aprovar em Atendimento › Pedidos de software antes de virar job. Desmarcar atualizar e instalar tira o programa da loja.</p>
<form method="post" action="/painel/configuracao/autoatendimento">
<div class="tabela"><table><thead><tr><th aria-label="marcar para o lote"></th><th>Programa</th><th>Aprovada mais nova</th><th>Atualizar</th><th>Instalar</th><th>Aprovação da TI</th><th>Grupos do AD</th><th>Categoria na loja</th><th>Última mudança</th></tr></thead>
<tbody>{{$cats := .Categories}}{{range .Rows}}<tr{{if .Problem}} class="ss-erro"{{end}}><td><input type="checkbox" name="sel" value="{{.AppID}}" aria-label="marcar {{.Name}} para o lote" {{if .Selected}}checked{{end}}><input type="hidden" name="apps" value="{{.AppID}}"></td>
<td>{{.Name}} <span class="muted"><code>{{.AppID}}</code> · {{.Systems}}</span></td><td><code>{{.Approved}}</code></td>
<td><input type="checkbox" name="atualizar.{{.AppID}}" value="1" aria-label="atualizar {{.Name}}" {{if .CanUpdate}}checked{{end}}></td>
<td><input type="checkbox" name="instalar.{{.AppID}}" value="1" aria-label="instalar {{.Name}}" {{if .CanInstall}}checked{{end}}></td>
<td><input type="checkbox" name="aprovacao.{{.AppID}}" value="1" aria-label="aprovação da TI para {{.Name}}" {{if .NeedsApproval}}checked{{end}}></td>
<td><input type="text" name="grupos.{{.AppID}}" maxlength="2000" value="{{.Groups}}" placeholder="qualquer usuário" aria-label="grupos de {{.Name}}">{{if .Problem}}<div class="ss-erro-msg">{{.Problem}}</div>{{end}}</td>
<td>{{$cat := .Category}}<select name="categoria.{{.AppID}}" aria-label="categoria de {{.Name}} na loja"><option value="">automática: {{.AutoCategory}}</option>{{range $cats}}<option value="{{.ID}}"{{if eq .ID $cat}} selected{{end}}>{{.Label}}</option>{{end}}</select></td>
<td class="muted">{{if .Active}}{{.Updated}}{{else}}fora da loja{{end}}</td></tr>{{end}}</tbody></table></div>
<div class="ss-salvar"><button type="submit" name="modo" value="salvar">Salvar alterações</button><span class="muted">grava só as linhas que mudaram</span></div>
<fieldset class="ss-lote"><legend>Em lote</legend>
<label>Aplicar a <select name="lote_alvo"><option value="marcados">os marcados</option><option value="todos">todos os programas</option></select></label>
<label>Atualizar <select name="lote_atualizar"><option value="">manter</option><option value="1">sim</option><option value="0">não</option></select></label>
<label>Instalar <select name="lote_instalar"><option value="">manter</option><option value="1">sim</option><option value="0">não</option></select></label>
<label>Aprovação da TI <select name="lote_aprovacao"><option value="">manter</option><option value="1">sim</option><option value="0">não</option></select></label>
<label>Categoria <select name="lote_categoria"><option value="">manter</option><option value="auto">automática</option>{{range .Categories}}<option value="{{.ID}}">{{.Label}}</option>{{end}}</select></label>
<label>Grupos <select name="lote_grupos_modo"><option value="">manter</option><option value="trocar">trocar por</option></select></label><input type="text" name="lote_grupos" maxlength="2000" placeholder="vazio: qualquer usuário" aria-label="grupos para o lote">
<button class="sec" type="submit" name="modo" value="lote">Aplicar</button>
<span class="muted">vale por cima do que está na tela; o que não estiver em "manter" substitui</span></fieldset>
</form></div>
<div class="card"><div class="card-cab"><h2>Prévia da loja</h2></div>
<p class="muted">O que um usuário destes grupos veria nesta máquina agora, com o último inventário dela. Na Central do usuário, os grupos vêm do AD.</p>
<form class="busca" method="get" action="/painel/configuracao"><input type="hidden" name="aba" value="autoatendimento">
<input type="search" name="maquina" maxlength="100" value="{{.Machine}}" placeholder="máquina Windows ou Linux: nome ou ID" aria-label="máquina Windows ou Linux: nome ou ID">
<input type="text" name="grupos" maxlength="2000" value="{{.Groups}}" placeholder="grupos do usuário, separados por vírgula" aria-label="grupos do usuário">
<button type="submit">Ver a loja</button></form>
{{if .Note}}<p class="aviso atencao">{{.Note}}</p>{{end}}
{{if .Ran}}{{if .Items}}<div class="tabela"><table><thead><tr><th>Programa</th><th>Instalado</th><th>Ação</th><th>Versão</th><th>Observação</th></tr></thead>
<tbody>{{range .Items}}<tr><td>{{.Name}}</td><td>{{if .Installed}}<code>{{.Installed}}</code>{{else}}—{{end}}</td><td>{{.Label}}</td><td>{{if .Target}}<code>{{.Target}}</code>{{else}}—{{end}}</td><td class="muted">{{.Reason}}</td></tr>{{end}}</tbody></table></div>
{{else}}<p class="muted">A loja está vazia para estes grupos nesta máquina.</p>{{end}}{{end}}
</div>{{end}}
{{end}}{{end}}
{{if eq .Tab "auditoria"}}{{with .Audit}}
<div class="card"><div class="card-cab"><h2>Trilha de auditoria</h2><span class="grupo-btn"><a class="btn" href="/painel/terminal">Comandos do terminal</a> <a class="btn" href="{{.CSV}}">CSV</a></span></div>
<p class="muted">Logins, ações pelo painel, pedidos do autoatendimento, comandos no terminal (origem "linha de comando") e exportações, do mais novo para o mais antigo. Só se acrescenta: nada aqui se edita; os eventos além do prazo da retenção saem, e a limpeza fica registrada aqui. O request_id liga cada evento à linha do log do servidor.</p>
<div id="integridade">{{with .Integrity}}{{if .OK}}<p class="aviso ok" role="status">Trilha íntegra: {{.Chained}} evento(s) encadeado(s), do {{.FirstID}} ao {{.LastID}}{{if .Legacy}} ({{.Legacy}} anterior(es) ao encadeamento, sem hash){{end}}. Último hash: <code>{{.LastHash}}</code> — compare com a âncora do log do servidor ("auditoria: âncora") para saber se nada foi apagado do fim.</p>
{{else}}<p class="aviso erro" role="alert">Trilha QUEBRADA no evento {{.BrokenID}}: {{.Problem}}. {{.Chained}} evento(s) conferido(s). Guarde esta tela e o log do servidor; veja docs/operacao.md, "Auditoria à prova de adulteração".</p>{{end}}{{end}}
{{if .Admin}}<form class="acao" method="post" action="/painel/configuracao/auditoria/conferir"><button class="sec" type="submit">Conferir a integridade</button> <span class="muted">cada evento leva o hash do anterior: apagar ou alterar um evento quebra a corrente</span></form>{{end}}</div>
{{if .Admin}}{{template "siem" .SIEM}}{{end}}
<form class="busca" method="get" action="/painel/configuracao"><input type="hidden" name="aba" value="auditoria">
<input type="search" name="usuario" value="{{.Q.User}}" maxlength="64" placeholder="Usuário (exato)" aria-label="usuário">
<select name="acao" aria-label="ação"><option value="">Todas as ações</option><optgroup label="Grupos">{{range .Groups}}<option value="{{.Value}}" {{if .Selected}}selected{{end}}>{{.Label}}</option>{{end}}</optgroup><optgroup label="Ações">{{range .Actions}}<option value="{{.Value}}" {{if .Selected}}selected{{end}}>{{.Label}}</option>{{end}}</optgroup></select>
<select name="periodo" aria-label="período">{{range .Periods}}<option value="{{.Value}}" {{if .Selected}}selected{{end}}>{{.Label}}</option>{{end}}</select>
<button type="submit">Filtrar</button></form>
{{if .Rows}}<div class="tabela"><table><thead><tr><th>Quando</th><th>Usuário</th><th>Origem</th><th>Ação</th><th>Alvo</th><th>Detalhe</th><th>De onde</th><th>Request ID</th></tr></thead>
<tbody>{{range .Rows}}<tr><td class="nowrap">{{.When}}</td><td><code>{{.User}}</code></td><td>{{.Source}}</td><td>{{if .Denied}}<span class="expl">{{.Action}}</span>{{else}}{{.Action}}{{end}}</td><td><code>{{.Target}}</code></td><td>{{.Detail}}</td><td><code>{{.Remote}}</code></td><td><code>{{.RequestID}}</code></td></tr>{{end}}</tbody></table></div>
<nav class="paginas" aria-label="páginas">{{if .First}}<a href="{{.First}}">« mais novos</a>{{end}}{{if .Next}}<a href="{{.Next}}">mais antigos ›</a>{{end}}</nav>
{{else}}<p class="muted">Nenhum evento com esse filtro.</p>{{end}}</div>
{{end}}{{end}}
{{if eq .Tab "parametros"}}{{template "parametros" .}}{{end}}
{{if eq .Tab "sistema"}}{{template "settings-start" .}}<details class="settings-diagnostics"{{if .DiagnosticsAttention}} open{{end}}><summary>Diagnóstico e versão do servidor{{if .DiagnosticsAttention}} <span class="estado faltando">Requer atenção</span>{{end}}</summary><div class="card"><div class="card-cab"><h2>Servidor</h2><span class="muted">só leitura: o que muda pela tela fica em Parâmetros; o resto, no ambiente (.env) e nos arquivos de segredo</span></div>
<dl class="dados">{{range .System}}<dt>{{.Label}}</dt><dd{{if .Level}} class="nivel-{{.Level}}"{{end}}>{{.Value}}</dd>{{end}}</dl>
{{if .NotifyOn}}<form class="lote" method="post" action="/painel/configuracao/notificacoes/teste"><button class="sec" type="submit">Mandar e-mail de teste</button> <span class="muted">uma mensagem para a lista de PATCHD_NOTIFY_TO; fica na auditoria</span></form>{{end}}</div></details>
{{with .WinCache}}<div class="card" id="cache-windows"><div class="card-cab"><h2>Cache do Windows Update</h2><span class="muted">{{.Files}} pacote(s) · {{.Size}}</span></div>
<dl class="dados"><dt>Situação</dt><dd>{{.Mode}} <a href="/painel/configuracao?aba=parametros">(Parâmetros)</a></dd><dt>Pasta</dt><dd><code>{{.Dir}}</code></dd>{{if .Days}}<dt>Limpeza</dt><dd>sai o pacote que nenhuma máquina pediu em {{.Days}} dias</dd>{{end}}
<dt>Baixar da Microsoft</dt><dd>{{if .Hours}}só das {{.Hours}}{{if .Opens}} · fechado agora, abre em {{.Opens}}{{else}} · aberto agora{{end}}{{else}}a qualquer hora, quando a primeira máquina pede{{end}} <a href="/painel/configuracao?aba=parametros">(Parâmetros)</a></dd></dl>
<p class="muted">O servidor baixa cada pacote da Microsoft uma vez e entrega às máquinas pela rede interna, a qualquer hora. Uma atualização cumulativa tem de centenas de MB a alguns GB por versão do Windows.{{if .Hours}} Com o horário, o pacote que uma máquina pede fora dele fica na fila e é baixado quando o horário abre; a máquina tenta de novo depois.{{end}}</p>
{{if .Queued}}<h3>Na fila para baixar da Microsoft</h3><div class="tabela"><table><thead><tr><th>Pacote</th><th>Pedido em</th></tr></thead><tbody>{{range .Queued}}<tr><td><code>{{.Name}}</code></td><td>{{.When}}</td></tr>{{end}}</tbody></table></div>{{end}}
{{if .Fetching}}<h3>Baixando agora</h3><div class="tabela"><table><thead><tr><th>Pacote</th><th>Progresso</th></tr></thead><tbody>{{range .Fetching}}<tr><td><code>{{.Name}}</code></td><td>{{.Progress}}</td></tr>{{end}}</tbody></table></div>{{end}}
{{if .Recent}}<h3>Usados por último</h3><div class="tabela"><table><thead><tr><th>Pacote</th><th class="num">Tamanho</th><th>Último pedido</th></tr></thead><tbody>{{range .Recent}}<tr><td><code>{{.Name}}</code></td><td class="num">{{.Size}}</td><td>{{.When}}</td></tr>{{end}}</tbody></table></div>{{if .More}}<p class="muted">e mais {{.More}} pacote(s).</p>{{end}}
{{else if not (or .Fetching .Queued)}}<p class="muted">Nenhum pacote ainda: o primeiro chega quando uma máquina instalar uma atualização pelo cache.</p>{{end}}
</div>{{end}}
{{with .Appearance}}<div class="card"><div class="card-cab"><h2>Aparência</h2><span class="muted">o logotipo do menu lateral e da tela de login</span></div>
<div class="logo-linha"><div class="logo-previa">{{if .URL}}<img src="{{.URL}}" alt="logotipo atual">{{else}}<span class="escudo">` + shieldSVG + `</span>{{end}}</div>
<div class="logo-acoes">{{if .URL}}<p>{{.Type}} · {{.KB}} KB · enviado por {{.UpdatedBy}} em {{.UpdatedAt}}</p>{{else}}<p class="muted">Sem logotipo: o painel usa o ícone padrão.</p>{{end}}
<form class="acao" method="post" enctype="multipart/form-data" action="/painel/configuracao/aparencia/logo"><input type="hidden" name="op" value="enviar"><input type="file" name="arquivo" accept="image/png,image/jpeg" required aria-label="arquivo do logotipo"><button type="submit">{{if .URL}}Trocar{{else}}Enviar{{end}}</button></form>
{{if .URL}}<form class="acao" method="post" enctype="multipart/form-data" action="/painel/configuracao/aparencia/logo"><input type="hidden" name="op" value="remover"><button class="perigo" type="submit">Remover o logotipo</button></form>{{end}}
<p class="muted nota">PNG ou JPEG, até {{.MaxKB}} KB e {{.MaxSide}}×{{.MaxSide}} pixels. Quadrado (ou quase) e com fundo transparente fica melhor sobre o azul da barra. O servidor confere o conteúdo, não o nome do arquivo, e a troca fica na auditoria.</p></div></div></div>{{end}}{{end}}
{{if eq .Tab "agente"}}<div class="card"><div class="card-cab"><h2>Instalar em computadores</h2><span class="muted">{{if .Version}}agente {{.Version}} · {{end}}um arquivo só por sistema</span></div>
<p>Crie um token e baixe, na página que abre, o instalador do sistema: Windows (.msi), Mac (.pkg) ou Linux (.deb e .rpm). O endereço do servidor, a CA e o token já vão dentro.</p>{{if not .Files}}<p class="aviso">Ainda não há instaladores. {{.FilesNote}}</p>{{end}}
<form class="grade" method="post" action="/painel/configuracao/agente/token">
<label for="nota">Descrição</label><input id="nota" name="nota" maxlength="{{.MaxNote}}" placeholder="ex.: notebooks da diretoria, outubro">
<label for="validade">Validade</label><select id="validade" name="validade">{{range .TTLs}}<option value="{{.Hours}}" {{if .Selected}}selected{{end}}>{{.Label}}</option>{{end}}</select>
<label for="usos">Máquinas</label><input id="usos" name="usos" type="number" min="0" max="{{.MaxUses}}" value="1">
<span></span><span><button type="submit">Criar token</button> <span class="muted">Os instaladores ficam na página do token: clique nele, na lista abaixo, para baixar de novo. Máquinas: 0 permite usos ilimitados. {{if .Relay}}Ele vale dentro da rede e fora dela, pelo relé: enquanto valer, quem tiver o instalador registra um computador de qualquer lugar. {{end}}Para uma GPO: 30 dias e Máquinas 0; perto de vencer, o patchd avisa, e renovar não troca o arquivo.</span></span>
</form></div>
{{template "recusados" .}}
<div class="card"><div class="card-cab"><h2>Tokens de registro</h2><span class="muted">os mesmos do patchd-server token</span></div>
{{if .Tokens}}<div class="tabela"><table><thead><tr><th>ID</th><th>Descrição</th><th>Criado</th><th>Vence</th><th>Usos</th><th>Estado</th><th></th></tr></thead>
<tbody>{{range .Tokens}}<tr><td class="num"><a href="/painel/configuracao/agente/token/{{.ID}}">{{.ID}}</a></td><td><a href="/painel/configuracao/agente/token/{{.ID}}">{{.Note}}</a></td><td>{{.Created}}</td><td>{{.Expires}}</td><td class="num">{{.Uses}} de {{if .MaxUses}}{{.MaxUses}}{{else}}ilimitados{{end}}{{with .LastUse}}<br><small class="muted">último {{.}}</small>{{end}}</td><td>{{.Status}}{{with .Soon}} · <span class="v-laranja">{{.}}</span>{{end}}</td>
<td>{{if .CanRevoke}}<form class="inline" method="post" action="/painel/configuracao/agente/token/{{.ID}}/revogar"><button class="perigo" type="submit">Revogar</button></form>{{end}}</td></tr>
{{with .Renew}}<tr class="renovar"><td></td><td colspan="6"><details><summary>Renovar o token {{.ID}}</summary>{{template "renovar-token" .}}</details></td></tr>{{end}}{{end}}</tbody></table></div>
<p class="muted">Renovar dá prazo e quantidade novos ao mesmo token: o instalador que já foi distribuído continua servindo. O revogado não volta.</p>
{{else}}<p class="vazio"><strong>Nenhum token criado.</strong> Crie um acima para registrar o primeiro agente: os instaladores ficam na página dele.</p>{{end}}
{{with .OrderTokens}}<p class="muted">Fora desta lista, {{if eq . 1}}um token de pen drive{{else}}{{.}} tokens de pen drives{{end}} de instalação: cada um vale para um computador só, e fica na ficha dele, em <a href="/painel/provisionamento">Provisionamento</a>.</p>{{end}}</div>
<details class="settings-diagnostics"><summary>Arquivos separados, para quem monta o próprio pacote</summary>
<div class="card"><div class="card-cab"><h2>Executáveis{{if .Version}} da versão {{.Version}}{{end}}</h2><span class="muted">a versão publicada, a mesma que os agentes recebem na atualização</span></div>
{{if .Files}}<div class="tabela"><table><thead><tr><th>Sistema</th><th>Arquitetura</th><th>Arquivo</th><th>Tamanho</th><th>SHA-256</th></tr></thead>
<tbody>{{range .Files}}<tr><td>{{.OS}}</td><td>{{.Arch}}</td><td><a href="{{.Href}}"><code>{{.Name}}</code></a></td><td class="num">{{.Size}}</td><td><code>{{.SHA}}…</code></td></tr>{{end}}</tbody></table></div>
{{else}}<p class="muted">{{.FilesNote}}</p>{{end}}</div>
<div class="card"><div class="card-cab"><h2>CA do servidor</h2></div>
{{if .CA}}<p><a class="btn" href="/painel/configuracao/agente/ca.crt">Baixar ca.crt</a> <span class="muted">SHA-256 <code>{{.CASHA}}…</code>. As máquinas confiam só nela para falar com o servidor (-ca-file).</span></p>
{{else}}<p class="muted">Sem PATCHD_AGENT_CA_FILE: o comando de instalação sai sem -ca-file e o agente usa as CAs do sistema. Para uma CA interna, aponte PATCHD_AGENT_CA_FILE para o PEM dela.</p>{{end}}</div></details>{{end}}
{{if eq .Tab "acesso"}}{{with .Access}}
<div class="card"><div class="card-cab"><h2>Sessões abertas</h2><span class="muted">tirar alguém de um grupo do AD ou do RHBK não derruba a sessão que já está aberta: encerre aqui</span></div>
{{if .Sessions}}<div class="tabela"><table><thead><tr><th>Usuário</th><th>Origem</th><th>Perfil</th><th>Entrou</th><th>Último uso</th><th>Vence</th><th></th></tr></thead>
<tbody>{{range .Sessions}}<tr><td>{{if .Name}}{{.Name}} · {{end}}<code>{{.User}}</code>{{if .Current}} <span class="muted">(esta sessão)</span>{{end}}</td><td>{{.Source}}</td><td>{{.Role}}</td><td>{{.Created}}</td><td>{{.Seen}}</td><td>{{.Expires}}</td>
<td>{{if not .Current}}<form class="inline" method="post" action="/painel/configuracao/acesso/sessoes/{{.ID}}/encerrar"><button class="perigo" type="submit">Encerrar</button></form>{{end}}</td></tr>{{end}}</tbody></table></div>
{{if .SessUsers}}<form class="lote" method="post" action="/painel/configuracao/acesso/sessoes/usuario"><label>Encerrar todas as sessões de <select name="usuario">{{range .SessUsers}}<option value="{{.User}}">{{if .Name}}{{.Name}} ({{.User}}){{else}}{{.User}}{{end}}</option>{{end}}</select></label><button class="perigo" type="submit">Encerrar todas</button></form>{{end}}
{{else}}<p class="muted">Nenhuma sessão aberta.</p>{{end}}</div>
<div class="card"><div class="card-cab"><h2>Login pelo AD (LDAPS)</h2><span class="muted">{{if .AD}}ligado{{else}}desligado{{end}} · os valores ficam só no .env (não aparecem aqui nem no log)</span></div>
{{if .AD}}<dl class="dados">{{range .AD.Vars}}<dt><code>{{.Name}}</code></dt><dd>{{if .Set}}definida{{else}}vazia{{end}}{{if .Note}} <span class="muted">· {{.Note}}</span>{{end}}</dd>{{end}}</dl>
<h3>Testar um login</h3>
<form class="grade" method="post" action="/painel/configuracao/acesso/testar-ad" autocomplete="off">
<label for="usuario">Usuário</label><input id="usuario" name="usuario" required maxlength="64" placeholder="usuário da rede, sem o domínio" autocomplete="off">
<label for="senha">Senha</label><input id="senha" name="senha" type="password" required maxlength="1024" autocomplete="new-password">
<span></span><span><button type="submit">Testar</button> <span class="muted">Confere a conexão LDAPS, a senha e os grupos, como o patchd-server ad check. Não abre sessão; a senha não vai para o log.</span></span>
</form>
{{with .ADResult}}<h3>Resultado para {{.User}}</h3><dl class="dados">{{range .Lines}}<dt>{{.Label}}</dt><dd{{if .Level}} class="nivel-{{.Level}}"{{end}}>{{.Value}}</dd>{{end}}</dl>{{end}}
{{with .Accounts}}<h3 id="contas-ad">Contas desativadas no AD</h3>
{{if .On}}<p class="muted">A cada {{.Minutes}} minutos o servidor pergunta ao AD como estão as contas com Telegram vinculado ou sessão aberta. Desativada ou vencida: o robô para de atender e o painel encerra a sessão. Reativada: volta sozinha, com o mesmo vínculo e o mesmo autenticador.</p>
{{if .Err}}<p class="aviso atencao" role="alert"><strong>A conferência está falhando.</strong> {{.Err}}. Quem for desativado agora continua com o robô até ela voltar{{if .OKAt}} (a última que deu certo foi em {{.OKAt}}){{end}}.</p>{{else if .OKAt}}<p class="aviso ok" role="status">Última conferência em {{.OKAt}}: {{.N}} conta(s).</p>{{else}}<p class="muted">Ainda sem conferência desde que o servidor subiu.</p>{{end}}
{{if .Hidden}}<p class="aviso atencao">A conta de leitura não enxerga a situação de: {{.Hidden}}. Dê a ela a leitura de <code>userAccountControl</code> e <code>accountExpires</code> nessas contas; sem isso, elas não são bloqueadas.</p>{{end}}
{{if .Missing}}<p class="muted">Não achadas no AD pela conta de leitura, e por isso não bloqueadas: {{.Missing}}.</p>{{end}}
<form class="acao" method="post" action="/painel/configuracao/acesso/conferir-contas"><button class="sec" type="submit">Conferir agora</button> <span class="muted">Use depois de reativar alguém, para não esperar.</span></form>
{{else}}<p class="muted">Desligada: hoje, quem é desativado no AD não entra mais no painel, mas continua com o robô do Telegram até alguém desvincular. Para ligar: uma conta comum do domínio, só para leitura, em Configuração › Parâmetros › Acesso › Conta de leitura do AD, e a senha dela em <code>deploy/secrets/ldap_service_password</code>. O passo a passo está em docs/contas-desativadas.md.</p>{{end}}{{end}}
{{else}}<p class="muted">Sem PATCHD_LDAP_HOST. Para ligar, defina as PATCHD_LDAP_* no .env e reinicie o servidor.</p>{{end}}</div>
<div class="card"><div class="card-cab"><h2>Login pelo RHBK (OIDC)</h2><span class="muted">{{if .OIDC}}ligado{{else}}desligado{{end}}</span></div>
{{with .OIDC}}<dl class="dados"><dt>Emissor</dt><dd><code>{{.Issuer}}</code></dd><dt>Cliente</dt><dd><code>{{.ClientID}}</code> <span class="muted">· o segredo vem de arquivo</span></dd>
<dt>Claim dos grupos</dt><dd><code>{{.Claim}}</code></dd><dt>Papel admin</dt><dd><code>{{.AdminRole}}</code></dd><dt>Papel leitura</dt><dd><code>{{.ReadRole}}</code></dd></dl>
<form class="acao" method="post" action="/painel/configuracao/acesso/testar-oidc"><button class="sec" type="submit">Testar a descoberta</button></form>{{end}}
{{if .OIDCResult}}<p class="aviso {{if .OIDCOK}}ok{{else}}erro{{end}}">{{.OIDCResult}}</p>{{end}}
{{if not .OIDC}}<p class="muted">Sem PATCHD_OIDC_ISSUER. Para ligar, defina as PATCHD_OIDC_* no .env (o segredo do cliente por arquivo) e reinicie o servidor.</p>{{end}}</div>
<div class="card"><div class="card-cab"><h2>Usuários locais</h2><span class="muted">{{.Local}}</span></div>
{{if .Users}}<div class="tabela"><table><thead><tr><th>Usuário</th><th>Perfil</th><th>Criado</th><th></th></tr></thead>
<tbody>{{range .Users}}<tr><td><code>{{.Name}}</code>{{if .Self}} <span class="muted">(você)</span>{{end}}</td><td>{{.Role}}</td><td>{{.Created}}</td>
<td>{{if not .Self}}<form class="inline" method="post" action="/painel/configuracao/acesso/usuarios/{{.Name}}/senha"><button class="sec" type="submit">Nova senha</button></form>
{{if not .Last}}<form class="inline" method="post" action="/painel/configuracao/acesso/usuarios/{{.Name}}/remover"><button class="perigo" type="submit">Remover</button></form>{{else}}<span class="muted">único admin local</span>{{end}}{{end}}</td></tr>{{end}}</tbody></table></div>
{{else}}<p class="aviso atencao">Nenhum usuário local: {{if .AD}}se o AD cair, ninguém entra no painel{{else}}sem AD, ninguém entra pelo formulário de senha{{end}}. Crie ao menos um admin local.</p>{{end}}
<h3>Novo usuário local</h3>
<form class="grade" method="post" action="/painel/configuracao/acesso/usuarios">
<label for="nome">Nome</label><input id="nome" name="nome" required maxlength="64" placeholder="ex.: contingencia.seat">
<span>Perfil</span><span><label><input type="radio" name="perfil" value="admin"> admin</label> <label><input type="radio" name="perfil" value="atendimento"> atendimento (N1)</label> <label><input type="radio" name="perfil" value="leitura" checked> leitura</label></span>
<span></span><span><button type="submit">Criar</button> <span class="muted">A senha é gerada pelo servidor e aparece uma única vez.</span></span>
</form></div>
{{end}}{{end}}
{{template "fim"}}{{end}}

{{define "senha-local"}}{{template "topo" .}}
<p><a href="/painel/configuracao?aba=acesso">← Configuração › Acesso</a></p>
<h1>{{if .Created}}Usuário local criado{{else}}Nova senha{{end}}: {{.User}}</h1>
<p class="aviso atencao">Guarde agora: a senha não será mostrada de novo.{{if not .Created}} As sessões locais desse usuário foram encerradas.{{end}} Perfil: {{.Role}}.</p>
<div class="card"><div class="card-cab"><h2>Senha</h2></div><pre class="comando">{{.Password}}</pre></div>
<p class="muted">Entregue a senha por um canal separado do nome do usuário. Para trocar de novo, use "Nova senha" em Configuração › Acesso ou o patchd-server user password.</p>
{{template "fim"}}{{end}}

{{define "token-criado"}}{{template "topo" .}}
<p><a href="/painel/configuracao?aba=agente">← Configuração › Agente</a></p>
<h1>Token de registro {{.ID}}</h1>
<p class="aviso atencao">Os instaladores levam o token dentro. Para baixar outra hora, clique no token em Configuração › Agente; só o valor escrito, no fim desta página, não aparece de novo. Validade: {{.Expires}}, para {{if .Uses}}{{.Uses}} máquina(s){{else}}usos ilimitados{{end}}{{if .Note}} ({{.Note}}){{end}}.</p>
{{with .Relay}}<p class="muted">Vale dentro da rede e fora dela: o agente tenta o servidor direto e, sem resposta, o relé ({{.}}). Os instaladores já levam os dois endereços.</p>
{{end}}<div class="card" id="windows"><div class="card-cab"><h2>Windows</h2>{{if .Version}}<span class="muted">patchd-agent {{.Version}}</span>{{end}}</div>{{template "instalador-windows" .Windows}}
<details{{if .Windows.Problem}} open{{end}}><summary>Pelo PowerShell, com os arquivos separados</summary><p class="muted">Na pasta com o executável{{if .CA}} e o ca.crt{{end}}, baixados em Configuração › Agente.</p><pre class="comando">{{.WinCommand}}</pre></details></div>
<div class="card" id="linux"><div class="card-cab"><h2>Linux</h2></div>{{template "instalador-linux" .Linux}}
<details{{if .Linux.Problem}} open{{end}}><summary>Pelo terminal, com os arquivos separados</summary><p class="muted">Na pasta com o agente{{if .CA}} e o ca.crt{{end}}, baixados em Configuração › Agente.</p><pre class="comando">{{.LinCommand}}</pre></details></div>
{{template "instalador-mac" .Mac}}
<div class="card"><div class="card-cab"><h2>Token</h2><span class="muted">só para quem instala por outro meio: os instaladores já o levam</span></div><pre class="comando">{{.Token}}</pre></div>
<p class="muted">Instalar de novo na mesma máquina não gasta outro uso do token. Nos comandos, ele vai num arquivo temporário, apagado em seguida: na linha de comando, ficaria no histórico e na lista de processos.</p>
{{template "fim"}}{{end}}

{{define "patch-geral"}}{{template "topo" .}}
<h1>Atualizações <span class="muted">› Visão geral</span></h1>
{{template "patch-abas" "geral"}}
{{if .Unavailable}}<p class="aviso erro">{{.Unavailable}}</p>{{else}}
{{if .FleetSize}}<div class="card conformidade"><div class="card-cab"><h2>Conformidade do parque</h2></div>
<div class="conf-corpo"><a class="conf-num" href="/painel/parque?estado=em_dia"><span class="hero">{{.FleetPct}}%</span><span class="muted">em dia · {{.FleetOK}} de {{.FleetSize}} máquinas</span></a>
<div class="conf-barra">{{template "segbar" .Fleet}}{{template "estados-legenda"}}</div></div></div>{{end}}
<ul class="kpis">{{range .KPIs}}<li><a class="kpi" href="{{.Href}}"><span class="kpi-rot">{{.Label}}</span><span class="kpi-val {{cor .Color .Value}}">{{.Value}}</span><span class="kpi-sub">{{.Sub}}</span></a></li>{{end}}</ul>
<div class="card"><div class="card-cab"><h2>Precisa de atenção</h2><span class="muted">avaliado em {{.EvaluatedAt}}</span></div>
{{if or .Badges.Sources .Badges.ThirdParty}}<div class="grupo-btn patch-atalhos">
{{with .Badges.Sources}}<a class="btn" href="/painel/patch?aba=fontes">Falhas na busca · {{.}} {{if eq . 1}}computador{{else}}computadores{{end}}</a>{{end}}
{{with .Badges.ThirdParty}}<a class="btn" href="{{instaladoresPendentes}}">Instaladores pendentes · {{.}} {{if eq . 1}}programa{{else}}programas{{end}}</a>{{end}}
</div>{{end}}
{{if .Attention}}<ul class="atencao-lista">{{range .Attention}}<li class="{{.Level}}"><a href="{{.Href}}">{{.Text}}</a></li>{{end}}</ul>
{{else if not (or .Badges.Sources .Badges.ThirdParty)}}<p class="muted">Nada pede atenção agora.</p>{{end}}</div>
<div class="duas-col">
<div class="card"><div class="card-cab"><h2>Por prédio</h2><a class="muted" href="/painel/implantacao">Prédios e horários</a></div>
{{if .Buildings}}<ul class="seg-linhas empilhada">{{range .Buildings}}<li><span class="seg-nome">{{.Building}}<small>{{.Machines}} máquina(s)</small></span>{{template "segbar" .Bar}}<span class="seg-fim">{{.Pct}}% em dia</span></li>{{end}}</ul>
{{template "estados-legenda"}}<details class="tabela-grafico"><summary>Ver em tabela</summary><div class="tabela"><table><thead><tr><th>Prédio</th><th>Máquinas</th><th>Em dia</th><th>Faltando</th><th>Reinício</th><th>Sem contato</th><th>Outros</th><th>% em dia</th></tr></thead>
<tbody>{{range .Buildings}}<tr><td>{{.Building}}</td><td class="num">{{.Machines}}</td><td class="num">{{.OK}}</td><td class="num">{{.Missing}}</td><td class="num">{{.Reboot}}</td><td class="num">{{.Stale}}</td><td class="num">{{.NA}}</td>
<td class="nowrap"><span class="barra" title="{{.Pct}}% em dia"><span class="w{{.Pct}}"></span></span> <span class="muted">{{.Pct}}%</span></td></tr>{{end}}</tbody></table></div>
</details>
{{else}}<p class="muted">Nenhuma máquina avaliada.</p>{{end}}</div>
<div class="card"><div class="card-cab"><h2>Por sistema</h2></div>
{{if .Systems}}<ul class="seg-linhas empilhada">{{range .Systems}}<li><span class="seg-nome">{{.OS}}<small>{{.Machines}} máquina(s){{if .Pending}} · {{.Pending}} pendentes{{end}}{{if .Exploited}} · <span class="expl">{{.Exploited}} exploradas</span>{{end}}</small></span>{{template "segbar" .Bar}}<span class="seg-fim">{{.Pct}}% em dia</span></li>{{end}}</ul>
{{template "estados-legenda"}}<details class="tabela-grafico"><summary>Ver em tabela</summary><div class="tabela"><table><thead><tr><th>Sistema</th><th>Máquinas</th><th>Em dia</th><th>Pendentes</th><th>Exploradas</th><th>% em dia</th></tr></thead>
<tbody>{{range .Systems}}<tr><td>{{.OS}}</td><td class="num">{{.Machines}}</td><td class="num">{{.OK}}</td><td class="num">{{.Pending}}</td><td class="num">{{if .Exploited}}<span class="expl">{{.Exploited}}</span>{{else}}0{{end}}</td>
<td class="nowrap"><span class="barra" title="{{.Pct}}% em dia"><span class="w{{.Pct}}"></span></span> <span class="muted">{{.Pct}}%</span></td></tr>{{end}}</tbody></table></div>
</details>
{{else}}<p class="muted">Nenhuma máquina avaliada.</p>{{end}}</div>
</div>
<div class="card"><div class="card-cab"><h2>Correções aguardando aprovação</h2><a class="muted" href="{{.FixesHref}}">todos os itens aguardando</a></div>
{{if .Fixes}}<p class="muted">No Windows e no macOS, uma atualização (build ou KB) fecha muitas CVEs de uma vez: aprove pela correção, depois de conferir o resumo. Pacotes do Linux seguem aprovados item a item ou em lote.</p>
<div class="tabela"><table><thead><tr><th>Correção</th><th>Tipo</th><th>Sistemas</th><th>Itens</th><th>Exploradas</th><th>Máquinas</th><th></th></tr></thead>
<tbody>{{range .Fixes}}<tr><td>{{if .FixedIn}}<code>{{.FixedIn}}</code>{{else}}<span class="muted">sem correção indicada</span>{{end}}</td><td>{{.Kind}}</td><td>{{.Systems}}</td><td class="num">{{.Items}}</td>
<td class="num">{{if .Exploited}}<span class="expl">{{.Exploited}}</span>{{else}}0{{end}}</td><td class="num">{{.Machines}}</td><td class="nowrap"><a href="{{.Href}}">{{if and $.Admin .Whole}}Ver{{else}}Ver e aprovar{{end}}</a>{{if and $.Admin .Whole}} <form class="inline" method="post" action="/painel/patch/correcao"><input type="hidden" name="fix" value="{{.FixedIn}}"><button class="sec" type="submit">Aprovar a correção</button></form>{{end}}</td></tr>{{end}}</tbody></table></div>
{{if .MoreFixes}}<p class="muted">E mais {{.MoreFixes}} correção(ões): <a href="{{.FixesHref}}">ver todos os itens aguardando</a>.</p>{{end}}
{{else}}<p class="muted">Nenhuma correção aguardando aprovação.</p>{{end}}</div>
<div class="card"><div class="card-cab"><h2>Execução nos últimos 7 dias</h2><a class="muted" href="/painel/jobs">Execuções</a></div>
{{if .Exec}}<ul class="seg-linhas exec">{{range .Exec}}<li><span class="seg-nome">{{.Type}}</span><div class="seg-trilho">{{template "segbar" .Bar}}</div><span class="seg-fim">{{.Created}} criados</span></li>{{end}}</ul>
<ul class="seg-legenda"><li><i class="st-ok"></i>Concluídos</li><li><i class="st-erro"></i>Sem sucesso</li><li><i class="st-sem"></i>Adiados ou dispensados</li><li><i class="st-aberto"></i>Em aberto</li></ul>
<p class="muted">{{.ExecTotal.Created}} jobs criados: {{.ExecTotal.Done}} concluídos, {{.ExecTotal.Failed}} sem sucesso, {{.ExecTotal.Postponed}} adiados, {{.ExecTotal.Open}} em aberto. O comprimento da barra compara o volume entre os tipos.</p>
<details class="tabela-grafico"><summary>Ver em tabela</summary><div class="tabela"><table><thead><tr><th>Tipo</th><th>Criados</th><th>Concluídos</th><th>Sem sucesso</th><th>Adiados</th><th>Em aberto</th></tr></thead>
<tbody>{{range .Exec}}<tr><td>{{.Type}}</td><td class="num">{{.Created}}</td><td class="num">{{.Done}}</td><td class="num">{{.Failed}}</td><td class="num">{{.Postponed}}</td><td class="num">{{.Open}}</td></tr>{{end}}
<tr class="total"><td>Total</td><td class="num">{{.ExecTotal.Created}}</td><td class="num">{{.ExecTotal.Done}}</td><td class="num">{{.ExecTotal.Failed}}</td><td class="num">{{.ExecTotal.Postponed}}</td><td class="num">{{.ExecTotal.Open}}</td></tr></tbody></table></div>
</details>
{{else}}<p class="muted">Nenhum job nos últimos 7 dias.</p>{{end}}</div>
{{end}}
{{template "fim"}}{{end}}

{{define "terceiros-incluir"}}{{template "topo" .}}
<p><a href="/painel/patch?aba=terceiros">← Programas de terceiros</a></p>
<h1>{{if .Editing}}Editar programa{{else}}Incluir programa{{end}}</h1>
{{if .SavedHref}}<p><a class="btn" href="{{.SavedHref}}">Abrir {{.SavedName}} e {{if .Upload}}enviar{{else}}baixar{{end}} o instalador</a></p>{{end}}
{{if not .CanUse}}<p class="aviso erro">Este servidor não tem os programas de terceiros ligados (precisa do PostgreSQL).</p>{{else}}
{{if not .Editing}}<nav class="abas" aria-label="origem do instalador"><a href="/painel/patch/terceiros/incluir"{{if not (or .Upload .Choco .Vendor)}} class="ativa" aria-current="page"{{end}}>Do winget</a><a href="/painel/patch/terceiros/incluir?chocolatey=1"{{if .Choco}} class="ativa" aria-current="page"{{end}}>Do Chocolatey</a><a href="/painel/patch/terceiros/incluir?evergreen=1"{{if .EgTab}} class="ativa" aria-current="page"{{end}}>Do Evergreen</a><a href="/painel/patch/terceiros/incluir?fabricante=1"{{if and .Vendor (not .EgTab)}} class="ativa" aria-current="page"{{end}}>Do site do fabricante</a><a href="/painel/patch/terceiros/incluir?proprio=1"{{if .Upload}} class="ativa" aria-current="page"{{end}}>Instalador próprio (.msi ou .exe)</a></nav>{{end}}
{{if .Upload}}<div class="card"><div class="card-cab"><h2>{{if .Editing}}<code>{{.Editing}}</code>{{else}}Um instalador próprio{{end}}</h2><span class="muted">Windows · o arquivo que o fabricante distribui, enviado por você</span></div>
<p class="muted">Para programas fora do winget (o IRPF da Receita, um sistema interno). Depois de salvar, abra o programa e <b>envie o instalador</b> com a versão; a cada atualização, envie o novo e marque "substituir": o anterior sai. Em Configuração › Autoatendimento, <b>ofereça</b> aos usuários.</p>
{{else if .EgTab}}<div class="card"><div class="card-cab"><h2>Um programa do Evergreen</h2><span class="muted">Windows · a versão e o link de cada versão vêm do Evergreen, que lê no próprio fabricante</span></div>
<p class="muted">Para programas que estão no <a href="https://stealthpuppy.com/evergreen/apps/" rel="noopener noreferrer">Evergreen</a> (o <code>Find-EvergreenApp</code> do PowerShell). A busca mostra as linhas do <code>Get-EvergreenApp</code> e escolhe a que o patchd baixaria (a MSI de 64 bits primeiro, senão a exe); o filtro escolhe o canal, o idioma etc. O servidor confere o SHA-256 que o Evergreen informa ou, sem ele, a assinatura exigida. Depois de salvar: na página do programa, <b>baixe</b> (ou deixe o "baixar sozinho") e <b>aprove</b>; em Configuração › Autoatendimento, <b>ofereça</b>.</p>
{{if .CanFindEvergreen}}<form class="busca" method="get" action="/painel/patch/terceiros/incluir"><input name="egbusca" value="{{.EgQuery}}" maxlength="64" placeholder="Aplicativo do Evergreen, ex.: Handbrake, GoogleChrome" aria-label="aplicativo do Evergreen" required><button type="submit">Buscar no Evergreen</button></form>
{{if .EgMatches}}<ul>{{range .EgMatches}}<li><a href="/painel/patch/terceiros/incluir?egapp={{.Name}}"><b>{{.Name}}</b></a> — {{.Application}}{{if .Link}} <span class="muted">({{.Link}})</span>{{end}}</li>{{end}}</ul>{{end}}
{{with .FoundEvergreen}}<div class="aviso ok"><p>Achado no Evergreen: <b>{{if .Application}}{{.Application}}{{else}}{{.App}}{{end}}</b> (<code>{{.App}}</code>) · {{len .Rows}} de {{.Total}} linha(s){{if $.Form.Filter}} com o filtro <code>{{$.Form.Filter}}</code>{{end}}.
{{with .Picked}} O patchd baixaria a <b>{{.Version}}</b> ({{.Type}}{{if .Architecture}}, {{.Architecture}}{{end}}): <code>{{.URI}}</code>{{if .SHA256}}, com o SHA-256 do Evergreen{{else}}, <span class="nivel-atencao">sem SHA-256 no Evergreen</span> (vale a assinatura exigida){{end}}.{{end}}{{if .PickNote}} <span class="nivel-atencao">{{.PickNote}}</span>{{end}}{{if .SignerOrg}} Assinatura do instalador: <b>{{.SignerOrg}}</b> <span class="muted">({{.SignerSubject}})</span>, já no campo abaixo.{{else if .SignerNote}} Assinatura: {{.SignerNote}}.{{end}}</p>
<form class="busca" method="get" action="/painel/patch/terceiros/incluir"><input type="hidden" name="egapp" value="{{.App}}"><input name="egfiltro" value="{{$.Form.Filter}}" maxlength="300" placeholder="Filtro, ex.: Channel=Stable" aria-label="filtro do Evergreen"><button class="sec" type="submit">Filtrar as linhas</button></form>
{{if .Rows}}<div class="tabela"><table><thead><tr><th>Versão</th><th>Arquitetura</th><th>Tipo</th><th>Outros campos</th><th>SHA-256</th><th>Link</th></tr></thead><tbody>
{{range .Rows}}<tr><td><code>{{.Version}}</code></td><td>{{.Architecture}}</td><td>{{.Type}}</td><td class="muted">{{range $i, $o := .Other}}{{if $i}}; {{end}}{{$o}}{{end}}</td><td>{{if .HasSHA}}sim{{else}}—{{end}}</td><td class="muted"><code>{{.URI}}</code></td></tr>{{end}}</tbody></table></div>{{end}}</div>{{end}}
{{else}}<p class="aviso">A busca no Evergreen não está ligada neste servidor: preencha o aplicativo e o filtro abaixo à mão.</p>{{end}}
{{else if .Vendor}}<div class="card"><div class="card-cab"><h2>{{if .Editing}}<code>{{.Editing}}</code>{{else}}Um programa do site do fabricante{{end}}</h2><span class="muted">Windows · o link oficial do instalador, com <code>{versao}</code> no lugar da versão</span></div>
<p class="muted">Para programas que não estão no winget nem no Chocolatey, ou que estão atrasados lá, e que o fabricante publica num link previsível (a versão no endereço). O servidor monta o link com a versão, baixa, confere (pelo arquivo de SHA-256 do fabricante ou pela assinatura exigida) e guarda o instalador. <b>A versão nova</b>: com o nome do programa no <a href="https://stealthpuppy.com/evergreen/apps/" rel="noopener noreferrer">Evergreen</a>, ela vem sozinha do próprio fabricante (e o instalador pode vir sozinho também); sem ele, digite a versão no Baixar da página do programa, e a do instalador mais novo baixado vira a de referência. Depois de salvar: <b>baixe</b>, <b>aprove</b> e, em Configuração › Autoatendimento, <b>ofereça</b>.</p>
{{else if .Choco}}<div class="card"><div class="card-cab"><h2>{{if .Editing}}<code>{{.Editing}}</code>{{else}}Um programa do Chocolatey{{end}}</h2><span class="muted">Windows · o link do fabricante e o SHA-256 que o pacote da comunidade baixaria</span></div>
<p class="muted">Para programas que não estão no winget, ou que estão atrasados lá, e têm pacote no repositório da comunidade do Chocolatey. O servidor baixa o pacote (o .nupkg), lê do script <code>tools/chocolateyInstall.ps1</code> o link do instalador no site do fabricante e o SHA-256, <b>sem executar o script</b>, e baixa o instalador conferido. A versão de referência é a do pacote mais novo. Depois de salvar: na página do programa, <b>baixe</b> e <b>aprove</b>; em Configuração › Autoatendimento, <b>ofereça</b>.</p>
{{if and .CanFindChoco (not .Editing)}}<form class="busca" method="get" action="/painel/patch/terceiros/incluir"><input name="pacote" value="{{.Form.Chocolatey}}" maxlength="100" placeholder="Pacote do Chocolatey, ex.: notepadplusplus" aria-label="pacote do Chocolatey" required><button type="submit">Buscar no Chocolatey</button></form>
<p class="muted">O pacote é o id do endereço community.chocolatey.org/packages/<b>id</b>. A busca preenche o formulário com o que o script diz (nome, tipo, argumentos, nome em Programas e Recursos); confira antes de salvar.</p>{{end}}
{{else}}<div class="card"><div class="card-cab"><h2>{{if .Editing}}<code>{{.Editing}}</code>{{else}}Um programa do winget{{end}}</h2><span class="muted">Windows · o instalador vem do winget-pkgs, conferido pelo SHA-256</span></div>
<p class="muted">Para programas que estão no catálogo do winget e ainda não estão na lista do patchd (Zoom, VLC, GIMP…). Depois de salvar, o caminho é o de sempre: na página do programa, <b>baixe</b> o instalador e <b>aprove</b> a versão; em Configuração › Autoatendimento, <b>ofereça</b> aos usuários. O patchd acompanha as versões novas sozinho.</p>
{{if and .CanFind (not .Editing)}}<form class="busca" method="get" action="/painel/patch/terceiros/incluir"><input name="winget" value="{{.Form.Winget}}" maxlength="128" placeholder="Pacote do winget, ex.: VideoLAN.VLC" aria-label="pacote do winget" required><button type="submit">Buscar no winget</button></form>
<p class="muted">O identificador está em winget.run ou no <code>winget search nome</code> de um Windows. A busca preenche o formulário; confira antes de salvar.</p>{{end}}{{end}}
{{with .Found}}<p class="aviso ok">Achado: <b>{{.Name}}</b> {{.Version}} · {{.Publisher}}{{if .Types}} · instaladores x64: {{range $i, $t := .Types}}{{if $i}}, {{end}}{{$t}}{{end}}{{end}}{{if .Unsupported}} · <span class="nivel-atencao">o patchd não instala {{range $i, $t := .Unsupported}}{{if $i}}, {{end}}{{$t}}{{end}}</span>{{end}}.{{if not .DisplayName}} O pacote não diz como o programa aparece em Programas e Recursos: confira numa máquina com ele instalado (aba Software).{{end}}{{if .UninstallPrevious}} O fabricante pede remover a versão anterior antes de atualizar: a opção já vem marcada.{{end}}{{if .UserScope}} <span class="nivel-atencao">O instalador do winget é só por usuário (instala no perfil de quem roda).</span> Pelo agente, ele iria para o perfil do SYSTEM; {{if eq $.Form.Arguments "/S /allusers"}}os argumentos <code>/S /allusers</code> (instalar para todos, nos instaladores Electron) já estão abaixo: confira numa máquina antes de oferecer. Se ele não instalar para todos, tire os argumentos e marque "Instala no perfil do usuário, só pela Central".{{else}}"Instala no perfil do usuário, só pela Central" já vem marcado: o usuário pede na Central e o agente instala como ele. Se o fabricante tiver argumentos que instalam para todos, ponha abaixo e desmarque.{{end}}{{end}}{{if .SignerOrg}} Assinatura do instalador: <b>{{.SignerOrg}}</b> <span class="muted">({{.SignerSubject}})</span>, já no campo abaixo; o agente confere a cadeia no Windows antes de instalar.{{else if .SignerNote}} Assinatura: {{.SignerNote}}{{if ne .SignerNote "o instalador não é assinado"}}; preencha o O= abaixo{{end}}.{{end}}</p>{{end}}
{{with .FoundChoco}}<div class="aviso ok"><p>Achado no Chocolatey: <b>{{if .Title}}{{.Title}}{{else}}{{.ID}}{{end}}</b> {{.Version}}{{if .Authors}} · {{.Authors}}{{end}} · instalador {{.Type}}{{if .SHA256}} com SHA-256 no pacote{{else}} <span class="nivel-atencao">sem SHA-256 no pacote</span> (o servidor calcula e exige a assinatura){{end}}.{{if not .DisplayName}} O script não diz como o programa aparece em Programas e Recursos: confira numa máquina com ele instalado (aba Software).{{end}}{{if $.FoundChoco.SignerOrg}} Assinatura do instalador: <b>{{$.FoundChoco.SignerOrg}}</b> <span class="muted">({{$.FoundChoco.SignerSubject}})</span>, já no campo abaixo.{{else if $.FoundChoco.SignerNote}} Assinatura: {{$.FoundChoco.SignerNote}}{{if ne $.FoundChoco.SignerNote "o instalador não é assinado"}}; preencha o O= abaixo{{end}}.{{end}}</p>
<p class="muted">Link (de <code>{{.URLVar}}</code>): <code>{{.URL}}</code>{{if .SilentArgs}}<br>silentArgs do script: <code>{{.SilentArgs}}</code>{{if .Dropped}} · fora dos argumentos (o job não aceita aspas nem caminhos; o log o patchd põe): {{range $i, $d := .Dropped}}{{if $i}}, {{end}}<code>{{$d}}</code>{{end}}{{end}}{{end}}</p></div>{{end}}
<form class="formulario" method="post" action="/painel/patch/terceiros/incluir">{{if .Editing}}<input type="hidden" name="editar" value="{{.Editing}}">{{end}}{{if .Upload}}<input type="hidden" name="origem" value="proprio">{{else if .Choco}}<input type="hidden" name="origem" value="chocolatey">{{else if .Vendor}}<input type="hidden" name="origem" value="fabricante">{{end}}
<div class="campo"><label for="ci-nome">Nome</label><input id="ci-nome" name="nome" value="{{.Form.Name}}" maxlength="80" required><small class="muted">como aparece no painel e na Central de software</small></div>
{{if .Choco}}<div class="campo"><label for="ci-choco">Pacote do Chocolatey</label><input id="ci-choco" name="chocolatey" value="{{.Form.Chocolatey}}" maxlength="100" required{{if .Editing}} readonly{{end}}><small class="muted">o id de community.chocolatey.org/packages/<b>id</b>{{if .Editing}}; para trocar, exclua e inclua de novo{{end}}</small></div>
{{else if .Vendor}}<div class="campo"><label for="ci-link">Link do instalador</label><input id="ci-link" name="link" value="{{.Form.Link}}" maxlength="1000" placeholder="https://fabricante.exemplo/downloads/{versao}/instalador-{versao}-x64.msi"><small class="muted">https, com <code>{versao}</code> onde a versão aparece no endereço; espaço no nome vira <code>%20</code>. Confira abrindo o link de uma versão conhecida no navegador. <b>Vazio, com o aplicativo do Evergreen abaixo:</b> o link de cada versão é o que o Evergreen informa (com o SHA-256, quando ele tem)</small></div>
<div class="campo"><label for="ci-somas">Arquivo de SHA-256 do fabricante (opcional)</label><input id="ci-somas" name="somas" value="{{.Form.Checksum}}" maxlength="1000" placeholder="https://fabricante.exemplo/downloads/{versao}/SHA256SUMS"><small class="muted">o arquivo com as linhas "SHA-256 nome": o servidor só guarda se o baixado conferir. Sem ele, o programa precisa exigir a assinatura (abaixo): é ela que garante o arquivo</small></div>
<fieldset class="escolhas"><legend>Versão nova</legend>
<div class="campo"><label for="ci-ever">Aplicativo no Evergreen (opcional)</label><input id="ci-ever" name="evergreen" value="{{.Form.Evergreen}}" maxlength="64" placeholder="ex.: AdobeAcrobatReaderDC, Zoom, NotepadPlusPlus"><small class="muted">o nome do <code>Find-EvergreenApp</code>, que lê a versão (e o link) no próprio fabricante. Vazio: a versão é manual (digitada no Baixar), e o link acima é obrigatório</small></div>
<div class="campo"><label for="ci-ever-f">Filtro do Evergreen (opcional)</label><input id="ci-ever-f" name="evergreen_filtro" value="{{.Form.Filter}}" maxlength="300" placeholder="ex.: Architecture=x64; Channel=Stable"><small class="muted">quando o <code>Get-EvergreenApp</code> devolve várias linhas (canal, idioma): Campo=valor, separados por ";". O tipo (msi ou exe) e a arquitetura x64 já entram na escolha do link</small></div>
<label class="opcao"><input type="checkbox" name="auto" value="1"{{if .Form.Auto}} checked{{end}}><span>Baixar sozinho cada versão nova <small class="muted">só com o Evergreen: quando a versão de referência muda, o servidor baixa o instalador; a aprovação continua sua</small></span></label>
</fieldset>
{{else if not .Upload}}<div class="campo"><label for="ci-winget">Pacote do winget</label><input id="ci-winget" name="winget" value="{{.Form.Winget}}" maxlength="128" required{{if .Editing}} readonly{{end}}><small class="muted">Fabricante.Programa{{if .Editing}}; para trocar, exclua e inclua de novo{{end}}</small></div>{{end}}
<div class="campo"><label for="ci-inv">Nome no inventário</label><input id="ci-inv" name="inventario" value="{{.Form.Inventory}}" maxlength="160" required><small class="muted">como o programa aparece em Programas e Recursos (aba Software da máquina)</small></div>
<div class="campo"><label for="ci-modo">Comparar o nome</label><select id="ci-modo" name="modo"><option value="igual"{{if eq .Form.Mode "igual"}} selected{{end}}>igual (o nome inteiro)</option><option value="comeca"{{if eq .Form.Mode "comeca"}} selected{{end}}>começa com (o nome traz a versão ou a arquitetura depois)</option></select></div>
<div class="campo"><label for="ci-fab">Fabricante no inventário</label><input id="ci-fab" name="fabricante" value="{{.Form.Publisher}}" maxlength="160"><small class="muted">opcional; evita confundir programas de nome parecido</small></div>
<div class="campo"><label for="ci-tipo">Tipo do instalador</label><select id="ci-tipo" name="tipo">{{range .Types}}<option value="{{.}}"{{if eq . $.Form.Type}} selected{{end}}>{{if .}}{{.}}{{else}}o primeiro do winget{{end}}</option>{{end}}</select><small class="muted">o mesmo que está nas máquinas (MSI só atualiza MSI; exe, exe){{if or .Upload .Choco .Vendor}}. nullsoft (NSIS) e inno têm a instalação silenciosa padrão; exe pede os argumentos do fabricante{{end}}</small></div>
{{if or .Choco .Vendor}}<div class="campo"><label for="ci-args">Argumentos da instalação silenciosa</label><input id="ci-args" name="argumentos" value="{{.Form.Arguments}}" maxlength="400" placeholder="vazio: o padrão do tipo (MSI: /quiet /norestart; NSIS: /S; Inno: /VERYSILENT…)"><small class="muted">{{if .Choco}}o silentArgs do script do pacote serve de base, sem aspas nem caminhos (o log, o patchd põe); {{else}}os da documentação do fabricante, sem aspas nem caminhos (o log, o patchd põe); {{end}}o exe genérico exige os do fabricante. Valem no próximo Baixar</small></div>
{{else if not .Upload}}<div class="campo"><label for="ci-args">Argumentos da instalação silenciosa</label><input id="ci-args" name="argumentos" value="{{.Form.Arguments}}" maxlength="400" placeholder="vazio: os do winget"><small class="muted">opcional, no lugar dos do winget (exige escolher o tipo acima); valem no próximo Baixar. Para instalador só por usuário que aceita instalar para todos (os de programas Electron: <code>/S /allusers</code>); sem isso, o patchd não baixa o instalador por usuário, porque o agente (SYSTEM) o instalaria no perfil do SYSTEM</small>
{{if .Help}}<details class="ajuda"{{if not .Found}} open{{end}}><summary>Parâmetros do instalador, do manifesto do winget</summary>
{{range .Help}}<div class="tabela"><table><caption><b>{{.Type}}</b> · {{.Arch}} · escopo {{.Scope}} · atualização: {{.UpgradeBehavior}}{{if .Modes}} · modos: {{range $i, $m := .Modes}}{{if $i}}, {{end}}{{$m}}{{end}}{{end}}{{if .Unusable}} · <span class="nivel-atencao">{{.Unusable}}</span>{{end}}</caption>
<thead><tr><th>Parâmetro</th><th>Valor</th><th>Para que serve</th></tr></thead>
<tbody><tr><td>o que o patchd usa sem argumentos próprios</td><td><code>{{if .Default}}{{.Default}}{{else}}—{{end}}</code></td><td class="muted">o Silent (ou o padrão do tipo), mais o Custom e o Upgrade</td></tr>
{{range .Switches}}<tr><td>{{.Name}}</td><td><code>{{.Value}}</code></td><td class="muted">{{.Meaning}}</td></tr>{{end}}
{{if .Codes}}<tr><td>códigos de saída</td><td colspan="2" class="muted">{{range $i, $c := .Codes}}{{if $i}} · {{end}}<code>{{$c.Code}}</code> {{$c.Meaning}}{{end}}</td></tr>{{end}}</tbody></table></div>
{{$t := .Type}}{{with index $.Tips $t}}<p class="muted">Conhecidos do tipo {{$t}}:</p><ul class="muted">{{range .}}<li>{{.}}</li>{{end}}</ul>{{end}}{{end}}
<p class="muted">O winget só declara o que o fabricante publicou no manifesto; propriedades próprias (as do MSI, as tarefas do Inno) estão na documentação do fabricante.</p></details>
{{else if and .Editing .CanFind}}<p><a href="/painel/patch/terceiros/incluir?editar={{.Editing}}&amp;ajuda=1">Ver os parâmetros do instalador no winget</a></p>{{end}}</div>{{end}}
<fieldset class="escolhas"><legend>Assinatura do instalador</legend>
<label class="opcao"><input type="radio" name="assinatura" value="sim"{{if not .Form.NoSignature}} checked{{end}}><span>Exigir a assinatura da organização <input name="assinante" value="{{.Form.Signer}}" maxlength="400" placeholder="O= do certificado, ex.: VideoLAN (ou cole o Subject inteiro)" aria-label="organização que assina"></span></label>
<label class="opcao"><input type="radio" name="assinatura" value="nao"{{if .Form.NoSignature}} checked{{end}}><span>O instalador não é assinado, porque <input name="sem_assinatura" value="{{.Form.Unsigned}}" maxlength="300" placeholder="ex.: o fabricante publica sem assinatura" aria-label="motivo sem assinatura"></span></label>
</fieldset>
<p class="muted">A organização é o <b>O=</b> do certificado (Propriedades › Assinaturas digitais do instalador, ou <code>(Get-AuthenticodeSignature .\instalador.exe).SignerCertificate.Subject</code>; o Subject inteiro colado vale: fica só o O=). Sem assinatura, o que garante o arquivo é o SHA-256 {{if .Choco}}do pacote do Chocolatey{{else if .Vendor}}do arquivo de SHA-256 do fabricante (obrigatório nesse caso){{else}}do winget-pkgs{{end}} e a sua aprovação de cada versão.</p>
<div class="campo"><label for="ci-proc">Processos do programa</label><input id="ci-proc" name="processos" value="{{.Form.Processes}}" maxlength="400" placeholder="ex.: vlc.exe"><small class="muted">opcional; com um deles aberto, o agente não instala (adia), em vez de falhar no meio</small></div>
<fieldset class="escolhas"><legend>Versão</legend><label class="opcao"><input type="checkbox" name="sem_versao" value="1"{{if .Form.NoVersion}} checked{{end}}><span>O programa não informa a versão (se atualiza sozinho) <small class="muted">para os que aparecem em Programas e Recursos sem número de versão (o PJeOffice Pro mostra "Auto Updatable"): achado no inventário, conta como instalado e em dia. A Central mostra "instalado" (sem atualizar), as campanhas deixam de fora, e o pedido de instalação conclui quando o programa aparece no inventário. Ofereça só "instalar" no autoatendimento</small></span></label></fieldset>
<fieldset class="escolhas"><legend>Para quem instala</legend><label class="opcao"><input type="checkbox" name="por_usuario" value="1"{{if .Form.PerUser}} checked{{end}}><span>Instala no perfil do usuário, só pela Central de software <small class="muted">para os instaladores que só instalam por usuário (o winget diz "escopo user") e não aceitam instalar para todos: o usuário pede na Central e o agente roda o instalador como ele, na sessão dele, sem administrador. Campanhas e a Padronização deixam o programa de fora (como SYSTEM, ele iria para o perfil do SYSTEM). O usuário tem de estar conectado até terminar. Não combina com "remover antes"</small></span></label></fieldset>
<fieldset class="escolhas"><legend>Atualização</legend><label class="opcao"><input type="checkbox" name="remover_antes" value="1"{{if .Form.UninstallFirst}} checked{{end}}><span>Remover a versão instalada antes de instalar a nova <small class="muted">para instaladores que não atualizam por cima: o agente remove em silêncio (como na regularização), espera a entrada sair e só então instala. Use quando a atualização falha com 1603 pedindo o MSI original, ou quando o fabricante pede (o winget marca "uninstallPrevious")</small></span></label></fieldset>
<fieldset class="escolhas"><legend>Atalho na área de trabalho de todos os usuários (opcional)</legend>
<div class="campo"><label for="ci-at-exe">Executável do programa</label><input id="ci-at-exe" name="atalho_executavel" value="{{.Form.ShortTarget}}" maxlength="260" placeholder="ex.: C:\Arquivos de Programas RFB\IRPF2026\irpf.exe"><small class="muted">o caminho depois de instalado; pode começar por %ProgramFiles% ou %ProgramFiles(x86)%. Vazio: sem atalho</small></div>
<div class="campo"><label for="ci-at-nome">Nome do atalho</label><input id="ci-at-nome" name="atalho_nome" value="{{.Form.ShortName}}" maxlength="64" placeholder="vazio: o nome do programa"></div>
<div class="campo"><label for="ci-at-icone">Ícone</label><input id="ci-at-icone" name="atalho_icone" value="{{.Form.ShortIcon}}" maxlength="260" placeholder="vazio: o do executável; ex.: C:\Programa\app.ico ou C:\Programa\app.exe,1"><small class="muted">um .ico, .exe ou .dll já instalado; ",N" escolhe o ícone dentro do arquivo</small></div>
<p class="muted">O agente cria o atalho em C:\Users\Public\Desktop quando o executável existe (logo depois de instalar, pelo patchd ou não), troca quando você muda aqui e o apaga quando o programa sai.</p>
</fieldset>
<div class="acoes"><button type="submit">{{if .Editing}}Salvar alterações{{else}}Incluir programa{{end}}</button>{{if .Editing}} <a href="/painel/patch/terceiros/incluir">Cancelar</a>{{end}}</div>
</form></div>
<div class="card"><div class="card-cab"><h2>Incluídos pelo painel</h2><span class="muted">{{len .Rows}} programa(s)</span></div>
{{if .Rows}}<div class="tabela"><table><thead><tr><th>Programa</th><th>Origem</th><th>Nome no inventário</th><th>Alterado</th><th></th></tr></thead>
<tbody>{{range .Rows}}<tr><td><a href="{{.Href}}">{{.Name}}</a></td><td>{{if .Upload}}instalador próprio{{else if .Vendor}}site do fabricante{{else if .Choco}}Chocolatey <code>{{.Choco}}</code>{{else}}<code>{{.Winget}}</code>{{end}}</td><td>{{.Match}}</td><td class="muted">{{.Updated}}</td>
<td><a class="btn" href="/painel/patch/terceiros/incluir?editar={{.ID}}">Editar</a> <details class="excluir"><summary>Excluir</summary><form method="post" action="/painel/patch/terceiros/incluidos/excluir"><input type="hidden" name="id" value="{{.ID}}"><button class="perigo" type="submit">Excluir {{.Name}}</button> <span class="muted">só sem versão aprovada, sem oferta no autoatendimento e fora da Padronização</span></form></details></td></tr>{{end}}</tbody></table></div>
{{else}}<p class="muted">Nenhum ainda.</p>{{end}}</div>
{{end}}
{{template "fim"}}{{end}}

{{define "patch-terceiros"}}{{template "topo" .}}
<h1>Atualizações <span class="muted">› Programas de terceiros</span>{{if .Admin}} <a class="btn" href="/painel/patch/terceiros/incluir">Incluir programa</a>{{end}}</h1>
{{template "patch-abas" "terceiros"}}
{{if .Unavailable}}<p class="aviso erro">{{.Unavailable}}</p>{{else}}
<ul class="kpis{{if .ByInstaller}} tp-resumo{{end}}">
{{if .ByInstaller}}
<li><a class="kpi{{if eq .Inst "pendentes"}} ativo{{end}}" href="{{.PendingHref}}"><span class="kpi-rot">Programas pendentes</span><span class="kpi-val">{{.Pending}}</span><span class="kpi-sub">Cada programa conta uma vez</span></a></li>
{{else}}
<li><div class="kpi"><span class="kpi-rot">Programas com problema</span><span class="kpi-val">{{.Programs}}</span><span class="kpi-sub">em {{.Hosts}} sistemas</span></div></li>
<li><div class="kpi"><span class="kpi-rot">Instalações desatualizadas</span><span class="kpi-val {{cor "v-laranja" .Outdated}}">{{.Outdated}}</span><span class="kpi-sub">abaixo da referência ou do mínimo</span></div></li>
<li><div class="kpi"><span class="kpi-rot">Instalações fora de suporte</span><span class="kpi-val {{cor "v-vermelho" .EOL}}">{{.EOL}}</span><span class="kpi-sub">sem correção do fabricante</span></div></li>
{{end}}
<li><a class="kpi{{if eq .Inst "aguardando"}} ativo{{end}}" href="{{.WaitingHref}}"><span class="kpi-rot">Instaladores aguardando aprovação</span><span class="kpi-val {{cor "v-laranja" .Waiting}}">{{.Waiting}}</span><span class="kpi-sub">Última versão guardada no servidor</span></a></li>
<li><a class="kpi{{if eq .Inst "baixar"}} ativo{{end}}" href="{{.DownloadHref}}"><span class="kpi-rot">Versões novas para baixar</span><span class="kpi-val {{cor "v-laranja" .Download}}">{{.Download}}</span><span class="kpi-sub">Versão mais recente no catálogo</span></a></li>
</ul>
{{if and .Pending (not .ByInstaller)}}<p class="aviso atencao"><a href="{{.PendingHref}}"><strong>Instaladores pendentes ({{.Pending}})</strong></a> · {{if .Download}}<a href="{{.DownloadHref}}">{{.Download}} para baixar</a>{{if .Waiting}} · {{end}}{{end}}{{if .Waiting}}<a href="{{.WaitingHref}}">{{.Waiting}} aguardando aprovação</a>{{end}}. Cada programa conta uma vez, mesmo se precisar das duas ações.</p>{{end}}
<div class="card{{if .ByInstaller}} tp-foco{{end}}"><div class="card-cab"><h2>{{if .ByInstaller}}Instaladores pendentes{{else}}Programas{{if not .All}} com problema{{end}}{{end}}</h2><span class="muted">{{if .All}}<a href="{{.ProblemsHref}}">só os com problema</a>{{else}}<a href="{{.AllHref}}">mostrar todos os identificados</a>{{end}}</span></div>
{{if .ByInstaller}}<p class="muted">Um programa pode ter uma versão aguardando aprovação e outra mais recente para baixar.</p>
{{else}}<p class="muted">Os programas com regra de instalação o patchd atualiza: baixe a versão na página do programa, aprove (aqui em lote, ou lá) e crie a campanha ou o job. Os outros, a lista diz o que distribuir e onde. A referência vem do catálogo de terceiros (winget e feeds dos fabricantes).{{if .NoRef}} Em ordem alfabética; {{.NoRef}} programa(s) com problema sem versão de referência (fora de suporte, como o Visual C++ antigo) ficam em <a href="{{.AllHref}}">mostrar todos os identificados</a>.{{end}}</p>{{end}}
<form class="busca" method="get" action="/painel/patch"><input type="hidden" name="aba" value="terceiros">{{if .All}}<input type="hidden" name="todos" value="1">{{end}}
<select name="instalador" aria-label="instalador">{{range .Insts}}<option value="{{.Value}}" {{if .Selected}}selected{{end}}>{{.Label}}</option>{{end}}</select>
<input type="search" name="q" value="{{.Q}}" maxlength="100" placeholder="Programa (chrome, 7-zip…)" aria-label="buscar programa">
<label>Por página <select name="por">{{range .Pers}}<option value="{{.Value}}" {{if .Selected}}selected{{end}}>{{.Label}}</option>{{end}}</select></label>
<button type="submit">Buscar</button>{{if .HasFilter}} <a href="{{.ClearHref}}">Limpar</a>{{end}}</form>
{{if .Rows}}{{if .CanBatch}}<form method="post" action="/painel/patch/terceiros/aprovar-lote">{{range .Hidden}}<input type="hidden" name="{{.Value}}" value="{{.Label}}">{{end}}{{end}}
<div class="tabela"><table>
<thead><tr>{{if .CanBatch}}<th class="col-lote">Lote</th>{{end}}<th>Programa</th>{{if .ByInstaller}}<th>Pendência</th><th>Instalações</th><th>Revisão</th>{{else}}<th>Referência</th><th>Instalações</th><th>Desatualizadas</th><th>Fora de suporte</th><th>Versões instaladas</th><th>Instalador</th><th>Origem</th>{{end}}</tr></thead>
<tbody>{{range .Rows}}<tr>{{if $.CanBatch}}<td class="col-lote">{{if .Sel}}<input type="checkbox" name="sel" value="{{.Sel}}" aria-label="marcar {{.Program}}">{{end}}</td>{{end}}<td><a href="{{.Href}}">{{.Program}}</a>{{if not .Installs}}<br><small class="muted">Sem instalações no parque{{if $.Admin}} · revisão individual{{end}}</small>{{end}}</td>
{{if not $.ByInstaller}}<td><code>{{.Reference}}</code></td><td class="num">{{.Installs}}</td>
<td class="num">{{if .Outdated}}<span class="v-laranja">{{.Outdated}}</span>{{else}}0{{end}}</td><td class="num">{{if .EOL}}<span class="expl">{{.EOL}}</span>{{else}}0{{end}}</td>
<td><code>{{.Versions}}</code></td>{{end}}
<td>{{if .Installer}}<span class="estado {{.InstallerClass}}">{{.Installer}}</span>{{end}}{{if .InstallerNote}} <span class="muted">{{.InstallerNote}}</span>{{end}}{{if .Download}} <a class="estado reboot_pendente" href="{{.Href}}#instaladores" title="a versão de referência é mais nova que a guardada">baixar {{.Download}}</a>{{end}}</td>
{{if $.ByInstaller}}<td class="num"><span class="tp-quantidade">Instalações · </span>{{.Installs}}</td><td><a class="btn" href="{{.Href}}#instaladores" aria-label="Ver instalador de {{.Program}}">Ver instalador</a></td>{{else}}<td class="muted">{{.Origin}}</td>{{end}}</tr>{{end}}</tbody></table></div>
{{if .CanBatch}}<div class="lote"><button type="submit">Conferir marcados</button>
<button class="sec" type="submit" name="filtro" value="1">Conferir todos os {{.FilterWaiting}} aguardando{{if .HasFilter}} deste filtro{{end}}</button>
<span class="muted">Aprova a versão guardada mais nova de cada programa. Nada é aprovado antes da conferência.{{if gt .FilterWaiting .MaxBatch}} Um lote leva até {{.MaxBatch}} programas.{{end}}</span></div></form>{{end}}
<nav class="paginas" aria-label="páginas"><span class="muted">{{.Shown}}</span>{{if .Prev}}<a href="{{.Prev}}">‹ anterior</a>{{end}}{{if .Next}}<a href="{{.Next}}">próxima ›</a>{{end}}</nav>
{{else if and .ByInstaller (not .Q)}}<p class="muted">Nenhum instalador pendente neste filtro.</p>
{{else}}<p class="muted">Nenhum programa de terceiros {{if .HasFilter}}com esse filtro{{else if .All}}identificado{{else}}com problema{{end}} no parque.</p>{{end}}
</div>{{end}}
{{template "fim"}}{{end}}

{{define "patch-terceiros-lote"}}{{template "topo" .}}
<p><a href="{{.Back}}">← Programas de terceiros</a></p>
<h1>Aprovar instaladores em lote <span class="muted">› conferência</span></h1>
<p class="aviso atencao">{{len .Rows}} {{if eq (len .Rows) 1}}versão será aprovada{{else}}versões serão aprovadas{{end}}. {{if .Deliver}}Com a entrega marcada, abaixo, aprovar já manda instalar em cada computador que precisa.{{else}}A partir daí, o patchd pode instalá-las onde o plano diz atualizar.{{end}}</p>
{{if .FilterTotal}}<p class="aviso atencao">O filtro tem {{.FilterTotal}} programas aguardando; este lote leva os {{.Max}} primeiros, pela ordem da lista. Os demais ficam para o próximo lote.</p>{{end}}
{{if .Skipped}}<p class="muted">{{.Skipped}} marcado(s) ficaram de fora: já aprovados, excluídos, ou fora do parque.</p>{{end}}
<form method="post" action="/painel/patch/terceiros/aprovar-lote">
<input type="hidden" name="confirmar" value="1">{{range .Hidden}}<input type="hidden" name="{{.Value}}" value="{{.Label}}">{{end}}
<div class="card"><div class="card-cab"><h2>Versões do lote</h2><span class="muted">instaladores guardados no servidor</span></div>
<div class="tabela"><table>
<thead><tr><th>Programa</th><th>Versão a aprovar</th><th>Aprovada hoje</th><th>Instalações</th><th>Com problema</th></tr></thead>
<tbody>{{range .Rows}}<tr><td><input type="hidden" name="sel" value="{{.Sel}}">{{.Program}}</td><td><code>{{.Version}}</code></td><td><code>{{.Approved}}</code></td>
<td class="num">{{.Installs}}</td><td class="num">{{.Problems}}</td></tr>{{end}}</tbody></table></div>
</div>
<div class="card"><div class="card-cab"><h2>Aprovação</h2></div>
<div class="acao"><input name="nota" value="{{.Note}}" maxlength="{{.MaxNote}}" placeholder="Observação para todas as versões (opcional), ex.: testado no prédio piloto" aria-label="observação"></div>
{{template "entrega-pergunta" .Deliver}}
<div class="lote"><button type="submit">Aprovar {{len .Rows}} {{if eq (len .Rows) 1}}versão{{else}}versões{{end}}</button><a class="btn" href="{{.Back}}">Voltar sem aprovar</a>
<span class="muted">O servidor confere cada versão de novo no clique: o que outra pessoa aprovou antes fica com a aprovação dela.</span></div>
</div></form>
{{template "fim"}}{{end}}

{{define "patch-programa"}}{{template "topo" .}}
<p><a href="/painel/patch?aba=terceiros">← Programas de terceiros</a></p>
<h1>{{.P.Program}}</h1>
{{with .Effect}}<p class="aviso atencao" role="alert"><b>Pode ter feito mal:</b> {{.}}. <a href="/painel/lentidao#depois">Ver os computadores</a>. Para segurar, use <b>Parar a entrega</b>.</p>{{end}}
{{if .Custom}}<p class="muted">Incluído pelo painel.{{if .Admin}} <a href="/painel/patch/terceiros/incluir?editar={{.P.AppID}}">Editar ou excluir</a>{{end}}</p>{{end}}
<div class="card"><dl class="dados">
<dt>Referência</dt><dd>{{if .P.Reference}}<code>{{.P.Reference}}</code>{{else}}—{{end}}</dd>
{{if .P.Origin}}<dt>Origem</dt><dd>{{.P.Origin}}</dd>{{end}}
<dt>Instalações</dt><dd>{{len .P.Installs}} ({{.P.Outdated}} desatualizadas, {{.P.EOL}} fora de suporte)</dd>
</dl></div>
{{template "programa-nos-macs" .}}
{{if .Install}}<div class="card" id="instaladores"><div class="card-cab"><h2>Instaladores guardados</h2><span class="muted">{{if .Install.Upload}}instalador próprio, enviado pelo painel{{else if .Install.Vendor}}site do fabricante{{else if .Install.Choco}}Chocolatey <code>{{.Install.Choco}}</code>{{else}}winget <code>{{.Install.Winget}}</code>{{end}}{{if .Install.Type}} · tipo {{.Install.Type}}{{end}} · assinatura {{if .Install.Signer}}exigida: {{.Install.Signer}}{{else}}<strong>não exigida</strong>: {{.Install.Unsigned}}{{end}}{{if .Install.Processes}} · com {{.Install.Processes}} aberto, {{if .Install.TryOpen}}tenta instalar e só adia se não der certo{{else}}não instala (adia){{end}}{{end}}{{if .Install.UninstallFirst}} · atualiza removendo antes a versão instalada{{end}}{{if .Install.NoVersion}} · <strong>não informa a versão</strong>: instalado conta como em dia{{end}}{{if .Install.PerUser}} · <strong>instala no perfil de cada usuário, só pela Central de software</strong> (campanhas e Padronização deixam de fora){{end}}{{if .Install.Shortcut}} · atalho na área de trabalho de todos: {{.Install.Shortcut}}{{end}}</span></div>
{{if .Admin}}{{if .Install.Processes}}<form class="acao" method="post" action="/painel/patch/terceiros/tentar-aberto"><input type="hidden" name="app" value="{{.P.AppID}}"><label class="opcao"><input type="checkbox" name="ligado" value="1"{{if .Install.TryOpen}} checked{{end}}><span>Tentar instalar com o programa aberto antes de adiar <small class="muted">para os que se atualizam abertos (o Chrome, o Firefox, o Teams): o agente roda o instalador; se não der certo, o job volta adiado e instala quando o programa fechar. A versão nova vale quando o usuário reabrir o programa</small></span></label> <button class="sec" type="submit">Guardar</button></form>{{else}}<p class="muted"><b>Tentar com o programa aberto:</b> este programa não tem a lista de processos, então o agente não confere se ele está aberto: instala sempre, mesmo com ele aberto (nunca adia por isso). {{if .Custom}}Para o agente esperar o programa fechar, e só então poder ligar o "tentar antes de adiar", preencha <b>Processos do programa</b> em <a href="/painel/patch/terceiros/incluir?editar={{.P.AppID}}">Editar</a>.{{else}}A lista vem do manifesto do patchd (<code>install.processes</code>).{{end}}</p>{{end}}{{end}}
{{with .NewVersion}}<p class="aviso atencao"><b>Versão nova para baixar:</b> a de referência é <code>{{.Reference}}</code>, e a guardada mais nova é <code>{{.Newest}}</code>.{{if $.CanFetch}} Baixe abaixo (vazio: {{if and $.Source $.Source.Vendor}}a de referência{{else}}a mais nova da fonte{{end}}) e aprove.{{end}}</p>{{end}}
{{if .Versions}}<div class="tabela"><table>
<thead><tr><th>Versão</th><th>Instaladores</th><th>Aprovação</th></tr></thead>
<tbody>{{range .Versions}}<tr><td><code>{{.Version}}</code></td>
<td>{{range .Packages}}<div>{{.Type}} · {{.Arch}} · {{.Size}} · <code>{{.SHA}}</code> <span class="muted">{{if .File}}enviado {{.Fetched}} · {{.File}} · argumentos <code>{{.Args}}</code>{{else}}{{.Fetched}}{{end}}{{if .Signer}} · {{.Signer}}{{end}}</span></div>{{end}}</td>
<td>{{if .Approved}}<span class="estado em_dia">aprovado</span> <span class="muted">{{.ApprovedBy}} · {{.ApprovedAt}}</span>{{if .Note}}<div class="muted nota">{{.Note}}</div>{{end}}{{if .CampaignHref}} <a class="btn" href="{{.CampaignHref}}">Campanha por prédio</a>{{end}}{{if .CanRevoke}}<form class="inline" method="post" action="/painel/patch/terceiros/revogar"><input type="hidden" name="app" value="{{$.P.AppID}}"><input type="hidden" name="version" value="{{.Version}}"><button class="perigo" type="submit">Revogar</button></form>{{end}}
{{if $.DeliverText}}{{with .Stopped}}<p class="aviso erro" role="alert"><strong>Entrega parada:</strong> {{.}}. Se os que já estavam com ela conseguirem, ela volta sozinha.</p>{{end}}<form class="acao" method="post" action="/painel/patch/terceiros/entrega"><input type="hidden" name="app" value="{{$.P.AppID}}"><input type="hidden" name="version" value="{{.Version}}"><span class="muted">{{if .DeliverSince}}Vai sozinha desde {{.DeliverSince}} a quem tem uma versão mais antiga: {{$.DeliverText}}.{{else}}Só vai quando alguém pede.{{end}}</span>{{if .CanRevoke}} {{if .DeliverSince}}<button class="sec" type="submit" name="acao" value="parar">Parar a entrega</button> <button class="sec" type="submit" name="acao" value="retomar">{{if .Stopped}}Retomar a entrega{{else}}Tentar de novo onde não deu{{end}}</button>{{else}}<button class="sec" type="submit" name="acao" value="ligar">Entregar sozinha</button>{{end}}{{end}}</form>{{end}}
{{else}}<span class="estado reboot_pendente">aguardando</span>{{if .CanApprove}}<form class="acao" method="post" action="/painel/patch/terceiros/aprovar"><input type="hidden" name="app" value="{{$.P.AppID}}"><input type="hidden" name="version" value="{{.Version}}"><input name="nota" maxlength="{{$.MaxNote}}" placeholder="Observação (opcional), ex.: testado no prédio piloto" aria-label="observação da aprovação da versão {{.Version}}"><button type="submit">Aprovar</button>{{template "entrega-pergunta" $.Deliver}}</form>{{end}}{{end}}
{{if .CanDelete}}<details class="excluir"><summary>Excluir esta versão</summary><form method="post" action="/painel/patch/terceiros/excluir"><input type="hidden" name="app" value="{{$.P.AppID}}"><input type="hidden" name="version" value="{{.Version}}"><button class="perigo" type="submit">Excluir os instaladores da {{.Version}}</button> <span class="muted">dá para baixar de novo depois</span></form></details>{{end}}</td></tr>{{end}}</tbody></table></div>
{{with .Signer}}<div class="aviso erro"><strong>O agente vai recusar o instalador da {{.Version}} ({{.Type}}).</strong> O programa exige a assinatura de <b>{{.Required}}</b>, e o arquivo {{if .Found}}é assinado por <b>{{.Found}}</b>{{else}}não é assinado{{end}}.
{{if .CanAdopt}}<form class="inline" method="post" action="/painel/patch/terceiros/assinante"><input type="hidden" name="app" value="{{$.P.AppID}}"><input type="hidden" name="sha" value="{{.AdoptSHA}}"><button type="submit">Exigir a assinatura de {{.Found}}</button></form> <span class="muted">confira antes num Windows: <code>Get-AuthenticodeSignature</code> com Status <code>Valid</code> (senão o agente recusa pela cadeia).</span>{{else if .Found}} <span class="muted">Ajuste a assinatura do programa {{if $.Custom}}em Editar{{else}}no manifesto{{end}}.</span>{{else}} <span class="muted">Marque "o instalador não é assinado" com o motivo{{if $.Custom}} em Editar{{end}}.</span>{{end}}</div>{{end}}
{{if .NoRuleType}}<div class="aviso atencao"><strong>A Central de software não oferece a instalação nova.</strong> A regra instala o tipo <b>{{.RuleType}}</b> nas máquinas sem o programa, e a versão aprovada {{.NoRuleType}} não tem instalador desse tipo guardado: a loja mostra o programa como indisponível. {{if .CanFetch}}Baixe a {{.NoRuleType}} com "o da regra ({{.RuleType}})" abaixo: a aprovação da versão já vale para ele.{{else}}Guarde o instalador {{.RuleType}} da {{.NoRuleType}}: a aprovação da versão já vale para ele.{{end}} As máquinas que já têm o programa seguem o tipo instalado.</div>{{end}}
{{else}}<p class="muted">Nenhum instalador guardado.{{if .Install.Upload}} Envie o arquivo abaixo.{{else if not .CanFetch}} No servidor: <code>patchd-server package fetch -app {{.P.AppID}}</code>.{{end}}</p>{{end}}
{{with .Upload}}<form class="formulario" method="post" action="/painel/patch/terceiros/enviar?app={{$.P.AppID}}" enctype="multipart/form-data">
<h3>Enviar instalador</h3>
<p class="muted">Uma versão nova (a atualização do IRPF, por exemplo): o arquivo vai para o servidor, o agente confere o SHA-256 e a assinatura antes de executar, e quem tem a versão anterior instalada é atualizado {{if $.DeliverText}}sozinho, depois de aprovada{{else}}pela campanha ou pela Central{{end}}.</p>
<div class="campo"><label for="en-versao">Versão</label><input id="en-versao" name="versao" maxlength="64" required placeholder="ex.: 1.2"><small class="muted">a mesma que aparece em Programas e Recursos depois de instalar: é por ela que o patchd sabe quem está em dia</small></div>
<div class="campo"><label for="en-arq">Arquitetura</label><select id="en-arq" name="arquitetura">{{range .Archs}}<option value="{{.}}"{{if eq . $.Upload.Arch}} selected{{end}}>{{.}}</option>{{end}}</select><small class="muted">neutral: serve em qualquer máquina</small></div>
<div class="campo"><label for="en-args">Argumentos da instalação silenciosa</label><input id="en-args" name="argumentos" value="{{.Args}}" maxlength="400" placeholder="ex.: /S"><small class="muted">sem aspas nem caminhos; vazio: o padrão do tipo (MSI: /quiet /norestart; NSIS: /S; Inno: /VERYSILENT…). O exe genérico exige os do fabricante</small></div>
<div class="campo"><label for="en-nota">Observação</label><input id="en-nota" name="nota" maxlength="{{$.MaxNote}}" placeholder="opcional, ex.: atualização 1.2 da Receita"></div>
<fieldset class="escolhas"><legend>Depois de guardar</legend>
<label class="opcao"><input type="checkbox" name="aprovar" value="1" checked><span>Aprovar esta versão: a Central de software, a padronização e as campanhas passam a usá-la{{if $.DeliverText}} <small class="muted">e ela vai sozinha a quem tem uma mais antiga: {{$.DeliverText}}</small>{{end}}</span></label>
<label class="opcao"><input type="checkbox" name="substituir" value="1" checked><span>Substituir as versões anteriores: revogar a aprovação e apagar os instaladores delas</span></label>
</fieldset>
<div class="campo"><label for="en-arquivo">Arquivo</label><input id="en-arquivo" type="file" name="arquivo" accept=".msi,.exe" required><small class="muted">.msi ou .exe, até {{.MaxSize}}</small></div>
<div class="acoes"><button type="submit">Enviar instalador</button></div>
</form>{{end}}
{{with .Fetch}}<div class="aviso {{if .Running}}atencao{{else if .OK}}ok{{else}}erro{{end}}"><strong>{{if .Running}}Baixando{{else if .OK}}Download concluído{{else}}O download não deu certo{{end}}</strong> · {{if .Version}}versão {{.Version}}{{else}}a mais nova do winget{{end}}{{if .Kind}} · {{.Kind}}{{end}} · pedido por {{.By}}{{if .Running}} · a página se atualiza sozinha{{end}}
{{if .Lines}}<pre class="comando andamento">{{range .Lines}}{{.}}
{{end}}</pre>{{end}}</div>{{end}}
{{if .CanFetch}}{{if .OtherBusy}}<p class="muted">Baixando outro programa agora ({{.OtherBusy}}); um download por vez.</p>{{else if not (and .Fetch .Fetch.Running)}}<form class="acao" method="post" action="/painel/patch/terceiros/baixar"><input type="hidden" name="app" value="{{.P.AppID}}"><input name="versao" maxlength="64" placeholder="{{if and .Source .Source.Evergreen}}Versão que o Evergreen lista (vazio: a mais nova){{else if and .Source .Source.Manual}}Versão a baixar (a primeira vira a de referência){{else if and .Source .Source.Choco}}Versão do pacote do Chocolatey (vazio: a mais nova){{else if and .Source .Source.Vendor}}Versão (vazio: a de referência){{else}}Versão do winget (vazio: a mais nova){{end}}" aria-label="versão a baixar">{{if .Kinds}}<select name="tipo" aria-label="tipo do instalador"><option value="">{{if .RuleType}}o da regra ({{.RuleType}}){{else}}o primeiro do manifesto{{end}}</option>{{range .Kinds}}<option value="{{.Value}}">{{.Label}}</option>{{end}}</select>{{end}}<button type="submit">Baixar</button></form>{{if .Kinds}}<p class="muted">O tipo segue o que está instalado nas máquinas: uma instalação MSI só é atualizada por um MSI, e uma exe por um exe (a Atualização pelo patchd, na máquina, diz qual falta). A aprovação é da versão e vale para os dois.</p>{{end}}{{end}}{{end}}
{{with .Source}}<details class="fonte" id="fonte"{{if or .Vendor .Choco .Evergreen}} open{{end}}><summary><b>Fonte do instalador:</b> {{if .Vendor}}site do fabricante · {{.Type}}{{else if .Evergreen}}Evergreen <code>{{.EgApp}}</code> · {{.Type}}{{else if .Choco}}Chocolatey <code>{{.Package}}</code> · {{.Type}}{{else}}winget <code>{{.Winget}}</code>{{end}}{{if .Auto}} · baixa sozinho cada versão nova{{end}}{{if .UpdatedBy}} <span class="muted">({{.UpdatedBy}}, {{.UpdatedAt}})</span>{{end}}</summary>
{{if .Next}}<p class="muted">Versão de referência agora → <code>{{.Next}}</code></p>{{end}}
{{if .CanEdit}}<form class="formulario" method="post" action="/painel/patch/terceiros/fonte"><input type="hidden" name="app" value="{{$.P.AppID}}">
<fieldset class="escolhas"><legend>De onde o servidor baixa</legend>
{{if not (or .ChocoRule .VendorRule)}}<label class="opcao"><input type="radio" name="fonte" value="winget"{{if not (or .Vendor .Choco)}} checked{{end}}><span>winget <code>{{.Winget}}</code> <small class="muted">o manifesto do winget-pkgs dá o link e o SHA-256 de cada versão (pode demorar alguns dias para ter a versão nova)</small></span></label>{{end}}
<label class="opcao"><input type="radio" name="fonte" value="url"{{if .Vendor}} checked{{end}}><span>Site do fabricante <small class="muted">o link oficial, com <code>{versao}</code> no lugar da versão: o servidor troca pela versão de referência que o patchd acompanha (ou pela que você digitar no Baixar)</small></span></label>
<label class="opcao"><input type="radio" name="fonte" value="evergreen"{{if .Evergreen}} checked{{end}}><span>Link do Evergreen <small class="muted">o Evergreen informa, para cada versão, o link do instalador no fabricante (e o SHA-256, em muitos programas): o servidor escolhe a linha do filtro e do tipo e baixa. Sem o SHA-256 dele, vale a assinatura exigida. Ele só lista as versões atuais</small></span></label>
{{if .VendorRule}}<p class="muted">Programa incluído do site do fabricante: o link é a única fonte. O tipo e os argumentos ficam em <a href="/painel/patch/terceiros/incluir?editar={{$.P.AppID}}">Editar</a>.</p>{{else}}<label class="opcao"><input type="radio" name="fonte" value="chocolatey"{{if .Choco}} checked{{end}}><span>Pacote do Chocolatey (comunidade) <small class="muted">o servidor baixa o pacote (o mais novo, ou a versão digitada no Baixar) e lê do script o link do fabricante e o SHA-256; o script do Chocolatey não é executado</small></span></label>{{end}}
</fieldset>
<div class="campo"><label for="fo-ever">Aplicativo e filtro do Evergreen</label><span class="linha"><input id="fo-ever" name="evergreen" value="{{.EgApp}}" maxlength="64" placeholder="ex.: GoogleChrome, Handbrake" aria-label="aplicativo do Evergreen"> <input name="evergreen_filtro" value="{{.EgFilter}}" maxlength="300" placeholder="ex.: Channel=Stable; Architecture=x64" aria-label="filtro do Evergreen"></span><small class="muted">o nome do Find-EvergreenApp; o filtro escolhe as linhas do Get-EvergreenApp (Campo=valor, separados por ";"). O tipo (msi ou exe) e a arquitetura x64 já entram na escolha</small></div>
{{if not .VendorRule}}<div class="campo"><label for="fo-pacote">Pacote do Chocolatey</label><input id="fo-pacote" name="pacote" value="{{.Package}}" maxlength="100" placeholder="ex.: googlechrome, adobereader, firefox"><small class="muted">o id do endereço community.chocolatey.org/packages/<b>id</b></small></div>
<div class="campo"><label for="fo-varlink">Variável do link e do SHA-256 (opcional)</label><span class="linha"><input id="fo-varlink" name="var_link" value="{{.URLVar}}" maxlength="64" placeholder="ex.: $MUIurl64" aria-label="variável do link"> <input name="var_sha" value="{{.ChecksumVar}}" maxlength="64" placeholder="ex.: $MUIchecksum64" aria-label="variável do SHA-256"></span><small class="muted">vazias: as de sempre, 64 bits primeiro (url64bit/checksum64, $url64/$checksum64, url/checksum). Para escolher outra, o nome como está no tools/chocolateyInstall.ps1</small></div>{{end}}
<div class="campo"><label for="fo-link">Link do instalador (site do fabricante)</label><input id="fo-link" name="link" value="{{.URL}}" maxlength="1000" placeholder="https://ftp.mozilla.org/pub/firefox/releases/{versao}/win64/pt-BR/Firefox%20Setup%20{versao}.msi"><small class="muted">https, com <code>{versao}</code>; espaço no nome vira <code>%20</code></small></div>
{{if not .VendorRule}}<div class="campo"><label for="fo-tipo">Tipo</label><select id="fo-tipo" name="fonte_tipo">{{range .Types}}<option label="{{.}}" value="{{.}}"{{if eq . $.Source.Type}} selected{{end}}>{{.}}</option>{{end}}</select><small class="muted">o mesmo das instalações nas máquinas (MSI só atualiza MSI; exe, exe): o Firefox tem os dois, <code>.msi</code> (msi) e <code>.exe</code> (nullsoft)</small></div>
<div class="campo"><label for="fo-args">Argumentos</label><input id="fo-args" name="argumentos" value="{{.Args}}" maxlength="400" placeholder="vazio: o padrão do tipo (MSI: /quiet /norestart; NSIS: /S)"><small class="muted">no Chocolatey, o silentArgs do script serve de base (sem o log, que o patchd põe)</small></div>{{end}}
<div class="campo"><label for="fo-somas">Arquivo de SHA-256 do fabricante (opcional)</label><input id="fo-somas" name="somas" value="{{.Checksum}}" maxlength="1000" placeholder="https://ftp.mozilla.org/pub/firefox/releases/{versao}/SHA256SUMS"><small class="muted">o arquivo com as linhas "SHA-256 nome": o servidor só guarda se o baixado conferir. Sem ele, o servidor calcula o SHA-256 e exige a assinatura do programa (conferida aqui e no agente)</small></div>
{{if .Manual}}<p class="muted">Sem fonte automática da versão (o programa não está no Evergreen): digite a versão no Baixar; a do instalador mais novo baixado é a de referência. Para a versão vir sozinha, informe o aplicativo do Evergreen em Editar.</p>{{else}}<label class="opcao"><input type="checkbox" name="auto" value="1"{{if .Auto}} checked{{end}}><span>Baixar sozinho cada versão nova <small class="muted">quando a versão de referência muda (a sincronização do catálogo), o servidor baixa o instalador, pela fonte acima; a aprovação continua sua</small></span></label>{{end}}
<div class="acoes"><button type="submit">Guardar a fonte</button></div></form>{{end}}</details>{{end}}
{{if not .Admin}}<p class="muted">Aprovar, baixar e excluir exigem o perfil admin.</p>{{end}}
</div>{{end}}
<div class="card"><div class="card-cab"><h2>Instalações</h2></div>{{if not .Rows}}<p class="muted">Nenhuma máquina tem este programa no inventário{{if .Custom}} (confira o nome no inventário, se ele já estiver instalado em alguma){{end}}.</p>{{else}}<div class="tabela"><table>
<thead><tr><th>Máquina</th><th>Como aparece no inventário</th><th>Instalada</th><th>Situação</th><th>Escopo</th></tr></thead>
<tbody>{{range .Rows}}<tr><td><a href="/painel/maquinas/{{.MachineID}}?aba=pendencias">{{if .Machine}}{{.Machine}}{{else}}<code>{{.MachineID}}</code>{{end}}</a></td>
<td>{{.Name}}</td><td><code>{{.Installed}}</code></td><td><span class="estado {{.Class}}">{{.Label}}</span></td><td>{{.ScopeLabel}}</td></tr>{{end}}</tbody></table></div>{{end}}</div>
{{template "fim"}}{{end}}

{{define "patch"}}{{template "topo" .}}
<h1>Atualizações <span class="muted">› Sistema operacional</span></h1>
{{template "patch-abas" "so"}}
{{if .Unavailable}}<p class="aviso erro">{{.Unavailable}}</p>{{else}}
<ul class="kpis">
<li><a class="kpi{{if not .Status}} ativo{{end}}" href="{{.KPIAll}}"><span class="kpi-rot">Itens pendentes</span><span class="kpi-val">{{.Total}}</span><span class="kpi-sub">em {{.Hosts}} sistemas</span></a></li>
<li><a class="kpi{{if eq .Status "exploradas"}} ativo{{end}}" href="{{.KPIExpl}}"><span class="kpi-rot">Com exploração conhecida</span><span class="kpi-val {{cor "v-vermelho" .Exploited}}">{{.Exploited}}</span></a></li>
<li><a class="kpi{{if eq .Status "aguardando"}} ativo{{end}}" href="{{.KPIWait}}"><span class="kpi-rot">Aguardando aprovação</span><span class="kpi-val {{cor "v-laranja" .Waiting}}">{{.Waiting}}</span></a></li>
<li><a class="kpi{{if eq .Status "aprovados"}} ativo{{end}}" href="{{.KPIApproved}}"><span class="kpi-rot">Aprovados</span><span class="kpi-val {{cor "v-verde" .Approved}}">{{.Approved}}</span></a></li>
</ul>
{{template "entrega-faixa" .Deliver}}
<div class="card"><div class="card-cab"><h2>{{if eq .View "correcao"}}Correções pendentes{{else}}Itens pendentes{{end}}</h2><span class="muted">avaliação de agora, contra o catálogo</span></div>
<nav class="abas" aria-label="visão da lista"><a href="{{.ViewItem}}"{{if ne .View "correcao"}} class="ativa" aria-current="page"{{end}}>Por item (pacote ou CVE)</a><a href="{{.ViewFix}}"{{if eq .View "correcao"}} class="ativa" aria-current="page"{{end}}>Por correção (KB, versão, pacote)</a></nav>
<form class="busca" method="get" action="/painel/patch">{{if .Status}}<input type="hidden" name="status" value="{{.Status}}">{{end}}{{if .View}}<input type="hidden" name="ver" value="{{.View}}">{{end}}
<select name="sistema" aria-label="sistema">{{range .Systems}}<option value="{{.Value}}" {{if .Selected}}selected{{end}}>{{.Label}}</option>{{end}}</select>
<select name="severidade" aria-label="severidade">{{range .Sevs}}<option value="{{.Value}}" {{if .Selected}}selected{{end}}>{{.Label}}</option>{{end}}</select>
<input type="search" name="q" value="{{.Q}}" maxlength="100" placeholder="Item, correção ou aviso (curl, CVE-2026-…, KB…)" aria-label="buscar item">
<label>Por página <select name="por">{{range .Pers}}<option value="{{.Value}}" {{if .Selected}}selected{{end}}>{{.Label}}</option>{{end}}</select></label>
<button type="submit">Buscar</button>{{if .HasFilter}} <a href="{{if eq .View "correcao"}}/painel/patch?ver=correcao{{else}}/painel/patch{{end}}">Limpar</a>{{end}}</form>
{{if .WholeFix}}<form class="aviso atencao" method="post" action="/painel/patch/correcao"><input type="hidden" name="fix" value="{{.WholeFix}}">Os {{.WholeFixN}} itens aguardando deste filtro são CVEs da mesma correção, <code>{{.WholeFix}}</code>. <button type="submit">Conferir a correção inteira</button></form>{{end}}
{{if eq .View "correcao"}}{{template "patch-correcoes" .}}{{else}}{{if .Rows}}{{if .CanBatch}}<form method="post" action="/painel/patch/aprovar-lote">{{if .Status}}<input type="hidden" name="status" value="{{.Status}}">{{end}}{{if .Q}}<input type="hidden" name="q" value="{{.Q}}">{{end}}{{if gt .Page 1}}<input type="hidden" name="pagina" value="{{.Page}}">{{end}}{{template "patch-filtro-oculto" .}}{{end}}
<div class="tabela"><table>
<thead><tr>{{if .CanBatch}}<th class="col-lote">Lote</th>{{end}}<th>Item</th><th>Tipo</th><th>Corrigido em</th><th>Severidade</th><th>Explorada</th><th>Sistemas</th><th>Catálogo</th><th>Aprovação</th></tr></thead>
<tbody>{{range .Rows}}<tr>{{if $.CanBatch}}<td class="col-lote">{{if .Sel}}<input type="checkbox" name="sel" value="{{.Sel}}" aria-label="marcar {{.ID}}">{{end}}</td>{{end}}<td><a href="{{.Href}}"><code>{{.ID}}</code></a>{{if .Note}}<div class="muted nota">{{.Note}}</div>{{end}}</td>
<td>{{.Kind}}</td><td><code>{{.FixedIn}}</code></td><td>{{.Severity}}</td><td>{{if .Exploited}}<span class="expl">sim</span>{{end}}</td>
<td class="num"><a href="{{.Href}}">{{.Machines}}</a></td><td>{{.Catalogs}}</td>
<td>{{if .ApprovedBy}}<span class="estado em_dia">aprovado</span> <span class="muted">{{.ApprovedBy}} · {{.ApprovedAt}}{{if .Delivering}} · <a href="{{.Href}}#entrega">vai sozinho</a>{{end}}</span>{{else}}<span class="estado reboot_pendente">aguardando</span>{{end}}</td></tr>{{end}}</tbody></table></div>
{{if .CanBatch}}<div class="lote"><button type="submit">Conferir marcados</button>
<button class="sec" type="submit" name="filtro" value="1">Conferir todos os {{.FilterWaiting}} aguardando{{if .HasFilter}} deste filtro{{end}}</button>
<span class="muted">Nada é aprovado antes da conferência. Todos do filtro vão num lote só, sem limite.</span></div></form>{{end}}
<nav class="paginas" aria-label="páginas"><span class="muted">{{.Shown}}</span>{{if .Prev}}<a href="{{.Prev}}">‹ anterior</a>{{end}}{{if .Next}}<a href="{{.Next}}">próxima ›</a>{{end}}</nav>
{{else if .HasFilter}}<p class="vazio"><strong>Nenhum item com esse filtro.</strong> <a href="/painel/patch">Limpar o filtro</a></p>{{else}}<p class="vazio"><strong>Nenhum item pendente no parque.</strong> Tudo o que a última avaliação achou já está instalado.</p>{{end}}{{end}}
</div>{{end}}
{{template "fim"}}{{end}}

{{define "patch-filtro-oculto"}}{{if .OS}}<input type="hidden" name="sistema" value="{{.OS}}">{{end}}{{if .Sev}}<input type="hidden" name="severidade" value="{{.Sev}}">{{end}}{{if ne .Per 25}}<input type="hidden" name="por" value="{{.Per}}">{{end}}{{end}}

{{define "patch-correcoes"}}{{if .FixRows}}{{if .CanBatch}}<form method="post" action="/painel/patch/aprovar-lote"><input type="hidden" name="ver" value="correcao">{{if .Status}}<input type="hidden" name="status" value="{{.Status}}">{{end}}{{if .Q}}<input type="hidden" name="q" value="{{.Q}}">{{end}}{{if gt .Page 1}}<input type="hidden" name="pagina" value="{{.Page}}">{{end}}{{template "patch-filtro-oculto" .}}{{end}}
<div class="tabela"><table>
<thead><tr>{{if .CanBatch}}<th class="col-lote">Lote</th>{{end}}<th>Correção</th><th>Sistema</th><th>Resolve</th><th>Severidade</th><th>Explorada</th><th>Sistemas afetados</th><th>Aprovação</th></tr></thead>
<tbody>{{range .FixRows}}<tr>{{if $.CanBatch}}<td class="col-lote">{{if .Sel}}<input type="checkbox" name="sel" value="{{.Sel}}" aria-label="marcar {{.Label}}">{{end}}</td>{{end}}
<td><a href="{{.Href}}"><code>{{.Label}}</code></a>{{if .Detail}}<div class="muted nota">{{.Detail}}</div>{{end}}</td><td>{{.System}}</td><td class="num">{{.Items}} {{.Unit}}</td>
<td>{{.Severity}}</td><td>{{if .Exploited}}<span class="expl">sim</span>{{end}}</td><td class="num">{{.Machines}}</td>
<td><span class="estado {{.ApprovalClass}}">{{.Approval}}</span></td></tr>{{end}}</tbody></table></div>
{{if .CanBatch}}<div class="lote"><button type="submit">Conferir marcadas</button>
<button class="sec" type="submit" name="filtro" value="1">Conferir todas as {{.FilterWaiting}} aguardando{{if .HasFilter}} deste filtro{{end}}</button>
<span class="muted">Aprovar uma correção aprova todas as CVEs dela. Nada é aprovado antes da conferência. Todas do filtro vão num lote só, sem limite.</span></div></form>{{end}}
<nav class="paginas" aria-label="páginas"><span class="muted">{{.Shown}}</span>{{if .Prev}}<a href="{{.Prev}}">‹ anterior</a>{{end}}{{if .Next}}<a href="{{.Next}}">próxima ›</a>{{end}}</nav>
{{else}}<p class="muted">Nenhuma correção{{if .HasFilter}} com esse filtro{{else}} pendente no parque{{end}}.</p>{{end}}{{end}}

{{define "patch-lote"}}{{template "topo" .}}
<p><a href="{{.Back}}">← Patch</a></p>
<h1>Aprovar em lote <span class="muted">› conferência</span></h1>
{{if .FixMode}}<p class="aviso atencao">{{.Total}} {{if eq .Total 1}}correção será aprovada{{else}}correções serão aprovadas{{end}}: {{.FixItems}} item(ns) aguardando ao todo{{if .Exploited}}, em {{.Exploited}} correção(ões) com exploração conhecida{{end}}. {{if .Deliver}}Com a entrega marcada, abaixo, aprovar já manda instalar em cada computador que precisa.{{else}}A partir daí, cada item pode entrar em atualização e em campanha.{{end}}</p>
{{else}}<p class="aviso atencao">{{.Total}} {{if eq .Total 1}}item será aprovado{{else}}itens serão aprovados{{end}} com a correção indicada{{if .Exploited}}, {{.Exploited}} com exploração conhecida{{end}}. {{if .Deliver}}Com a entrega marcada, abaixo, aprovar já manda instalar em cada computador que precisa.{{else}}A partir daí, cada um pode entrar em atualização e em campanha.{{end}}</p>{{end}}
{{if .More}}<p class="muted">A tabela mostra {{if .FixMode}}as{{else}}os{{end}} {{len .Rows}} {{if .FixMode}}primeiras{{else}}primeiros{{end}}, pela ordem da lista (exploradas e mais graves primeiro); {{if .FixMode}}as outras{{else}}os outros{{end}} {{.More}} entram no mesmo lote.</p>{{end}}
{{if .Skipped}}<p class="muted">{{.Skipped}} marcado(s) ficaram de fora: já aprovados, ou não estão mais pendentes.</p>{{end}}
<form method="post" action="/painel/patch/aprovar-lote">
<input type="hidden" name="confirmar" value="1">{{if .Status}}<input type="hidden" name="status" value="{{.Status}}">{{end}}{{if .Q}}<input type="hidden" name="q" value="{{.Q}}">{{end}}{{range .Hidden}}<input type="hidden" name="{{.Value}}" value="{{.Label}}">{{end}}
{{if .Digest}}<input type="hidden" name="filtro" value="1"><input type="hidden" name="resumo" value="{{.Digest}}">{{end}}
<div class="card"><div class="card-cab"><h2>{{if .FixMode}}Correções do lote{{else}}Itens do lote{{end}}</h2><span class="muted">avaliação de agora</span></div>
<div class="tabela"><table>
<thead><tr><th>{{if .FixMode}}Correção{{else}}Item{{end}}</th><th>Tipo</th><th>Corrigido em</th><th>Severidade</th><th>Explorada</th><th>Sistemas</th></tr></thead>
<tbody>{{range .Rows}}<tr><td>{{if not $.Digest}}<input type="hidden" name="sel" value="{{.Sel}}">{{end}}<code>{{.ID}}</code></td><td>{{.Kind}}</td><td><code>{{.FixedIn}}</code></td>
<td>{{.Severity}}</td><td>{{if .Exploited}}<span class="expl">sim</span>{{end}}</td><td class="num">{{.Machines}}</td></tr>{{end}}</tbody></table></div>
</div>
<div class="card"><div class="card-cab"><h2>Aprovação</h2></div>
<div class="acao"><input name="nota" value="{{.Note}}" maxlength="{{.MaxNote}}" placeholder="Observação para todos os itens (opcional), ex.: testado no prédio piloto em 10/10" aria-label="observação"></div>
{{template "entrega-pergunta" .Deliver}}
<div class="lote"><button type="submit">Aprovar {{.Total}} {{if .FixMode}}{{if eq .Total 1}}correção{{else}}correções{{end}}{{else}}{{if eq .Total 1}}item{{else}}itens{{end}}{{end}}</button><a class="btn" href="{{.Back}}">Voltar sem aprovar</a>
<span class="muted">{{if .Digest}}No clique, o servidor refaz o filtro e só aprova se a lista for a mesma desta conferência; o que outra pessoa aprovou antes fica com a aprovação dela.{{else}}O servidor confere cada item de novo no clique: o que outra pessoa aprovou antes fica com a aprovação dela.{{end}}</span></div>
</div></form>
{{template "fim"}}{{end}}

{{define "patch-correcao"}}{{template "topo" .}}
<p><a href="{{.Back}}">← Itens da correção</a></p>
<h1>Aprovar a correção <code>{{.FixedIn}}</code> <span class="muted">› conferência</span></h1>
<p class="aviso atencao">{{.Items}} {{if eq .Items 1}}CVE será aprovada{{else}}CVEs serão aprovadas{{end}}{{if .Exploited}}, {{.Exploited}} com exploração conhecida{{end}}, em {{.Machines}} máquina(s) ({{.Systems}}). {{if .Deliver}}Com a entrega marcada, abaixo, aprovar já manda instalar em cada computador que precisa.{{else}}A partir daí, essa correção pode entrar em atualização e em campanha.{{end}}</p>
<div class="grade2">
<div class="card"><div class="card-cab"><h2>Resumo</h2><span class="muted">avaliação de agora</span></div><dl class="dados">
<dt>Correção</dt><dd><code>{{.FixedIn}}</code></dd>
<dt>CVEs aguardando</dt><dd>{{.Items}}</dd>
<dt>Exploradas</dt><dd>{{if .Exploited}}<span class="expl">{{.Exploited}}</span>{{else}}nenhuma conhecida{{end}}</dd>
<dt>Máquinas</dt><dd>{{.Machines}} · {{.Systems}}</dd>
{{range .Severities}}<dt>{{.Label}}</dt><dd>{{.N}}</dd>{{end}}
</dl></div>
<div class="card"><div class="card-cab"><h2>Amostra</h2><span class="muted">as exploradas e as mais graves primeiro</span></div>
<div class="tabela"><table><thead><tr><th>CVE</th><th>Severidade</th><th>Explorada</th><th>Máquinas</th></tr></thead>
<tbody>{{range .Sample}}<tr><td><code>{{.ID}}</code></td><td>{{.Severity}}</td><td>{{if .Exploited}}<span class="expl">sim</span>{{end}}</td><td class="num">{{.Machines}}</td></tr>{{end}}</tbody></table></div>
{{if .More}}<p class="muted">E mais {{.More}}: <a href="{{.Back}}">a lista completa</a>.</p>{{end}}</div>
</div>
<form method="post" action="/painel/patch/correcao"><input type="hidden" name="fix" value="{{.FixedIn}}"><input type="hidden" name="confirmar" value="1"><input type="hidden" name="conferido" value="{{.Digest}}">
<div class="card"><div class="card-cab"><h2>Aprovação</h2></div>
<div class="acao"><input name="nota" value="{{.Note}}" maxlength="{{.MaxNote}}" placeholder="Observação para todas (opcional), ex.: KB testado no prédio piloto em 10/10" aria-label="observação"></div>
{{template "entrega-pergunta" .Deliver}}
<div class="lote"><button type="submit">Aprovar {{.Items}} {{if eq .Items 1}}CVE{{else}}CVEs{{end}} da correção</button><a class="btn" href="{{.Back}}">Voltar sem aprovar</a>
<span class="muted">O servidor refaz a lista no clique e só aprova se for a mesma desta conferência.</span></div>
</div></form>
{{template "fim"}}{{end}}

{{define "patch-item"}}{{template "topo" .}}
<p><a href="/painel/patch">← Patch</a></p>
<h1><code>{{.Item.ID}}</code> {{if .Item.Approval}}<span class="estado em_dia">aprovado</span>{{else}}<span class="estado reboot_pendente">aguardando aprovação</span>{{end}}</h1>
{{with .Effect}}<p class="aviso atencao" role="alert"><b>Pode ter feito mal:</b> {{.}}. <a href="/painel/lentidao#depois">Ver os computadores</a>. Para segurar, use <b>Parar a entrega</b>.</p>{{end}}
<div class="grade2">
<div class="card"><div class="card-cab"><h2>Item</h2></div><dl class="dados">
<dt>Tipo</dt><dd>{{if .Item.Kind}}{{.Item.Kind}}{{else}}—{{end}}</dd>
<dt>Corrigido em</dt><dd>{{if .Item.FixedIn}}<code>{{.Item.FixedIn}}</code>{{else}}—{{end}}</dd>
<dt>Severidade</dt><dd>{{if .Item.Severity}}{{.Item.Severity}}{{else}}—{{end}}</dd>
<dt>Explorada</dt><dd>{{if .Item.Exploited}}<span class="expl">sim</span>{{else}}não conhecida{{end}}</dd>
{{if .Item.Note}}<dt>Aviso</dt><dd>{{.Item.Note}}</dd>{{end}}
{{if .Item.Catalogs}}<dt>Catálogo</dt><dd>{{range $i, $c := .Item.Catalogs}}{{if $i}}, {{end}}{{$c}}{{end}}</dd>{{end}}
<dt>Sistemas afetados</dt><dd>{{len .Item.Machines}}</dd>
</dl></div>
<div class="card"><div class="card-cab"><h2>Aprovação</h2></div>
{{if .Item.Approval}}<dl class="dados"><dt>Aprovado por</dt><dd>{{.Item.Approval.ApprovedBy}}</dd><dt>Em</dt><dd>{{.ApprovedAt}}</dd>{{if .Item.Approval.Note}}<dt>Observação</dt><dd>{{.Item.Approval.Note}}</dd>{{end}}</dl>
{{if .CanRevoke}}<form class="acao" method="post" action="/painel/patch/revogar"><input type="hidden" name="id" value="{{.Item.ID}}"><input type="hidden" name="fix" value="{{.Item.FixedIn}}"><button class="perigo" type="submit">Revogar aprovação</button></form>{{end}}
{{else}}<p class="muted">Ainda não aprovado: só item aprovado entra em atualização e em campanha.</p>
{{if .CanApprove}}<form class="acao" method="post" action="/painel/patch/aprovar"><input type="hidden" name="id" value="{{.Item.ID}}"><input type="hidden" name="fix" value="{{.Item.FixedIn}}">
<input name="nota" maxlength="{{.MaxNote}}" placeholder="Observação (opcional), ex.: testado no prédio piloto" aria-label="observação da aprovação"><button type="submit">Aprovar</button>{{template "entrega-pergunta" .Deliver}}</form>
{{else if not .Admin}}<p class="muted">Aprovar exige o perfil admin.</p>{{end}}{{end}}
{{if not .Pending}}<p class="aviso atencao">Este item não está pendente em nenhuma máquina na avaliação de agora.</p>{{end}}
</div></div>
{{template "entrega-cartao" .}}
{{if .Item.Machines}}<div class="card"><div class="card-cab"><h2>Sistemas afetados</h2></div><div class="tabela"><table>
<thead><tr><th>Máquina</th><th>Sistema</th><th>Catálogo</th><th>Instalado</th><th>Explorada</th>{{if and .Delivery .Delivery.On}}<th>Entrega</th>{{end}}</tr></thead>
<tbody>{{range .Item.Machines}}<tr><td><a href="/painel/maquinas/{{.ID}}?aba=pendencias">{{if .Name}}{{.Name}}{{else}}<code>{{.ID}}</code>{{end}}</a></td><td>{{.OS}}</td><td>{{.Catalog}}</td><td><code>{{.Installed}}</code></td><td>{{if .Exploited}}<span class="expl">sim</span>{{end}}</td>{{if and $.Delivery $.Delivery.On}}<td class="col-texto">{{with $.Delivery.Row .ID}}{{if .Href}}<a href="{{.Href}}"><span class="job {{.Class}}">{{.Label}}</span></a>{{else}}<span class="job {{.Class}}">{{.Label}}</span>{{end}} <small class="muted">{{.Text}}</small>{{end}}</td>{{end}}</tr>{{end}}</tbody></table></div></div>{{end}}
{{template "fim"}}{{end}}

{{define "patch-nao-encontrado"}}{{template "topo" .}}
<h1>Item não encontrado</h1>
<p class="card">O item não está pendente em nenhuma máquina e não tem aprovação registrada. <a href="/painel/patch">Voltar a Patch</a>.</p>
{{template "fim"}}{{end}}

{{define "maquina"}}{{template "topo" .}}
<header class="maq-cab"><div class="maq-id"><h1>{{.Title}} <span class="estado {{.D.State}}">{{.Label}}</span></h1>
<ul class="maq-fatos" aria-label="resumo do equipamento">{{if .D.OS}}<li>{{.D.OS}}</li>{{end}}{{if .Host.Has}}<li><span class="muted">IP</span> {{.Host.Primary}}</li>{{end}}{{if .Host.UsersKnown}}<li><span class="muted">Usuário</span> {{if .Host.Users}}{{with index .Host.Users 0}}{{if and $.Support .Href}}<a href="{{.Href}}">{{or .Name .Account}}</a>{{else}}{{or .Name .Account}}{{end}}{{end}}{{if gt (len .Host.Users) 1}} <span class="muted">+{{.MoreUsers}}</span>{{end}}{{else}}ninguém{{end}}</li>{{end}}<li><span class="muted">Último contato</span> {{.SeenAgo}}</li><li><span class="muted">ID</span> <code>{{.ShortID}}</code></li></ul></div>
<div class="maq-acoes">{{if .Support}}{{if .Tickets}}<a class="btn" href="/painel/atendimento/novo?maquina={{.D.MachineID}}">Abrir pedido</a>{{end}}<a class="btn" href="/painel/maquinas/{{.D.MachineID}}/resumo" title="Os dados deste computador, prontos para colar no chamado">Resumo para o chamado</a><a class="btn" href="/painel/maquinas/{{.D.MachineID}}#conversa" title="Falar com quem está neste computador, antes de acessar">Conversar</a>{{end}}<a class="btn" href="/painel/comparar?a={{.D.MachineID}}" title="O que há de diferente entre este computador e outro em que funciona">Comparar</a><a class="btn" href="/painel/etiquetas?id={{.D.MachineID}}" title="Etiqueta com QR para colar no gabinete">Etiqueta</a>{{if .Admin}}<a class="btn" href="/painel/maquinas/{{.D.MachineID}}/historico">Histórico</a><a class="btn" href="/painel/maquinas/{{.D.MachineID}}/mesclar" title="Junta nesta página um registro duplicado do mesmo equipamento">Mesclar duplicado</a>{{end}}</div></header>
{{if and .Admin .MergedRecords}}<p class="aviso atencao">{{.MergedRecords}} registro(s) anterior(es) incorporado(s), com {{.MergedBIOS}} senha(s) de BIOS preservada(s). <a href="/painel/maquinas/{{.D.MachineID}}/historico">Consultar histórico e senhas anteriores</a>.</p>{{end}}
{{if .D.Reasons}}<ul class="motivos maq-motivos {{.D.State}}" aria-label="por que a máquina está neste estado">{{range .D.Reasons}}<li>{{.}}</li>{{end}}</ul>{{end}}
{{range .SourceAlerts}}<p class="aviso {{.Level}}" role="alert">{{.Text}}</p>{{end}}
{{if and .Isolated (ne .Tab "seguranca")}}<p class="aviso erro" role="alert">🚧 {{.Isolated}} <a href="/painel/maquinas/{{.D.MachineID}}?aba=seguranca#isolar">Abrir</a></p>{{end}}
{{with .Missing}}<p class="aviso erro" role="alert">🚨 {{.Text}} <a href="{{.Href}}">O que fazer e de onde ele falou</a></p>{{end}}
{{with .Recovery}}<p class="aviso atencao" role="alert">🩺 {{.}} <a href="/painel/inventario/sem-agente?ver=recuperacao#recuperacao">O que fazer</a></p>{{end}}
{{with .CentralGone}}<p class="aviso atencao" role="alert">🛡️ {{.}} <a href="/painel/inventario/sem-agente?ver=sem-central">O que fazer</a></p>{{end}}
{{template "mesmo-nome" .}}
{{with .Stalled}}<p class="aviso atencao" role="alert">🔌 {{.}} <a href="/painel/inventario/sem-agente?ver=parados">Os outros assim</a></p>{{end}}
{{range .Notes}}<p class="aviso nota-fixa">📝 {{.Text}} <small class="muted">({{.By}}, {{.When}}) <a href="/painel/maquinas/{{$.D.MachineID}}?aba=tempo#anotacoes">anotações</a></small></p>{{end}}
{{template "sistemas-fora" .Badges.Down}}{{template "quedas" .Outages}}{{range .Help}}<p class="aviso atencao">🙋 <a href="{{.Href}}">Pedido de ajuda nº {{.ID}}</a> de {{.Person}}, {{.Wait}}: {{.Category}} · {{.Text}} <span class="job {{.Class}}">{{.StateLabel}}</span></p>{{end}}
<nav class="abas" aria-label="abas do equipamento">{{range .Tabs}}<a href="{{.Href}}"{{if .Active}} class="ativa" aria-current="page"{{end}}>{{.Label}}{{if .Count}} <span class="cont">{{.Count}}</span>{{end}}</a>{{end}}</nav>

{{if eq .Tab "resumo"}}
{{template "visionone-machine" .VisionOne}}

{{template "conversa-cartao" .Talk}}
{{template "tela-remota" .Screen}}
{{template "vizinhos-maquina" .Neighbors}}
{{with .Apple}}<div class="card"><h2>Apple Business</h2><dl class="dados"><dt>Gerenciamento MDM</dt><dd>{{appleBool .Managed}}</dd><dt>Apple / MDM</dt><dd>{{.OrgID}} / {{.MDMID}}</dd><dt>Compliance</dt><dd>{{appleStatus .Evaluation.Status}}</dd><dt>Última sincronização</dt><dd>{{.SyncedAt}}</dd><dt>Blueprints</dt><dd>{{range .BlueprintIDs}}{{.}} {{end}}</dd></dl><a href="/painel/apple?tab=devices&amp;device={{.ID}}">Detalhes, políticas e histórico Apple</a></div>{{end}}
<div class="grade2">
<div class="card"><div class="card-cab"><h2>Equipamento</h2></div><dl class="dados">
<dt>Nome</dt><dd>{{.Name}}</dd>
<dt>ID</dt><dd><code>{{.D.MachineID}}</code></dd>
{{if .Category}}<dt>Categoria</dt><dd>{{.Category}}</dd>{{end}}
{{if .Model}}<dt>Fabricante e modelo</dt><dd>{{.Model}}</dd>{{end}}
{{if .Serial}}<dt>Número de série</dt><dd><code>{{.Serial}}</code></dd>{{end}}
{{if .Host.Has}}<dt>IP principal</dt><dd>{{.Host.Primary}}</dd>{{end}}
{{if .Host.UsersKnown}}<dt>Usuários conectados</dt><dd>{{if .Host.Users}}<ul class="usuarios">{{range .Host.Users}}<li>{{if .Name}}{{if and $.Support .Href}}<a href="{{.Href}}">{{.Name}}</a>{{else}}{{.Name}}{{end}} <span class="muted"><code>{{.Account}}</code></span>{{else}}{{if and $.Support .Href}}<a href="{{.Href}}">{{.Account}}</a>{{else}}<code>{{.Account}}</code>{{end}}{{end}} <span class="muted">· {{.Session}}{{if not .Active}} · desconectada{{end}}</span></li>{{end}}</ul><span class="muted">coletado {{.Host.Age}}</span>{{else}}ninguém <span class="muted">· coletado {{.Host.Age}}</span>{{end}}</dd>{{end}}
<dt>Último contato</dt><dd>{{.Seen}}</dd>
<dt>Inventário coletado</dt><dd>{{.Collected}}</dd>
<dt>Agente</dt><dd>{{if .D.AgentVersion}}{{.D.AgentVersion}}{{else}}—{{end}}</dd>
{{if .Host.SignersKnown}}<dt>Instaladores aceitos</dt>{{if .Host.Signers}}<dd>só os assinados por {{.Host.Signers}}</dd>{{else}}<dd class="nivel-atencao">qualquer assinatura (sem <code>-allowed-signers</code> nesta máquina)</dd>{{end}}{{end}}
{{if .Host.Has}}<dt>Chave de cifragem</dt>{{if .Host.BoxKeyID}}<dd><code>{{.Host.BoxKeyID}}</code> <span class="muted">(segredos para esta máquina são fechados com ela)</span></dd>{{else}}<dd class="muted">não informada (agente anterior à v0.18.2)</dd>{{end}}{{end}}
<dt>Canal</dt><dd>{{.Channel}}</dd>{{if .Network}}
<dt>Rede</dt><dd>{{.Network}}</dd>{{end}}{{if .RealTime}}
<dt>Tempo real</dt><dd>{{.RealTime}}</dd>{{end}}
<dt>Janela</dt><dd>{{if .Window}}{{.Window}}{{if .NextWindow}} · {{.NextWindow}}{{end}} <span class="muted">(do prédio {{localNome .WindowBuilding}})</span>{{else if .WindowBuilding}}— o prédio {{localNome .WindowBuilding}} não tem janela ativa (<a href="/painel/implantacao">Prédios e horários</a>){{else}}— sem prédio identificado no patrimônio{{end}}</dd>
</dl></div>
<div class="card"><div class="card-cab"><h2>Conformidade</h2></div><dl class="dados">
<dt>Estado</dt><dd><span class="estado {{.D.State}}">{{.Label}}</span></dd>
<dt>Pendentes</dt><dd>{{if .Pending}}<a href="/painel/maquinas/{{.D.MachineID}}?aba=pendencias">{{.Pending}}</a>{{else}}nenhuma{{end}}</dd>
{{if .D.Target}}<dt>Resolve tudo</dt><dd>{{.D.Target}}</dd>{{end}}
<dt>Catálogo</dt><dd>{{if .D.Catalog}}{{.D.Catalog}}{{else}}—{{end}}</dd>
{{range .D.CatalogWarnings}}<dt>Atenção</dt><dd>{{.}}</dd>{{end}}
</dl></div>
</div>
{{if .OSParams}}<div class="card"><div class="card-cab"><h2>Sistema operacional</h2></div><dl class="dados">
{{range .OSParams}}<dt>{{.Label}}</dt><dd>{{if .Mono}}<code>{{.Value}}</code>{{else}}{{.Value}}{{end}}</dd>{{end}}
</dl></div>{{end}}
<div class="card"><div class="card-cab"><h2>Discos</h2>{{if .Host.Has}}<span class="muted">coletado {{.Host.Age}}</span>{{end}}</div>
{{if .Donuts}}<ul class="roscas">{{range .Donuts}}<li><svg class="rosca" viewBox="0 0 100 100" width="104" height="104" role="img" aria-label="{{.Mount}}: {{.Pct}}% ocupado">
<circle cx="50" cy="50" r="36" fill="none" stroke-width="12" class="fundo"/>
<circle cx="50" cy="50" r="36" fill="none" stroke-width="12" class="{{.Level}}" stroke-dasharray="{{.Dash}}" transform="rotate(-90 50 50)"/>
<text x="50" y="56" text-anchor="middle">{{.Pct}}%</text></svg>
<span><code>{{.Mount}}</code><br><span class="muted">{{.Free}} livres de {{.Total}}</span></span></li>{{end}}</ul>
{{else if .Host.Has}}<p class="muted">Nenhum volume local informado.</p>
{{else}}<p class="muted">O agente desta máquina é antigo e ainda não informa rede e discos. Atualize o agente para ver estes dados.</p>{{end}}
</div>
{{if .Links}}<div class="card"><div class="card-cab"><h2>Alertas de identidade</h2></div><ul>
{{range .Links}}<li>{{.Relation}}: {{if .Retired}}<code>{{.Short}}</code> (aposentada){{else}}<a href="/painel/maquinas/{{.ID}}"><code>{{.Short}}</code></a>{{end}}</li>{{end}}
</ul></div>{{end}}
{{if and .Support (not .Missing)}}{{template "desaparecido-marcar" .}}{{end}}
{{if and .Admin (not .Missing)}}<details class="card acao-rara" id="aposentar"><summary><b>Aposentar</b> <span class="muted">tirar do parque, sem apagar nada</span></summary>
<p class="muted">A máquina sai do parque, do compliance e do painel, e a credencial dela deixa de valer. Nada é apagado; dá para restaurar em Aposentadas.</p>
<form class="acao" method="post" action="/painel/maquinas/{{.D.MachineID}}/aposentar">
<input name="motivo" required minlength="{{.MinReason}}" maxlength="{{.MaxReason}}" placeholder="Motivo (ex.: registro antigo da VM reinstalada)" aria-label="motivo para aposentar esta máquina">
<button class="perigo" type="submit">Aposentar</button></form></details>{{end}}
{{end}}

{{if eq .Tab "seguranca"}}{{template "seguranca-aba" .Security}}{{end}}
{{if eq .Tab "tempo"}}{{template "tempo-aba" .Time}}{{end}}
{{if eq .Tab "diagnostico"}}{{template "diagnostico-aba" .Diag}}{{end}}

{{if eq .Tab "hardware"}}
<div class="card"><div class="card-cab"><h2>Hardware</h2>{{if .HasInventory}}<span class="grupo-btn"><a class="btn" href="/api/v1/machines/{{.D.MachineID}}/inventory">JSON</a></span>{{end}}</div>
{{if .HWParams}}<dl class="dados">{{range .HWParams}}<dt>{{.Label}}</dt><dd>{{if .Mono}}<code>{{.Value}}</code>{{else}}{{.Value}}{{end}}</dd>{{end}}</dl>
{{if .HWSources}}<p class="muted fontes">Fontes: {{range $i, $s := .HWSources}}{{if $i}}; {{end}}{{$s}}{{end}}</p>{{end}}
{{else}}<p class="muted">O inventário desta máquina não tem a seção de hardware.</p>{{end}}
</div>
{{if .FWParams}}<div class="card"><div class="card-cab"><h2>Firmware</h2><span class="muted">só leitura</span></div>
<dl class="dados">{{range .FWParams}}<dt>{{.Label}}</dt><dd{{if .Level}} class="nivel-{{.Level}}"{{end}}>{{.Value}}</dd>{{end}}</dl>
</div>{{end}}
{{with .Wake}}<div class="card" id="wol"><div class="card-cab"><h2>Ligar pela rede (Wake on LAN)</h2><span class="muted">só leitura</span></div>
<dl class="dados"><dt>Situação</dt><dd class="nivel-{{.Level}}">{{.State}}</dd>
{{if .Blockers}}<dt>Impede</dt><dd><ul class="usuarios">{{range .Blockers}}<li>{{.}}</li>{{end}}</ul></dd>{{end}}
{{if .Notes}}<dt>Atenção</dt><dd><ul class="usuarios">{{range .Notes}}<li>{{.}}</li>{{end}}</ul></dd>{{end}}
<dt>Fast Startup</dt><dd>{{.FastStartup}}</dd>
<dt>BitLocker</dt><dd>{{.BitLocker}}</dd>
{{if .Settings}}<dt>Na BIOS</dt><dd>{{range $i, $s := .Settings}}{{if $i}}<br>{{end}}{{$s}}{{end}}</dd>{{end}}
</dl>
{{if .Adapters}}<div class="tabela"><table><thead><tr><th>Placa</th><th>MAC</th><th>Cabo</th><th>Magic Packet</th><th>Pode ligar o computador</th></tr></thead>
<tbody>{{range .Adapters}}<tr><td>{{.Name}}</td><td><code>{{.MAC}}</code></td><td>{{.Wired}}</td><td>{{.Magic}}</td><td>{{.DeviceWake}}</td></tr>{{end}}</tbody></table></div>{{end}}
</div>{{end}}
{{with .WakeOn}}<div class="card" id="ligar"><div class="card-cab"><h2>Ligar agora</h2><span class="muted">pacote mágico pela mesma sub-rede</span></div>
<p class="muted">O pacote mágico não passa pelo roteador: o patchd pede a até 3 máquinas ligadas da mesma sub-rede (com check-in nas últimas 2 horas) que o mandem, por broadcast local, para {{if .MACs}}<code>{{.MACs}}</code>{{else}}as placas com cabo desta máquina{{end}}. O pedido sai no próximo check-in de um deles (até {{$.CheckinWait}}).</p>
{{if .Pending}}<p class="aviso atencao">{{.Pending}}.</p>
{{else if .CanRequest}}<form method="post" action="/painel/maquinas/{{$.D.MachineID}}/ligar"><button type="submit">Ligar pela rede</button></form>
{{else if not .MACs}}<p class="muted">Sem MAC conhecido de uma placa com cabo: o agente ainda não mandou a rede desta máquina.</p>{{end}}
{{if .Requests}}<div class="tabela"><table><thead><tr><th>Pedido</th><th>Por</th><th>Sub-rede</th><th>Repetidores</th><th>Pacote</th><th>Máquina</th></tr></thead>
<tbody>{{range .Requests}}<tr><td class="nowrap">{{.When}}</td><td>{{.By}}</td><td><code>{{.Network}}</code></td><td>{{.Relays}}</td><td>{{.Sent}}</td><td{{if .Level}} class="nivel-{{.Level}}"{{end}}>{{.Answer}}</td></tr>{{end}}</tbody></table></div>{{end}}
</div>{{end}}
<p class="muted">Senha, parâmetros e por onde ele inicia: aba <a href="/painel/maquinas/{{.D.MachineID}}?aba=bios">BIOS</a>.</p>
<div class="card"><div class="card-cab"><h2>Rede e discos</h2>{{if .Host.Has}}<span class="muted">coletado {{.Host.Age}}</span>{{end}}</div>
{{if .Host.Has}}<dl class="dados">
<dt>IP principal</dt><dd>{{.Host.Primary}}</dd>
<dt>Check-in vindo de</dt><dd>{{.Host.Addr}}{{if .Host.AddrNote}} <span class="muted">· {{.Host.AddrNote}}</span>{{end}}</dd>
</dl>
{{if .Host.Disks}}<h3>Discos</h3><div class="tabela"><table>
<thead><tr><th>Volume</th><th>Sistema de arquivos</th><th>Tamanho</th><th>Livre</th><th>Ocupado</th></tr></thead>
<tbody>{{range .Host.Disks}}<tr><td><code>{{.Mount}}</code>{{if .Device}} <span class="muted">{{.Device}}</span>{{end}}{{if .Model}} <span class="muted">{{.Model}}{{if .Bus}} · {{.Bus}}{{end}}</span>{{end}}</td><td>{{.FS}}</td><td class="num">{{.Total}}</td><td class="num">{{.Free}}</td>
<td><span class="uso {{.Level}}" role="img" aria-label="{{.Pct}}% ocupado"><span class="w{{.Pct}}"></span></span> {{.Pct}}%</td></tr>{{end}}</tbody></table></div>{{end}}
{{if .Host.Ifs}}<h3>Interfaces</h3><div class="tabela"><table>
<thead><tr><th>Interface</th><th>Estado</th><th>MAC</th><th>IPv4</th><th>IPv6</th></tr></thead>
<tbody>{{range .Host.Ifs}}<tr><td>{{.Name}}</td><td>{{if .Up}}ativa{{else}}<span class="muted">inativa</span>{{end}}</td>
<td><code>{{.MAC}}</code>{{if .LocalMAC}} <span class="muted" title="MAC administrado localmente: bridge, VPN, container ou Wi-Fi com endereço aleatório">local</span>{{end}}</td><td>{{.IPv4}}</td><td>{{.IPv6}}</td></tr>{{end}}</tbody></table></div>{{end}}
{{range .Host.Errors}}<p class="aviso atencao">{{.}}</p>{{end}}
{{else}}<dl class="dados"><dt>Check-in vindo de</dt><dd>{{.Host.Addr}}</dd></dl>
<p class="muted">O agente desta máquina é antigo e ainda não informa rede e discos. Atualize o agente para ver estes dados.</p>{{end}}
</div>
{{end}}

{{if eq .Tab "bios"}}{{template "bios-excecao" .BIOS}}<nav class="abas" aria-label="nesta aba">{{if and .BIOSConfig .BIOSConfig.Summary}}<a href="#bios-resumo">Resumo</a>{{end}}{{if .Boot}}<a href="#boot">Inicialização</a>{{end}}{{if .BIOS}}<a href="#bios">Senha</a>{{end}}{{if .BIOSConfig}}<a href="#bios-config">Parâmetros</a>{{end}}{{if .Into}}<a href="#parar">Abrir a BIOS</a>{{end}}{{if and .BIOSConfig .BIOSConfig.Changes}}<a href="#bios-mudancas">O que mudou</a>{{end}}</nav>
{{with .BIOSConfig}}{{with .Before}}<section class="card" id="bios-antes"><h2>A senha da BIOS está no registro de antes</h2><p class="muted">Este computador foi formatado e ganhou um registro novo. A placa continua com a senha, e a guarda a tem no registro <a href="/painel/maquinas/{{.From}}?aba=bios#bios">{{.Name}}</a>, da mesma série. Sem trazê-la, o patchd não consegue mudar esta BIOS.</p>
<form class="acao" method="post" action="/painel/maquinas/{{$.D.MachineID}}/bios/herdar"><button type="submit">Trazer a senha para cá</button><span class="muted">Fica na trilha. Nada muda na placa.</span></form></section>{{end}}
{{if .Summary}}<div class="card" id="bios-resumo"><div class="card-cab"><h2>Resumo da BIOS</h2><span class="muted">os mesmos itens para qualquer marca e modelo{{if .Vendor}} · {{.Vendor}}{{end}}</span></div>
<div class="tabela"><table><thead><tr><th>Item</th><th>Nesta máquina</th><th>Padrão da BIOS</th></tr></thead>
<tbody>{{range .Summary}}<tr><td><b>{{.Item}}</b>{{if .Help}}<br><small class="muted">{{.Help}}</small>{{end}}</td>
<td><span{{if .Level}} class="nivel-{{.Level}}"{{end}}>{{.State}}</span>{{if .Detail}}<br><small class="muted">{{.Detail}}{{if .Href}} · <a href="{{.Href}}">ver o modelo</a>{{end}}</small>{{end}}</td>
<td>{{if .Standard}}<span class="nivel-{{.StdLevel}}">{{.Standard}}</span>{{else}}<span class="muted">—</span>{{end}}</td></tr>{{end}}</tbody></table></div>
{{if and $.Admin (not $.BIOS.Outside)}}<p class="muted">Para deixar o parque inteiro no padrão (senha, ligar pela rede e bloquear o pendrive), use o <a href="/painel/bios/padrao">Padrão da BIOS</a>.</p>{{end}}
</div>{{end}}{{end}}
` + bootCardTmpl + `
{{with .BIOS}}<div class="card" id="bios"><div class="card-cab"><h2>Senha</h2>{{if .On}}<span class="muted">chave de guarda <code>{{.KeyID}}</code></span>{{end}}</div>
{{if not .On}}<p class="muted">Guarda desligada: o servidor está sem a chave de guarda (<code>PATCHD_BIOS_ESCROW_KEY_FILE</code>; crie com <code>patchd-server bios keygen</code>).</p>{{end}}
{{if .Rows}}<div class="tabela"><table>
<thead><tr><th>#</th><th>Estado</th><th>Sorteada</th><th>Por</th><th>Revelações</th>{{if and .Admin .On}}<th>Ações</th>{{end}}</tr></thead>
<tbody>{{range .Rows}}<tr><td class="num">{{.ID}}</td><td><span{{if .Level}} class="nivel-{{.Level}}"{{end}}>{{.State}}</span>{{if .Result}}<br><span class="muted">{{.Result}}</span>{{end}}</td><td>{{.Created}}</td><td>{{.By}}</td><td>{{.Reveals}}</td>
{{if and $.BIOS.Admin $.BIOS.On}}<td>{{if .CanWrite}}<form class="inline" method="post" action="/painel/maquinas/{{$.D.MachineID}}/bios/{{.ID}}/gravar">{{if $.BIOS.NeedCurrent}}{{if $.BIOS.Legacy}}<input type="password" name="senha_atual" maxlength="{{$.BIOS.MaxCurrent}}" autocomplete="off" placeholder="em branco: a do Registro (.bat)" aria-label="senha atual da BIOS (em branco: o agente usa a que o .bat deixou no Registro desta máquina)">{{else if $.BIOS.FleetLabel}}<input type="password" name="senha_atual" maxlength="{{$.BIOS.MaxCurrent}}" autocomplete="off" placeholder="em branco: a padrão da {{$.BIOS.FleetLabel}}" aria-label="senha atual da BIOS (em branco: a senha padrão da {{$.BIOS.FleetLabel}})">{{else}}<input type="password" name="senha_atual" required maxlength="{{$.BIOS.MaxCurrent}}" autocomplete="off" placeholder="senha atual da BIOS" aria-label="senha atual da BIOS (a padrão do parque)">{{end}} {{end}}<button type="submit">Gravar na BIOS</button></form>{{end}}
{{if .CanResolve}}<form class="inline" method="post" action="/painel/maquinas/{{$.D.MachineID}}/bios/{{.ID}}/resolver"><span class="muted">conferida na BIOS:</span> <button class="sec" type="submit" name="valor" value="nova">A nova vale</button> <button class="sec" type="submit" name="valor" value="anterior">A anterior vale</button></form>{{end}}
{{if .CanReveal}}<form class="inline" method="post" action="/painel/maquinas/{{$.D.MachineID}}/bios/{{.ID}}/revelar"><input name="motivo" required minlength="{{$.BIOS.MinReason}}" maxlength="{{$.BIOS.MaxReason}}" placeholder="motivo (chamado, OS...)" aria-label="motivo da revelação da senha #{{.ID}}"> <button class="sec" type="submit">Revelar</button></form>{{else if .OtherKey}}<span class="muted">outra chave de guarda (<code>{{.OtherKey}}</code>)</span>{{else if not .CanWrite}}—{{end}}</td>{{end}}</tr>{{end}}</tbody></table></div>
{{else}}<p class="muted">Nenhuma senha guardada para esta máquina.</p>{{end}}
{{if .Gone}}<p class="aviso erro">Esta BIOS está sem senha. A #{{.Gone}}, que o patchd gravou, foi tirada por fora, ou a placa foi trocada.{{if .Admin}} Prepare uma nova e grave.{{end}}</p>{{end}}
{{if .Seen}}<p class="aviso atencao">Alguém já viu a senha em uso. Quando o atendimento terminar, troque: prepare uma nova e grave. A que foi vista deixa de valer.</p>{{end}}
{{if .CanPrepare}}<form method="post" action="/painel/maquinas/{{$.D.MachineID}}/bios/preparar"><p class="muted">Sorteia uma senha de 12 caracteres e a guarda cifrada. Nada muda na máquina até a gravação.</p><button class="sec" type="submit">Preparar senha nova</button></form>
{{else if and .Admin .On .Pending}}<p class="muted">A senha #{{.Pending}} está pendente: é ela que a próxima gravação usa.</p>{{end}}
{{if and .Admin .On .Pending .Blocker}}<p class="aviso atencao">Gravação indisponível: {{.Blocker}}.</p>{{else if and .Admin .On .NeedCurrent .Legacy}}<p class="muted">A BIOS já tem senha e a guarda não tem a atual, mas o Registro desta máquina tem a que o <code>.bat</code> deixou: com o campo em branco, o agente a lê na própria máquina (ela não vem para o servidor), troca pela senha da guarda e apaga a antiga do Registro. Se a BIOS recusar, o agente não repete; digite então a senha em uso.</p>{{else if and .Admin .On .NeedCurrent .FleetLabel}}<p class="muted">A BIOS já tem senha e a guarda não tem a atual: a primeira troca usa a senha padrão da {{.FleetLabel}} (Configuração › BIOS). Se esta máquina tiver outra, digite-a no campo.</p>{{else if and .Admin .On .NeedCurrent}}<p class="muted">A BIOS já tem senha e a guarda não tem a atual: na primeira troca, digite a senha em uso (a padrão do parque), ou cadastre a senha padrão do fabricante em Configuração › BIOS. Ela vai cifrada para a máquina e não fica guardada.</p>{{end}}
</div>{{end}}
{{with .BIOSConfig}}<div class="card" id="bios-config"><div class="card-cab"><h2>Parâmetros</h2>{{if .Has}}<span class="muted">{{.Total}} lidas · {{.EditableCount}} que o patchd pode mudar</span>{{end}}</div>
{{if not .Has}}<p class="muted">{{.Reason}}</p>
{{else}}
{{if and .Admin .EditableCount (not .CanEdit)}}<p class="aviso atencao">Não dá para mudar agora: {{.Blocker}}.</p>{{end}}
{{if .Groups}}{{if .CanEdit}}<form method="post" action="/painel/maquinas/{{$.D.MachineID}}/bios/configurar">{{end}}
{{range .Groups}}<h3>{{.Title}}</h3><div class="tabela"><table class="bios-cfg">
<thead><tr><th class="c-cfg">Configuração</th><th class="c-val">Como está</th>{{if $.BIOSConfig.CanEdit}}<th class="c-new">Mudar para</th>{{end}}<th>Atenção</th></tr></thead>
<tbody>{{range $row := .Rows}}<tr><td><b>{{$row.Title}}</b>{{if $row.Help}}<br><small class="muted">{{$row.Help}}</small>{{end}}{{if $row.Plain}}<br><small class="muted">na BIOS: {{$row.Name}}</small>{{else if $row.Path}}<br><small class="muted">{{$row.Path}}</small>{{end}}</td>
<td>{{$row.ValueText}}{{if ne $row.ValueText $row.Value}}<br><small class="muted">{{$row.Value}}</small>{{end}}</td>
{{if $.BIOSConfig.CanEdit}}<td><input type="hidden" name="n{{$row.Index}}" value="{{$row.Name}}"><select name="v{{$row.Index}}" aria-label="mudar {{$row.Title}} para">{{range $row.Choices}}<option value="{{.Value}}"{{if eq .Value $row.Value}} selected{{end}}>{{.Label}}</option>{{end}}</select></td>{{end}}
<td>{{if $row.Risk}}<span class="nivel-atencao">cuidado</span>{{if $row.Note}}: {{$row.Note}}{{end}}{{else}}<span class="muted">—</span>{{end}}</td></tr>{{end}}</tbody></table></div>{{end}}
{{if .CanEdit}}<div class="lote">
<input name="motivo" required minlength="{{.MinReason}}" maxlength="{{.MaxReason}}" placeholder="Motivo (chamado, OS...)" aria-label="motivo da alteração">
{{if .HasRisk}}<label><input type="checkbox" name="confirmo" value="1"> confirmo as mudanças marcadas com "cuidado"</label>{{end}}
<button type="submit">Pedir alteração</button>
<span class="muted">Só vai o que você mudou (até 20 por vez). A máquina confere de novo na própria BIOS, pausa o BitLocker até o próximo reinício (se ele estiver ligado) e grava com a senha guardada pelo patchd. As mudanças valem quando o computador reiniciar; o patchd não reinicia sozinho.</span>
</div></form>{{end}}
{{if and .Admin .EditableCount}}<p><a href="/painel/maquinas/{{$.D.MachineID}}/bios/iguais">Deixar os iguais com a BIOS deste →</a></p>{{end}}
{{else}}<p class="muted">Nenhuma configuração desta BIOS está entre as que o patchd pode mudar (ligar e desligar, inicialização, segurança, portas e dispositivos), ou estão todas bloqueadas na própria BIOS.</p>{{end}}
{{if .Others}}<details><summary>As outras {{len .Others}} configurações (só para consulta)</summary><div class="tabela"><table>
<thead><tr><th>Configuração</th><th>Como está</th><th>Opções</th></tr></thead>
<tbody>{{range .Others}}<tr><td>{{if .Plain}}<b>{{.Title}}</b><br><small class="muted">na BIOS: {{.Name}}</small>{{else}}{{.Name}}{{if .Path}}<br><small class="muted">{{.Path}}</small>{{end}}{{end}}{{if .ReadOnly}}<br><small class="muted">bloqueada na própria BIOS</small>{{end}}</td><td>{{.ValueText}}</td><td class="muted">{{.Possible}}</td></tr>{{end}}</tbody></table></div></details>{{end}}
{{end}}
</div>
{{if .Recent}}<div class="card"><div class="card-cab"><h2>Alterações pedidas</h2><a href="/painel/maquinas/{{$.D.MachineID}}?aba=tarefas">todas as tarefas</a></div><div class="tabela"><table>
<thead><tr><th>Tarefa</th><th>Situação</th><th>Pedido</th><th>Por</th><th>O que foi pedido</th><th>Resultado</th></tr></thead>
<tbody>{{range .Recent}}<tr><td class="num">{{.ID}}</td><td><span class="estado {{.State}}">{{.StateLabel}}</span></td><td>{{.Created}}</td><td>{{.By}}</td><td>{{range $i, $c := .Changes}}{{if $i}}<br>{{end}}{{$c}}{{end}}</td><td class="muted">{{.Detail}}</td></tr>{{end}}</tbody></table></div></div>{{end}}{{end}}
{{with .Into}}<section class="card" id="parar"><h2>Abrir a BIOS sem procurar a tecla</h2>
{{if .Missing}}<p class="muted">Ainda não dá nesta máquina: {{.Missing}}.</p>{{else}}
<p class="muted">Para quem está na frente do computador. Ele reinicia, para na tela da BIOS e <b>fica fora da rede até alguém sair dela</b>. Serve no lugar de F2, F10 ou Del. O pedido vale por 20 minutos.</p>{{if and .Windows (not (and $.Boot $.Boot.Able))}}
<p class="muted">Quer só escolher o pen drive, no lugar de F12? Na tela de entrada do Windows, segure <b>Shift</b> e clique em <b>Reiniciar</b>; depois, <i>Usar um dispositivo</i>.</p>{{end}}
<form method="post" action="/painel/maquinas/{{$.D.MachineID}}/bios/parar">
<input type="hidden" name="tela" value="bios">
{{if .BitLocker}}<p class="aviso atencao">O disco está protegido pelo BitLocker. Se a mudança na BIOS mexer na inicialização, o Windows pode pedir a chave de recuperação: tenha-a à mão.</p>{{end}}
<div class="lote"><label>Aviso <select name="aviso">{{range .Delays}}<option value="{{.}}">{{.}} min</option>{{end}}</select></label>
<label><input type="checkbox" name="ciente" value="1" required> há alguém na frente deste computador{{if .Active}}, e quem está usando sabe{{end}}</label>
<button type="submit">Reiniciar e parar na BIOS</button></div></form>{{end}}</section>{{end}}
{{with .BIOSConfig}}{{if .Changes}}<div class="card" id="bios-mudancas"><div class="card-cab"><h2>O que mudou nesta BIOS</h2><a href="/painel/bios/mudancas">no parque</a></div>
<div class="tabela"><table><thead><tr><th>Quando</th><th>O que mudou</th><th>De onde veio</th></tr></thead><tbody>{{range .Changes}}<tr><td>{{.When}}</td>` + biosChangeCells + `</tr>{{end}}</tbody></table></div>
{{if .CanEdit}}{{range $n, $g := .Changes}}{{if .Undo}}<details><summary>Desfazer {{if eq (len .Undo) 1}}a mudança{{else}}{{len .Undo}} mudanças{{end}} de {{.When}}</summary>
<form method="post" action="/painel/maquinas/{{$.D.MachineID}}/bios/configurar"><p>{{range $i, $u := .Undo}}{{if $i}}<br>{{end}}{{$u.Text}}<input type="hidden" name="n{{$i}}" value="{{$u.Name}}"><input type="hidden" name="v{{$i}}" value="{{$u.Value}}">{{end}}</p>
<div class="lote"><input name="motivo" required minlength="{{$.BIOSConfig.MinReason}}" maxlength="{{$.BIOSConfig.MaxReason}}" placeholder="Motivo (chamado, OS...)" aria-label="motivo para desfazer a mudança {{$n}}">
{{if .UndoRisk}}<label><input type="checkbox" name="confirmo" value="1" required> confirmo: há mudança que pede cuidado</label>{{end}}
<button type="submit">Voltar ao que era</button> <span class="muted">Vale quando o computador reiniciar.</span></div></form></details>{{end}}{{end}}{{end}}</div>{{end}}{{end}}{{end}}

{{if eq .Tab "desempenho"}}{{with .Perf}}
<div class="card"><div class="card-cab"><h2>Desempenho</h2>{{if .At}}<span class="muted">última medida {{.At}} · {{if .Live}}atualiza sozinha a cada minuto · <a href="{{.StopHref}}">parar</a>{{else}}<a href="{{.LiveHref}}">atualizar sozinha</a>{{end}}</span>{{end}}</div>
{{if .Gauges}}<div class="aovivo-gauges perf-agora" aria-label="a medida mais recente">{{range .Gauges}}{{template "gauge" .}}{{end}}</div>{{else if .Has}}<p class="muted">A última medida é de antes do intervalo de check-in: sem mostradores (a máquina está desligada ou sem falar com o servidor).</p>{{end}}
{{if not .Has}}<p class="muted">Nenhuma medida desta máquina ainda: o agente manda o desempenho a partir desta versão (atualize o agente), no check-in seguinte.</p>
{{else}}
<nav class="abas" aria-label="período">{{range .Periods}}<a href="{{.Href}}"{{if .Active}} class="ativa" aria-current="page"{{end}}>{{.Label}}</a>{{end}}</nav>
<div class="graficos">{{range .Charts}}{{template "perf-grafico" .}}{{end}}</div>
<p class="muted legenda-geral">{{if .Hourly}}Média por hora; a dica mostra também o pico do intervalo.{{else}}Uma medida por minuto.{{end}} Passe o mouse sobre um gráfico para ver os valores. A linha tracejada vermelha é o limite do alerta; a faixa vermelha, um alerta aberto.</p>
{{if .Table}}<details class="tabela-grafico"><summary>Ver os valores em tabela</summary><div class="tabela"><table>
<thead><tr><th>Intervalo</th><th>CPU (média)</th><th>Memória (média)</th><th>Disco (menor livre)</th></tr></thead>
<tbody>{{range .Table}}<tr><td class="nowrap">{{.When}}</td><td class="num">{{.CPU}}</td><td class="num">{{.Mem}}</td><td class="num">{{.Disk}}</td></tr>{{end}}</tbody></table></div></details>{{end}}
{{end}}
</div>
<div class="card"><div class="card-cab"><h2>Alertas desta máquina</h2><a href="/painel/alertas">todos os alertas</a></div>
{{if .Alerts}}<div class="tabela"><table><thead><tr><th>Medida</th><th>Aberto em</th><th>Duração</th><th>Pico</th><th>Último</th><th>Estado</th></tr></thead>
<tbody>{{range .Alerts}}<tr><td>{{.Label}}</td><td>{{.Opened}}</td><td>{{.Duration}}</td><td class="num">{{.Peak}}</td><td class="num">{{.Last}}</td><td><span class="nivel-{{.Level}}">{{.State}}</span>{{if .Closed}}<br><span class="muted">{{.Closed}}</span>{{end}}{{if .Ack}}<br><span class="muted">{{.Ack}}</span>{{end}}</td></tr>{{end}}</tbody></table></div>
{{else}}<p class="muted">Nenhum alerta nos últimos 90 dias.</p>{{end}}
<p class="muted">Abre com: {{.Policy}}.</p></div>
{{end}}{{end}}

{{if eq .Tab "software"}}
{{if .Forbidden}}<div class="card"><div class="card-cab"><h2>Programas não autorizados aqui</h2><span class="muted">pela lista de Inventário › Não autorizados</span></div><ul class="achados">{{range .Forbidden}}<li class="{{if .Allowed}}ok{{else}}grave{{end}}"><b>{{.Name}}</b> <code>{{.Version}}</code> · {{.Scope}} · visto desde {{.Since}}{{if .Allowed}} <span class="nivel-pill ok">exceção</span>{{end}}{{if .Why}}<br><span class="muted">{{.Why}}</span>{{end}}<br><a href="{{.RuleOwn}}">{{if $.Admin}}Remover ou autorizar{{else}}Ver a regra{{end}}</a></li>{{end}}</ul></div>{{end}}
{{with .Software.Install}}<div class="card" id="instalar"><div class="card-cab"><h2>Instalar um programa</h2><a href="/painel/linux/programas">a lista de programas</a></div>
{{if .Problem}}<p class="muted">Ainda não dá: {{.Problem}}.</p>{{else}}
{{if .Apps}}<form class="acao" method="post" action="/painel/maquinas/{{$.D.MachineID}}/software/instalar"><select name="app" required aria-label="programa a instalar"><option value="">Escolha o programa</option>{{range .Apps}}<option value="{{.ID}}">{{.Name}}</option>{{end}}</select> <button type="submit">Instalar</button></form>
{{else}}<p class="muted">Este computador já tem todos os programas da lista.</p>{{end}}
<p class="muted nota">Vem dos repositórios que o computador já tem, sem aviso na tela e sem reiniciar. Se for preciso tirar outro programa, nada se instala, e o resultado diz qual.</p>
{{if .Any}}<details><summary>Outro, pelo nome do pacote</summary><form class="acao" method="post" action="/painel/maquinas/{{$.D.MachineID}}/software/instalar"><select name="origem" aria-label="de onde vem">{{if .Native}}<option value="{{.Native}}">{{.Native}}</option>{{end}}{{if .Snap}}<option value="snap">Snap</option>{{end}}{{if .Flatpak}}<option value="flatpak">Flatpak</option>{{end}}</select> <input name="pacote" required maxlength="200" autocomplete="off" autocapitalize="off" spellcheck="false" placeholder="hplip-gui" aria-label="nome do pacote"> <button class="sec" type="submit">Instalar</button> <span class="muted">vários, separados por espaço</span></form></details>{{end}}{{end}}</div>{{end}}
<div class="card"><div class="card-cab"><h2>Software instalado</h2>{{if .Software.Collected}}<span class="muted">inventário coletado em {{.Software.Collected}}</span>{{end}}</div>
{{if .Software.Total}}<form class="busca" method="get" action="/painel/maquinas/{{.D.MachineID}}">
<input type="hidden" name="aba" value="software">
<input type="search" name="q" value="{{.Software.Q}}" maxlength="100" placeholder="Nome, fabricante ou versão" aria-label="buscar software">
<button type="submit">Buscar</button>{{if .Software.Q}} <a href="/painel/maquinas/{{.D.MachineID}}?aba=software">Limpar</a>{{end}}
</form>
{{with .Software}}{{if and .Programs (not .Q)}}<p class="muted">{{if .All}}Todos os {{.Packages}} pacotes, com as peças do sistema. <a href="{{.ProgramsHref}}">Só {{if eq .Programs 1}}o programa{{else}}os {{.Programs}} programas{{end}} do menu</a>{{else}}{{if eq .Programs 1}}O programa que aparece{{else}}Os {{.Programs}} programas que aparecem{{end}} no menu deste computador. <a href="{{.PackagesHref}}">Ver todos os {{.Packages}} pacotes</a>. A busca procura em todos.{{end}}</p>{{end}}{{end}}
{{if .Software.RemoveNote}}<p class="muted">{{.Software.RemoveNote}}</p>{{end}}
{{if .Software.Rows}}<div class="tabela"><table>
<thead><tr><th>Nome</th><th>Versão</th><th>Fabricante</th><th>Instalado em</th><th>Escopo</th><th>Arquitetura</th>{{if .Software.CanRemove}}<th>Remover</th>{{end}}</tr></thead>
<tbody>{{range .Software.Rows}}<tr><td>{{if .Title}}{{.Title}}{{else}}{{.Name}}{{end}}{{if .Store}} <span class="muted">· {{.Store}}</span>{{end}}{{if .Kind}} <span class="muted">· {{.Kind}}</span>{{end}}{{if .Title}}<div class="muted nota"><code>{{.Name}}</code></div>{{end}}</td><td><code>{{.Version}}</code></td><td>{{.Publisher}}</td><td>{{.Installed}}</td><td>{{.Scope}}</td><td>{{.Arch}}</td>{{if $.Software.CanRemove}}<td>{{if .Removable}}<details class="excluir"><summary>Remover</summary><form method="post" action="/painel/maquinas/{{$.D.MachineID}}/software/remover"><input type="hidden" name="nome" value="{{.Name}}"><input type="hidden" name="chave" value="{{.Key}}"><button class="perigo" type="submit">Remover {{if .Title}}{{.Title}}{{else}}{{.Name}}{{end}}</button> <span class="muted">{{$.Software.RemoveHow}}</span></form></details>{{else}}<span class="muted">—</span>{{end}}</td>{{end}}</tr>{{end}}</tbody></table></div>
<nav class="paginas" aria-label="páginas"><span class="muted">{{.Software.Shown}}</span>{{if .Software.Prev}}<a href="{{.Software.Prev}}">‹ anterior</a>{{end}}{{if .Software.Next}}<a href="{{.Software.Next}}">próxima ›</a>{{end}}</nav>
{{else}}<p class="muted">Nenhum software com esse filtro.</p>{{end}}
{{else}}<p class="muted">{{if .HasInventory}}O inventário desta máquina não lista software.{{else}}Nenhum inventário recebido desta máquina.{{end}}</p>{{end}}
</div>
{{end}}

{{if eq .Tab "pendencias"}}
{{if .DeliveryText}}<p class="aviso{{if .DeliveryWarn}} atencao{{end}}">{{.DeliveryText}}</p>{{end}}
<div class="card"><div class="card-cab"><h2>Pendências</h2>{{if .Items}}<span class="grupo-btn"><a class="btn" href="/painel/maquinas/{{.D.MachineID}}/pendencias.csv">CSV</a><a class="btn" href="/api/v1/machines/{{.D.MachineID}}/compliance">JSON</a></span>{{end}}</div>
{{if .Items}}{{if .CanUpdate}}<form method="post" action="/painel/maquinas/{{.D.MachineID}}/atualizar">{{end}}<div class="tabela"><table>
<thead><tr>{{if .CanUpdate}}<th></th>{{end}}<th>Explorada</th><th>Item</th><th>Severidade</th><th>Instalado</th><th>Corrigido em</th><th>Aprovação</th><th>Observação</th></tr></thead>
<tbody>{{range .Items}}<tr>{{if $.CanUpdate}}<td>{{if .CanPick}}<input type="checkbox" name="item" value="{{.ID}}" aria-label="atualizar {{.ID}}" title="{{range $i, $p := .Packages}}{{if $i}}, {{end}}{{$p}}{{end}}">{{end}}</td>{{end}}
<td>{{if .Exploited}}<span class="expl">sim</span>{{end}}</td><td><code>{{.ID}}</code></td>
<td>{{.Severity}}</td><td>{{.Installed}}</td><td>{{.FixedIn}}</td>
<td>{{if .Approved}}<a href="{{.Href}}"><span class="estado em_dia">aprovado</span></a>{{else}}<a href="{{.Href}}">aguardando aprovação</a>{{end}}</td><td>{{.Note}}</td></tr>{{end}}</tbody></table></div>
{{if .NeedApproval}}<p class="aviso atencao">Nenhuma pendência desta máquina está aprovada. Só item aprovado em <a href="/painel/patch">Patch</a> pode ser atualizado: abra o item, confira os sistemas afetados e aprove.</p>{{end}}
{{if .CanUpdate}}<div class="lote">
<label><input type="radio" name="quando" value="agora" checked> agora</label>
{{if .Window}}<label><input type="radio" name="quando" value="janela"> na próxima janela do prédio</label>{{end}}
<button type="submit">Atualizar marcados</button>
<span class="muted">Só as aprovadas em Patch podem ser marcadas. Instala os pacotes binários das fontes marcadas pelo apt, pelo dnf ou pelo zypper; o agente confere na busca dele antes, e o resultado vem da busca seguinte. Não reinicia a máquina.</span>
</div></form>{{end}}
{{if .More}}<p class="muted">E mais {{.More}}: a lista completa está no CSV.</p>{{end}}
{{else}}<p class="muted">Nenhuma pendência na última avaliação.</p>{{end}}
</div>
{{with .WinUpdate}}<div class="card"><div class="card-cab"><h2>Atualizações do Windows pelo patchd</h2><span class="muted">busca de {{.ScanAt}}</span></div>
{{if .Problem}}<p class="aviso erro">{{.Problem}}</p>{{end}}
{{if .Rows}}<div class="tabela"><table>
<thead><tr><th>Atualização</th><th>Corrige até</th><th>CVEs aprovadas</th><th>Aguardando aprovação</th><th>Na busca desta máquina</th></tr></thead>
<tbody>{{range .Rows}}<tr><td><code>KB{{.KB}}</code>{{if and $.Admin .Approved}} <a class="muted" href="{{.CampaignHref}}">campanha por prédio</a>{{end}}</td><td>{{.FixedIn}}</td><td class="num">{{.Approved}}{{if .Exploit}} <span class="expl">{{.Exploit}} explorada(s)</span>{{end}}</td>
<td class="num">{{if .Waiting}}<a href="{{.WaitingHref}}">{{.Waiting}}</a>{{else}}0{{end}}</td>
<td><span class="estado {{.Class}}">{{.Label}}</span>{{if .Note}}<div class="muted nota">{{.Note}}</div>{{end}}</td></tr>{{end}}</tbody></table></div>
{{else}}<p class="muted">Nenhuma correção do Windows pendente nesta máquina na avaliação de agora.</p>{{end}}
{{if .Open}}<p class="muted">Instalação em aberto: <a href="/painel/maquinas/{{$.D.MachineID}}?aba=tarefas">job {{.Open}}</a>.</p>{{end}}
{{if .CanInstall}}<form class="lote" method="post" action="/painel/maquinas/{{$.D.MachineID}}/windows/instalar">
<label><input type="radio" name="quando" value="agora" checked> agora</label>
{{if $.Window}}<label><input type="radio" name="quando" value="janela"> na próxima janela do prédio</label>{{end}}
<button type="submit">Instalar {{range $i, $k := .Installable}}{{if $i}}, {{end}}KB{{$k}}{{end}}</button>
<span class="muted">Instala pelo Windows Update da própria máquina, da fonte da política (WSUS), só os KBs com CVE aprovada em Patch que a busca mostra pendentes. Não reinicia: o reinício é o bloco abaixo. O resultado vem da busca seguinte.</span>
</form>{{end}}
</div>{{end}}
{{with .MacUpdate}}<div class="card" id="macos"><div class="card-cab"><h2>Atualizações do macOS</h2><span class="muted">busca de {{.ScanAt}}</span></div>
{{if .Problem}}<p class="aviso erro">{{.Problem}}</p>{{end}}
{{with .Order}}<p class="aviso {{.Class}}"><b>{{.Title}}:</b> {{.Text}}</p>{{end}}
{{if .Rows}}<form method="post" action="/painel/maquinas/{{$.D.MachineID}}/macos/atualizar">
<div class="tabela"><table>
<thead><tr>{{if .CanAsk}}<th>Atualizar</th>{{end}}<th>Atualização</th><th>Tamanho</th><th>Reinicia</th><th>CVEs aprovadas</th><th>Aguardando aprovação</th><th>Situação</th></tr></thead>
<tbody>{{$ask := .CanAsk}}{{range .Rows}}<tr>{{if $ask}}<td>{{if .CanAsk}}<input type="checkbox" name="item" value="{{.Label}}" aria-label="atualizar {{.Name}}"{{if .Checked}} checked{{end}}>{{end}}</td>{{end}}<td>{{.Name}}</td><td class="num">{{if .Size}}{{.Size}}{{else}}—{{end}}</td><td>{{if .Restart}}sim{{else}}não{{end}}</td>
<td class="num">{{if .System}}{{.Approved}}{{if .Exploit}} <span class="expl">{{.Exploit}} explorada(s)</span>{{end}}{{else}}—{{end}}</td><td class="num">{{if .Waiting}}<a href="{{.WaitingHref}}">{{.Waiting}}</a>{{else if .System}}0{{else}}—{{end}}</td>
<td><span class="estado {{.Class}}">{{.State}}</span>{{if .Note}}<div class="muted nota">{{.Note}}</div>{{end}}</td></tr>{{end}}</tbody></table></div>
{{if .CanAsk}}<div class="lote"><label><input type="radio" name="quando" value="agora" checked> agora</label>
{{if $.Window}}<label><input type="radio" name="quando" value="janela"> na próxima janela do prédio{{if .Alone}} (instala e reinicia se ninguém estiver com a sessão aberta){{end}}</label>{{end}}
{{if .Alone}}<label><input type="checkbox" name="sozinho" value="1"> agora, pode instalar e reiniciar se ninguém estiver com a sessão aberta</label>{{end}}
<label>A pessoa escolhe a hora em até <select name="prazo">{{$day := .Day}}{{range .Days}}<option value="{{.}}"{{if eq . $day}} selected{{end}}>{{.}} dias</option>{{end}}</select></label>
<button type="submit">Atualizar o que está marcado</button>
<span class="muted">O Mac cuida do resto em segundo plano: instala o que não reinicia e baixa a versão nova na tomada, com espaço e fora do celular da pessoa. O sistema, quem usa o Mac autoriza na hora que escolher{{if .Alone}}, se ele não puder instalar sozinho{{end}}; a Central lembra. Ninguém digita senha no patchd.</span></div>{{end}}
</form>
{{else if not .Problem}}<p class="muted">A lista da Apple não mostra nada para este Mac.</p>{{end}}
{{if .Open}}<p class="muted">Encomenda a caminho do Mac: <a href="/painel/maquinas/{{$.D.MachineID}}?aba=tarefas">job {{.Open}}</a>.</p>{{end}}
{{if .Old}}<p class="aviso atencao">O agente deste Mac ainda não cuida da atualização do macOS: atualize o agente.</p>{{end}}
{{if .Who}}<p class="{{if .NoOwner}}aviso erro{{else}}muted{{end}}">{{.Who}}</p>{{end}}
</div>{{end}}
{{if or .ThirdParty .ThirdPartyCurrent}}<div class="card"><div class="card-cab"><h2>Programas de terceiros</h2><span class="muted">{{.ThirdPartyCurrent}} em dia</span></div>
{{if .ThirdParty}}<div class="tabela"><table>
<thead><tr><th>Programa</th><th>Como aparece no inventário</th><th>Instalada</th><th>Referência</th><th>Situação</th><th>Escopo</th></tr></thead>
<tbody>{{range .ThirdParty}}<tr><td><a href="{{.Href}}">{{.Program}}</a></td><td>{{.Name}}</td><td><code>{{.Installed}}</code></td><td>{{if .Reference}}<code>{{.Reference}}</code>{{else}}—{{end}}</td>
<td><span class="estado {{.Class}}">{{.Label}}</span>{{if .Origin}}<div class="muted nota">{{.Origin}}</div>{{end}}</td><td>{{.ScopeLabel}}</td></tr>{{end}}</tbody></table></div>
{{else}}<p class="muted">Todos os programas de terceiros identificados estão em dia.</p>{{end}}
</div>{{end}}
{{with .TPUpdate}}<div class="card"><div class="card-cab"><h2>Atualização pelo patchd</h2><span class="muted">{{.Updates}} para atualizar</span></div>
<div class="tabela"><table>
<thead><tr><th>Programa</th><th>Instalado</th><th>Decisão</th><th>Ação</th></tr></thead>
<tbody>{{range .Rows}}<tr><td><a href="{{.Href}}">{{.Program}}</a></td><td><code>{{.Installed}}</code></td>
<td><span class="estado {{.Class}}">{{.Label}}</span><div class="muted nota">{{.Reason}}</div></td>
<td>{{if .CanInstall}}<form method="post" action="/painel/maquinas/{{$.D.MachineID}}/terceiros/atualizar"><input type="hidden" name="app" value="{{.App}}"><button type="submit">Atualizar para {{.Target}}</button></form>{{else if .ActionHref}}<a href="{{.ActionHref}}">{{.Action}}</a>{{else if .Action}}<span class="muted">{{.Action}}</span>{{else}}—{{end}}</td></tr>{{end}}</tbody></table></div>
{{if .Mac}}<p class="muted">No Mac, quem instala é o Installomator: o agente baixa do servidor o script fixado pelo patchd (versão {{.MacVersion}}, conferido pelo SHA-256), e ele baixa a versão mais nova do fabricante, confere o Team ID da assinatura da Apple e instala, sem aviso na tela. Com o programa aberto, o job volta adiado. O job só conclui se o inventário mostrar a versão aprovada ou uma mais nova. Uma instalação por vez.</p>
{{else}}<p class="muted">O plano usa o último inventário e os instaladores guardados no servidor (o mesmo do <code>package plan</code>). Atualizar cria um job assinado: o agente baixa o instalador do servidor, confere o SHA-256 e a assinatura, instala em silêncio e manda o inventário; o job só conclui se o inventário mostrar a versão nova. Só versão aprovada na página do programa, uma instalação por vez.</p>{{end}}
</div>{{end}}
{{if .CanReboot}}<section><h2>Reiniciar</h2>
{{if .MacRestart}}<p class="muted">O agente avisa quem estiver usando o Mac e, um minuto e meio antes, pede aos programas que fechem. Se algum pedir para salvar e continuar aberto, o reinício é cancelado, e o resultado diz qual foi.{{if .FileVault}} <b>O FileVault está ligado:</b> depois de reiniciar, este Mac só volta à rede quando alguém digitar a senha na tela. Sem ninguém na frente dele, o agente recusa.{{end}}</p>
{{else}}<p class="muted">A última busca mostra reinício pendente. O agente confere de novo, avisa quem estiver na máquina (Windows: aviso na tela com o prazo; Linux: mensagem nos terminais e bloqueio de login nos 5 minutos finais) e reinicia; o resultado vem da busca depois do boot. Um administrador na máquina pode cancelar (<code>shutdown /a</code> no Windows, <code>shutdown -c</code> no Linux).</p>{{end}}
{{if .Host.UsersKnown}}<p>{{if .Host.Users}}Conectados agora <span class="muted">(coletado {{.Host.Age}})</span>: {{range $i, $u := .Host.Users}}{{if $i}}; {{end}}{{if $u.Name}}{{$u.Name}}{{else}}<code>{{$u.Account}}</code>{{end}} <span class="muted">({{$u.Session}}{{if not $u.Active}}, desconectada{{end}})</span>{{end}}{{else}}Ninguém conectado <span class="muted">(coletado {{.Host.Age}})</span>.{{end}}</p>{{end}}
<form class="lote" method="post" action="/painel/maquinas/{{.D.MachineID}}/reiniciar">
{{if .Host.Active}}<label><input type="checkbox" name="ciente" value="1"> sei que há gente conectada ({{.Host.Active}} {{if eq .Host.Active 1}}sessão ativa{{else}}sessões ativas{{end}}) e quero reiniciar agora</label>{{end}}
{{if .MacRestart}}<label><input type="checkbox" name="forcar" value="1"> reiniciar mesmo com algo por salvar{{if .FileVault}}, e mesmo sem ninguém para digitar a senha{{end}}</label>{{end}}
<label>Aviso <select name="aviso">{{range .Delays}}<option value="{{.}}" {{if eq . 15}}selected{{end}}>{{.}} min</option>{{end}}</select></label>
<label><input type="radio" name="quando" value="agora" checked> agora</label>
{{if .Window}}<label><input type="radio" name="quando" value="janela"> na próxima janela do prédio</label>{{end}}
<label><input type="radio" name="quando" value="horario"> em horário marcado:</label>
<label>a partir de <input type="datetime-local" name="inicio" value="{{.RebootAt}}" aria-label="início do reinício"></label>
<label>vale por <select name="validade" aria-label="por quanto tempo o pedido vale">{{range .RebootValid}}<option value="{{.Minutes}}" {{if eq .Minutes 180}}selected{{end}}>{{.Label}}</option>{{end}}</select></label>
<label><input type="checkbox" name="ligar" value="1"> ligar pela rede 10 min antes</label>
<button type="submit">Reiniciar com aviso</button>
<span class="muted">Horário no fuso {{.PanelTZ}}. A máquina reinicia no primeiro check-in dentro desse intervalo; se ficar desligada o tempo todo, o pedido vence sem reiniciar. Em horário marcado não se pede a confirmação de sessões ativas: o horário é o combinado.</span></form></section>{{end}}
{{end}}

{{if eq .Tab "tarefas"}}
<div class="card"><div class="card-cab"><h2>Tarefas</h2></div>
{{if .Support}}{{if .JobsOn}}<form class="acao" method="post" action="/painel/maquinas/{{.D.MachineID}}/buscar">
<button type="submit">Buscar atualizações agora</button>
<span class="muted">Cria um job assinado; o agente busca no próximo check-in e o resultado aparece aqui.</span></form>
{{else}}<p class="muted">Pedir a busca pelo painel exige a chave de jobs no servidor (PATCHD_JOB_SIGNING_KEY_FILE).</p>{{end}}{{end}}
{{if .Jobs.Rows}}{{template "jobs-tabela" .Jobs}}{{else}}<p class="muted">Nenhum job para esta máquina.</p>{{end}}
</div>
{{if .CanHTTPS}}<section><h2>Passar para HTTPS</h2>
<p class="muted">O último check-in desta máquina chegou pela porta HTTP de transição. O job leva, assinado, o endereço <code>{{.PublicURL}}</code>; o agente entrega o resultado por ele (certificado conferido e credencial aceita) e só então grava o endereço novo. Se não der, ele continua no endereço atual e o motivo aparece no job.</p>
<form class="acao" method="post" action="/painel/maquinas/{{.D.MachineID}}/https"><button type="submit">Passar para HTTPS</button></form></section>{{end}}
{{end}}
{{if eq .Tab "terminal"}}{{with .Terminal}}
<div class="card" id="terminal"><div class="card-cab"><h2>Terminal do administrador</h2><span class="acoes"><a href="/painel/terminal?maquina={{.MachineID}}">histórico completo</a></span></div>
{{if .Why}}<p class="aviso atencao">{{.Why}}</p>{{end}}
<p class="muted">Um comando por vez, com a conta do agente (SYSTEM no Windows, root no Linux), sem teclado: o que pedir uma resposta fica sem ela. Cada comando começa na raiz do disco; para mudar de pasta, use <code>cd PASTA; comando</code> na mesma linha. <b>Tudo fica registrado</b> (quem, quando, o texto, o código de saída e a saída) por 365 dias: <b>não digite senha</b> na linha de comando.</p>
{{if .Rows}}<div class="terminal" role="log" aria-label="comandos e saídas">{{range .Rows}}<div class="term-item"><div class="term-cab"><span class="term-prompt">{{.Prompt}}</span> <span class="term-cmd">{{.Command}}</span></div>
<div class="term-meta">{{.User}} · {{.When}} · <span class="job {{.Class}}">{{.State}}</span>{{if .Note}} · {{.Note}}{{end}}</div>
{{if .HasOutput}}<pre class="term-saida">{{.Output}}</pre>{{else if not .Pending}}<pre class="term-saida vazia">(sem saída)</pre>{{end}}</div>{{end}}</div>
{{if .Refresh}}<p class="muted">Esperando a máquina: a página se atualiza sozinha a cada 3 segundos.</p>{{else if .Pending}}<p class="muted">A máquina ainda não respondeu (desligada, ou sem o canal em tempo real): <a href="/painel/maquinas/{{.MachineID}}?aba=terminal#terminal">atualizar</a>. O comando expira em 10 minutos.</p>{{end}}
{{else}}<p class="muted">Nenhum comando nesta máquina ainda.</p>{{end}}
{{if not .Why}}{{if .Session}}
<form class="term-form" method="post" action="/painel/maquinas/{{.MachineID}}/terminal/comando">
<select name="shell" aria-label="interpretador">{{range .Shells}}<option value="{{.Value}}" {{if .Selected}}selected{{end}}>{{.Label}}</option>{{end}}</select>
<input type="text" name="comando" maxlength="{{.MaxLen}}" required autofocus autocomplete="off" spellcheck="false" placeholder="comando" aria-label="comando">
<select name="tempo" aria-label="tempo máximo">{{range .Timeouts}}<option value="{{.}}" {{if eq . $.Terminal.Timeout}}selected{{end}}>até {{.}} s</option>{{end}}</select>
<button type="submit">Executar</button></form>
<form class="lote" method="post" action="/painel/maquinas/{{.MachineID}}/terminal/fechar"><span class="muted">Sessão aberta até {{.Until}} (cada comando renova por 15 min). Motivo: {{.Reason}}</span> <button class="sec" type="submit">Fechar a sessão</button></form>
{{else}}
<form class="formulario" method="post" action="/painel/maquinas/{{.MachineID}}/terminal/abrir">
<div class="campo"><label for="motivo">Motivo para abrir o terminal nesta máquina</label><input id="motivo" name="motivo" type="text" required minlength="{{.MinR}}" maxlength="{{.MaxR}}" placeholder="ex.: chamado 12345, conferir o serviço de impressão">
<span class="muted">Obrigatório, de {{.MinR}} a {{.MaxR}} caracteres. Fica na auditoria, junto de cada comando, e a lista de notificações recebe um e-mail. A sessão vale 15 minutos sem comando.</span></div>
<div class="acoes"><button type="submit">Abrir o terminal</button></div></form>
{{end}}{{end}}</div>
{{end}}{{end}}
{{template "fim"}}{{end}}

{{define "jobs-tabela"}}<div class="tabela"><table>
<thead><tr><th>Execução</th>{{if not .MachineID}}<th>Máquina</th>{{end}}<th>Tipo</th><th>Estado</th><th>Resultado</th><th>Pedida</th><th>Janela</th><th>Entregue</th><th>Encerrada</th>{{if .Admin}}<th></th>{{end}}</tr></thead>
<tbody>{{range .Rows}}<tr><td class="num">{{.ID}}</td>
{{if not $.MachineID}}<td class="nowrap"><a href="/painel/maquinas/{{.MachineID}}">{{.Name}}</a><br><small class="muted"><code>{{.Short}}</code></small></td>{{end}}
<td>{{.Type}}</td><td><span class="job {{.State}}">{{.StateLabel}}</span></td><td class="detalhe">{{template "leia-mais" (leia .Detail)}}</td>
<td class="nowrap">{{.Created}}<br><small class="muted">{{.By}}</small></td><td>{{.Window}}</td><td class="nowrap">{{.Delivered}}</td><td class="nowrap">{{.Finished}}</td>
{{if $.Admin}}<td>{{if .CanCancel}}<form method="post" action="/painel/jobs/{{.ID}}/cancelar">{{if $.MachineID}}<input type="hidden" name="maquina" value="{{$.MachineID}}">{{end}}<button class="perigo" type="submit">Cancelar</button></form>{{end}}</td>{{end}}
</tr>{{end}}</tbody></table></div>{{end}}

{{define "jobs"}}{{template "topo" .}}
<h1>Execuções</h1>
{{template "automacao-abas" "jobs"}}
<div class="card"><div class="card-cab"><h2>Mais recentes</h2><span class="muted">Os {{.N}} mais recentes do parque. Para pedir uma busca, abra o computador em Computadores.</span></div>
{{if .Jobs.Rows}}{{template "jobs-tabela" .Jobs}}{{else}}<p class="vazio"><strong>Nenhuma execução ainda.</strong> Uma execução nasce de uma ação na página de um computador (buscar agora, atualizar, reiniciar) ou de uma <a href="/painel/campanhas">campanha</a>.</p>{{end}}</div>
{{template "fim"}}{{end}}

{{define "campanhas"}}{{template "topo" .}}
<h1>Campanhas</h1>
{{template "automacao-abas" "campanhas"}}
<p class="muted">Distribua uma tarefa para os locais escolhidos, com piloto e horário definidos. Confira as atualizações aprovadas antes de criar e acompanhe o resultado de cada etapa. Abra <b>Ajuda</b>, no alto, para entender pausas e reenvios.</p>
{{template "campanhas-que-repetem" .}}<div class="card"><div class="card-cab"><h2>{{if .Archived}}Campanhas arquivadas{{else}}Campanhas{{end}}</h2>
<span class="acoes">{{if .Archived}}<a href="/painel/campanhas">← Campanhas</a>{{else}}{{if and .Admin .NFinished}}<form class="inline" method="post" action="/painel/campanhas/arquivar-encerradas"><button class="sec" type="submit" title="tiram da lista as concluídas e as canceladas; nada se perde">Arquivar as encerradas ({{.NFinished}})</button></form>{{end}}{{if .NArchived}} <a href="/painel/campanhas?arquivadas=1">Arquivadas ({{.NArchived}})</a>{{end}}{{end}}</span></div>{{if .Rows}}<div class="tabela"><table>
<thead><tr><th>ID</th><th>Nome</th><th>Tipo</th><th>Alvo</th><th>Etapas</th><th>Estado</th><th>Detalhe</th><th>Criada</th></tr></thead>
<tbody>{{range .Rows}}<tr><td class="num"><a href="/painel/campanhas/{{.ID}}">{{.ID}}</a></td><td><a href="/painel/campanhas/{{.ID}}">{{.Name}}</a></td><td>{{.Type}}</td><td>{{.Sources}}</td><td>{{if .Legacy}}<span class="muted">antiga · grupos de implantação removidos</span> {{end}}{{.Rings}}</td>
<td><span class="job {{.State}}">{{.Label}}</span></td><td class="detalhe">{{template "leia-mais" (leia .Detail)}}</td><td class="nowrap">{{.Created}} · {{.By}}</td></tr>{{end}}</tbody></table></div>{{template "cobertura-paginas" .}}
{{else if .Archived}}<p class="vazio"><strong>Nenhuma campanha arquivada.</strong> <a href="/painel/campanhas">Voltar às campanhas</a></p>
{{else}}<p class="vazio"><strong>Nenhuma campanha ainda.</strong> Uma campanha leva a mesma atualização aos prédios e andares escolhidos, com piloto opcional.{{if .CanNew}} <a href="#nova">Criar a primeira</a>{{end}}</p>{{end}}</div>
{{if .NoKey}}<p class="muted">Criar campanhas pelo painel exige a chave de jobs no servidor (PATCHD_JOB_SIGNING_KEY_FILE).</p>{{end}}
{{if .CanNew}}<section id="nova"><h2>Nova campanha</h2>
<form class="campanha" method="post" action="/painel/campanhas/nova">
<div class="campo"><label for="nome">Nome</label><input id="nome" name="nome" type="text" required maxlength="100" value="{{.Form.Name}}" placeholder="ex.: curl e bluez, outubro"></div>
<fieldset class="campo tipos"><legend>Tipo</legend>
<label class="opcao"><input type="radio" name="tipo" value="sistema_todas" {{if eq .Form.Type "sistema_todas"}}checked{{end}}><span><b>Todas as atualizações do sistema</b><small>cada máquina recebe tudo o que está pendente nela e aprovado em Patch: pacotes no Linux, KBs no Windows (nunca reinicia)</small></span></label>
{{if .Form.TPOn}}<label class="opcao"><input type="radio" name="tipo" value="terceiros_todos" {{if eq .Form.Type "terceiros_todos"}}checked{{end}}><span><b>Todos os programas de terceiros aprovados (Windows e macOS)</b><small>cada programa vai para a versão aprovada mais nova, só onde já está instalado</small></span></label>{{end}}
<label class="opcao"><input type="radio" name="tipo" value="rescan" {{if eq .Form.Type "rescan"}}checked{{end}}><span><b>Buscar atualizações</b><small>a máquina faz a busca agora; nada é instalado</small></span></label>
<label class="opcao"><input type="radio" name="tipo" value="update" {{if eq .Form.Type "update"}}checked{{end}}><span><b>Atualizar pacotes (Linux)</b><small>apt, dnf ou zypper, só os pacotes fonte indicados</small></span></label>
<label class="opcao"><input type="radio" name="tipo" value="windows_update" {{if eq .Form.Type "windows_update"}}checked{{end}}><span><b>Instalar atualizações do Windows</b><small>os KBs indicados, pelo WSUS; nunca reinicia</small></span></label>
<label class="opcao"><input type="radio" name="tipo" value="reboot" {{if eq .Form.Type "reboot"}}checked{{end}}><span><b>Reiniciar onde houver reinício pendente</b><small>com aviso a quem estiver conectado</small></span></label>
{{if .Form.TPOn}}<label class="opcao"><input type="radio" name="tipo" value="thirdparty" {{if eq .Form.Type "thirdparty"}}checked{{end}}><span><b>Instalar programa de terceiros (Windows e macOS)</b><small>a versão aprovada: no Windows, a guardada em Patch; nos Macs, direto do fabricante</small></span></label>
<label class="opcao"><input type="radio" name="tipo" value="instalar" {{if eq .Form.Type "instalar"}}checked{{end}}><span><b>Instalar um programa nos computadores com Linux</b><small>da lista de programas do Linux, dos repositórios que cada computador já tem</small></span></label>{{end}}
</fieldset>
{{if .Form.TPOn}}<div class="campo so-linux"><label for="programa-linux">Programa do Linux</label><select id="programa-linux" name="programa_linux"><option value="">Escolha</option>{{range .Form.LinuxApps}}<option value="{{.Value}}" {{if .Selected}}selected{{end}}>{{.Label}}</option>{{end}}</select>
<small class="muted">a <a href="/painel/linux/programas">lista</a> aceita outros programas</small></div>{{end}}
{{if .Form.TPOn}}<div class="campo so-terceiros"><label for="programa">Programa</label>{{if .Form.Programs}}<select id="programa" name="programa">{{range .Form.Programs}}<option value="{{.Value}}" {{if .Selected}}selected{{end}}>{{.Label}}</option>{{end}}</select>
<small class="muted">as versões aprovadas e guardadas</small>{{else}}<small class="muted">Nenhuma versão aprovada e guardada: aprove na página do programa, em Patch.</small>{{end}}</div>{{end}}
<div class="campo so-fontes"><label for="fontes">Fontes ou KBs</label><input id="fontes" name="fontes" type="text" maxlength="2000" value="{{.Form.Sources}}" placeholder="update: pacotes fonte, ex.: curl, bluez · Windows: KBs, ex.: KB5127648">
<small class="muted">separados por vírgula</small></div>
<div class="campo so-reinicio"><label for="aviso">Aviso do reinício</label><select id="aviso" name="aviso">{{range .Form.Delays}}<option value="{{.}}" {{if eq . $.Form.Delay}}selected{{end}}>{{.}} min</option>{{end}}</select>
<small class="muted">quanto tempo quem estiver conectado tem para salvar o trabalho</small></div>
<div class="campo so-fechar"><label for="fechar">Programa aberto na hora</label><select id="fechar" name="fechar"><option value="0" {{if eq .Form.Close 0}}selected{{end}}>adiar e tentar de novo quando fechar</option>{{range .Form.Delays}}<option value="{{.}}" {{if eq . $.Form.Close}}selected{{end}}>fechar com aviso de {{.}} min</option>{{end}}</select>
<small class="muted">fechar só em horário fixo (de madrugada) ou na janela do prédio; quem estiver na sessão vê o aviso, e o programa fecha à força se não fechar sozinho. Num Mac, nada fecha à força: com algo por salvar, adia</small></div>
<fieldset class="campo so-windows"><legend>Fonte do Windows</legend><label class="opcao"><input type="checkbox" name="microsoft" value="1" {{if .Form.Microsoft}}checked{{end}}><span><b>Se a fonte da política falhar ou não oferecer o KB, instalar direto da Microsoft</b>
<small>só o que está aprovado em Patch; muda de onde o arquivo vem{{if not .Form.MicrosoftOn}} · hoje sem efeito: a fonte reserva está desligada em Configuração › Parâmetros{{end}}</small></span></label></fieldset>
{{template "campanha-escopo" .Form.Scope}}
<div class="campo"><label for="reenvios">Reenvios automáticos das falhas</label><select id="reenvios" name="reenvios">{{range $n := .Form.Resends}}<option value="{{$n}}" {{if eq $n $.Form.Resend}}selected{{end}}>{{if eq $n 0}}nenhum: a primeira falha pausa a campanha{{else}}até {{$n}} vez(es) por máquina{{end}}</option>{{end}}</select>
<small class="muted">o job que expirou (máquina desligada, fora da rede) vai de novo na hora; o que falhou, depois de 1 h. Recusado não volta sozinho. Só depois disso a falha conta e pausa</small></div>
<div class="campo"><label for="observacao">Observação</label><select id="observacao" name="observacao">{{range .Form.Observe}}<option value="{{.Hours}}" {{if .Selected}}selected{{end}}>{{.Label}}</option>{{end}}</select>
<small class="muted">depois de o piloto terminar sem falha, quanto esperar antes de liberar o resto do escopo</small></div>
<fieldset class="campo quando"><legend>Quando</legend>
<label class="opcao"><input type="radio" name="quando" value="prazo" {{if ne .Form.When "janela"}}checked{{end}}><span><b>Já, com prazo de</b>
<select name="prazo" aria-label="prazo">{{range .Form.TTL}}<option value="{{.Hours}}" {{if .Selected}}selected{{end}}>{{.Label}}</option>{{end}}</select></span></label>
<label class="opcao"><input type="radio" name="quando" value="janela" {{if eq .Form.When "janela"}}checked{{end}}><span><b>Na janela de cada prédio</b><small>o job de cada máquina espera a janela do prédio dela; todos os prédios do escopo precisam de janela ativa</small></span></label>
<label class="opcao"><input type="radio" name="quando" value="horario" {{if eq .Form.When "horario"}}checked{{end}}><span><b>Em horário fixo, todo dia</b>
<small class="linha">às <input type="time" name="hora" value="{{.Form.DailyStart}}" aria-label="hora"> por <select name="duracao" aria-label="duração">{{range .Form.Durations}}<option value="{{.Minutes}}" {{if eq .Minutes $.Form.DailyDur}}selected{{end}}>{{.Label}}</option>{{end}}</select></small>
<small>ex.: de madrugada; o horário da campanha vale para todos os prédios, no lugar da janela de cada um (fuso {{.Form.TZ}})</small></span></label>
</fieldset>
<fieldset class="campo"><legend>Ligar pela rede</legend><label class="opcao"><input type="checkbox" name="ligar" value="1" {{if .Form.Wake}}checked{{end}}><span><b>Ligar as desligadas no início da janela e desligar depois as que o patchd ligou</b>
<small>só com a janela do prédio ou o horário fixo, e só na etapa liberada; o agente só desliga sem ninguém conectado. Precisa do Wake on LAN pronto e de um agente ligado em cada sub-rede</small></span></label></fieldset>
{{template "campanha-repetir" .Form.Repeat}}{{if .Form.Origin}}<input type="hidden" name="origem" value="{{.Form.Origin}}">{{end}}
<div class="acoes"><button type="submit">Conferir</button> <span class="muted">Nada é criado antes da conferência.</span></div>
</form></section>{{end}}
{{template "fim"}}{{end}}

{{define "campanha-conferir"}}{{template "topo" .}}
<h1>Conferir a campanha</h1>
<div class="card"><dl class="dados">
<dt>Nome</dt><dd>{{.Form.Name}}</dd>
<dt>Tipo</dt><dd>{{.TypeLabel}}{{if .SourcesList}} · {{if eq .Form.Type "windows_update"}}KBs{{else}}fontes{{end}}: {{.SourcesList}}{{end}}{{if .ProgramL}} · {{.ProgramL}}{{end}}{{if .Extra}} · {{.Extra}}{{end}}</dd>
<dt>Quando</dt><dd>{{.When}}</dd>
<dt>Equipamentos</dt><dd>{{.Scope.Total}}{{if .Scope.PilotL}} · {{.Scope.PilotN}} no piloto, {{.Scope.RestN}} depois{{end}}</dd>
<dt>Piloto</dt><dd>{{if .Scope.PilotL}}{{.Scope.PilotL}} ({{.Scope.PilotN}} equipamento(s)){{else}}sem piloto{{end}}</dd>
<dt>Observação</dt><dd>{{if .Scope.PilotL}}{{.ObserveL}} depois de o piloto terminar sem falha{{else}}— (sem piloto, uma etapa só){{end}}</dd>
{{if .Form.Wake}}<dt>Ligar pela rede</dt><dd>{{.WakeL}}; desligar depois as que o patchd ligou</dd>{{end}}
<dt>Reenvios automáticos</dt><dd>{{if .Form.Resend}}até {{.Form.Resend}} vez(es) por máquina, nas falhas e nos expirados{{else}}nenhum: a primeira falha pausa a campanha{{end}}</dd>{{if .RepeatL}}
<dt>Repetir</dt><dd>{{.RepeatL}}</dd>{{end}}
</dl></div>
{{if .Changed}}<p class="aviso atencao">O escopo mudou desde a conferência (equipamentos entraram, saíram ou mudaram de lugar, ou uma janela mudou). Confira de novo antes de criar.</p>{{end}}
{{template "campanha-entrega" .}}{{template "campanha-escopo-conferir" .Scope}}
{{range .Warnings}}<p class="aviso atencao">{{.}}</p>{{end}}
{{if .Form.Repeat.Later}}<p>Ao criar, nada executa: a primeira execução sai na data da repetição.</p>{{else}}<p>Ao criar, o servidor libera a primeira etapa no próximo minuto: os jobs vão para máquinas de verdade.</p>{{end}}
<form class="lote" id="criar" method="post" action="/painel/campanhas/nova">
<input type="hidden" name="nome" value="{{.Form.Name}}"><input type="hidden" name="tipo" value="{{.Form.Type}}">
<input type="hidden" name="fontes" value="{{.Form.Sources}}"><input type="hidden" name="quando" value="{{.Form.When}}"><input type="hidden" name="hora" value="{{.Form.DailyStart}}"><input type="hidden" name="duracao" value="{{.Form.DailyDur}}">
<input type="hidden" name="programa" value="{{.Form.Program}}"><input type="hidden" name="programa_linux" value="{{.Form.Linux}}"><input type="hidden" name="aviso" value="{{.Form.Delay}}">{{if .Form.Microsoft}}<input type="hidden" name="microsoft" value="1">{{end}}{{if .Form.Close}}<input type="hidden" name="fechar" value="{{.Form.Close}}">{{end}}<input type="hidden" name="reenvios" value="{{.Form.Resend}}">{{if .Form.Wake}}<input type="hidden" name="ligar" value="1">{{end}}
<input type="hidden" name="observacao" value="{{.Form.ObserveH}}"><input type="hidden" name="prazo" value="{{.Form.TTLH}}">
{{range .Scope.Hidden}}<input type="hidden" name="{{.Value}}" value="{{.Label}}">{{end}}<input type="hidden" name="escopo_hash" value="{{.Scope.Digest}}">
{{range .Form.Repeat.Hidden}}<input type="hidden" name="{{.Value}}" value="{{.Label}}">{{end}}{{if .Form.Origin}}<input type="hidden" name="origem" value="{{.Form.Origin}}">{{end}}
{{if .Form.RemoveKey}}<input type="hidden" name="remover_so" value="{{.Form.RemoveOS}}"><input type="hidden" name="remover_nome" value="{{.Form.RemoveKey}}"><input type="hidden" name="remover_fab" value="{{.Form.RemovePub}}">{{range .Form.RemoveVersions}}<input type="hidden" name="versao" value="{{.}}">{{end}}{{end}}
<button type="submit" name="confirmar" value="1">Criar campanha</button>
<button class="sec" type="submit" name="corrigir" value="1">Corrigir</button>
</form>
{{template "fim"}}{{end}}

{{define "campanha"}}{{template "topo" .}}
<p><a href="/painel/campanhas">← Campanhas</a></p>
<h1>{{.Title}}: {{.C.Name}} <span class="job {{.State}}">{{.StateLabel}}</span>{{if .C.ArchivedAt}} <span class="muted">· arquivada</span>{{end}}{{if and (not .Located) (not .C.Provider)}} <span class="muted">· antiga (grupos de implantação removidos)</span>{{end}}</h1>
<div class="card"><dl class="dados">
<dt>Tipo</dt><dd>{{.TypeLabel}}</dd>{{if .Located}}
<dt>Etapas</dt><dd>{{.StagesL}}</dd>
<dt>Piloto</dt><dd>{{if .PilotL}}{{.PilotL}} · {{.PilotOK}} de {{.PilotTotal}} concluído(s){{else}}sem piloto{{end}}</dd>
<dt>Progresso geral</dt><dd>{{.DoneN}} de {{.TotalTargets}} equipamento(s) concluído(s){{if .WaitWindowN}} · {{.WaitWindowN}} aguardando a janela{{end}}{{if .WaitPN}} · {{.WaitPN}} aguardando a liberação do piloto{{end}}</dd>
<dt>Escopo</dt><dd>{{template "leia-mais" (leia .ScopeL)}}</dd>{{end}}
<dt>{{if eq .C.Type "thirdparty"}}Programa{{else if eq .C.Type "windows_update"}}KBs{{else if eq .C.Type "reboot"}}Reinício{{else}}Fontes{{end}}</dt><dd>{{.Sources}}</dd>
<dt>Quando</dt><dd>{{.When}}</dd>{{if .CloseL}}
<dt>Programa aberto</dt><dd>{{.CloseL}}</dd>{{end}}{{if .Fallback}}
<dt>Fonte do Windows</dt><dd>{{.Fallback}}</dd>{{end}}
<dt>Observação</dt><dd>{{.Observe}}</dd>
<dt>Reenvios automáticos</dt><dd>{{.ResendL}}</dd>{{if .WakeL}}
<dt>Ligar pela rede</dt><dd>{{.WakeL}}</dd>{{end}}
<dt>Detalhe</dt><dd>{{if .C.Detail}}{{template "leia-mais" (leia .C.Detail)}}{{else}}—{{end}}</dd>
{{if .C.Notes}}<dt>Liberações</dt><dd>{{range .C.Notes}}<div>{{.}}</div>{{end}}</dd>{{end}}
<dt>Criada</dt><dd>{{.Created}} por {{.C.CreatedBy}}</dd>
<dt>Resultado</dt><dd><a href="/painel/campanhas/{{.C.ID}}/resultado.csv">Baixar CSV</a> <span class="muted">({{if .Located}}todas as etapas, com prédio e andar{{else}}todas as etapas{{end}}, uma linha por job)</span></dd>
</dl>
{{if or .CanPause .CanResume .CanCancel}}<div class="lote">
{{if .CanPause}}<form method="post" action="/painel/campanhas/{{.C.ID}}/pausar"><button class="sec" type="submit">Pausar</button></form>{{end}}
{{if .CanResume}}<form method="post" action="/painel/campanhas/{{.C.ID}}/retomar"><button type="submit">Retomar (aceita as falhas da etapa atual)</button></form>{{end}}
{{if .CanCancel}}<form method="post" action="/painel/campanhas/{{.C.ID}}/cancelar"><button class="perigo" type="submit">Cancelar a campanha</button></form>{{end}}
<span class="muted">Pausar e cancelar não desfazem jobs já entregues; cancelar cancela os pendentes.</span></div>{{end}}
{{if or .CanArchive .CanUnarchive}}<div class="lote">
{{if .CanArchive}}<form method="post" action="/painel/campanhas/{{.C.ID}}/arquivar"><button class="sec" type="submit">Arquivar</button></form> <span class="muted">Sai da lista de campanhas, sem perder nada; dá para desarquivar.</span>{{end}}
{{if .CanUnarchive}}<form method="post" action="/painel/campanhas/{{.C.ID}}/desarquivar"><button class="sec" type="submit">Desarquivar</button></form>
<details class="excluir"><summary>Excluir a campanha</summary><form method="post" action="/painel/campanhas/{{.C.ID}}/excluir">
<label><input type="checkbox" name="confirmo" value="1" required> Entendo que a campanha some de vez; os jobs dela continuam em Gerenciar › Execuções, sem a ligação com ela.</label>
<button class="perigo" type="submit">Excluir de vez</button></form></details>{{end}}
</div>{{end}}</div>
{{template "campanha-repeticao" .}}{{if .Progress}}<div class="card" id="progresso"><div class="card-cab"><h2>Progresso por prédio</h2><span class="muted">{{len .Progress}} linha(s)</span></div><div class="tabela"><table>
<thead><tr><th>Etapa</th><th>Prédio</th><th>Equip.</th><th>Concluídos</th><th>Em execução</th><th>Aguardando janela</th><th>Aguardando piloto</th><th>Adiados</th><th>Falhas</th><th>Dispensados</th><th>Sem job</th><th>Próxima janela</th></tr></thead>
<tbody>{{range .Progress}}<tr><td>{{.Stage}}</td><td>{{.Name}}</td><td class="num">{{.Total}}</td><td class="num">{{.Done}}</td><td class="num">{{.Running}}</td><td class="num">{{.WaitWindow}}</td><td class="num">{{.WaitPilot}}</td><td class="num">{{.Postponed}}</td><td class="num">{{.Failed}}</td><td class="num">{{.Dismissed}}</td><td class="num">{{.NoJob}}</td><td>{{.Next}}</td></tr>{{end}}</tbody></table></div>
<p class="muted">"Sem job": a etapa foi liberada e a máquina ficou fora (o motivo está nas liberações: em dia, mudou de prédio, aposentada...).</p></div>{{end}}
{{if .Resend}}<div class="card"><div class="card-cab"><h2>Reenviar o que não deu certo</h2><span class="muted">etapa atual</span></div>
<form class="limpeza" method="post" action="/painel/campanhas/{{.C.ID}}/reenviar">
<fieldset class="escolhas"><legend>O que reenviar</legend>
{{range .Resend}}<label class="opcao"><input type="checkbox" name="motivo" value="{{.Value}}" checked><span><b>{{.N}} job(s) {{.Label}}</b></span></label>{{end}}
</fieldset>
<p class="muted nota-limpeza">No próximo minuto o servidor refaz o plano de cada máquina e manda o job de novo; a que já não precisa (já em dia, sem o programa) sai como dispensada. A campanha volta a andar sem aceitar as falhas: o que falhar de novo pausa de novo.</p>
<div class="acoes"><button type="submit">Reenviar</button></div>
</form></div>{{end}}
{{if .Wakes}}<div class="card" id="ligar"><div class="card-cab"><h2>Ligar pela rede</h2><span class="muted">{{len .Wakes}} máquina(s)</span></div>
<div class="tabela"><table><thead><tr><th>Máquina</th><th>{{if .Located}}Etapa{{else}}Grupo{{end}}</th><th>Pedido</th><th>Acordou</th><th>Desligar</th></tr></thead>
<tbody>{{range .Wakes}}<tr><td><a href="/painel/maquinas/{{.MachineID}}?aba=hardware#ligar">{{.Name}}</a></td><td>{{.Ring}}</td><td>{{.Wake}}</td><td>{{.Woke}}</td><td class="detalhe">{{template "leia-mais" (leia .Shutdown)}}</td></tr>{{end}}</tbody></table></div></div>{{end}}
{{range .Rings}}{{$rv := .}}<div class="card" id="grupo-{{.Idx}}"><div class="card-cab"><h2>{{.Title}}{{if .Current}} (atual){{end}}</h2><span class="muted">{{.Total}} job(s){{if and .Total (not .Selected)}} · <a href="{{.Href}}">ver os jobs</a>{{end}}</span></div>
{{if .Status}}<p class="muted">{{.Status}}</p>{{end}}
{{if .Counts}}<ul class="chips camp-estados" aria-label="jobs por estado">{{range .Counts}}<li><a class="chip{{if .Active}} ativo{{end}}" href="{{.Href}}"{{if .Active}} aria-current="true"{{end}}><span class="job {{.State}}">{{.Label}}</span> <b>{{.N}}</b></a></li>{{end}}</ul>{{end}}
{{if .Selected}}{{if .Total}}<form class="busca" method="get" action="/painel/campanhas/{{.CampaignID}}#grupo-{{.Idx}}"><input type="hidden" name="grupo" value="{{.Idx}}">{{if .Filter}}<input type="hidden" name="estado" value="{{.Filter}}">{{end}}
{{if .Slots}}<select name="programa" aria-label="programa"><option value="">Todos os programas</option>{{range .Slots}}<option value="{{.Value}}" {{if .Selected}}selected{{end}}>{{.Label}}</option>{{end}}</select>{{end}}
<input type="search" name="q" value="{{.Q}}" maxlength="100" placeholder="Máquina: nome ou começo do ID" aria-label="buscar máquina">
<button type="submit">Filtrar</button>{{if or .Q .Filter .Slot}} <a href="{{.Href}}">Limpar</a>{{end}}</form>{{end}}
{{if .Jobs}}<div class="tabela"><table><thead><tr><th>Execução</th><th>Máquina</th><th>Nome</th>{{if .HasSlot}}<th>Programa</th>{{end}}<th>Estado</th><th>Detalhe</th></tr></thead>
<tbody>{{range .Jobs}}<tr><td class="num">{{.ID}}</td><td><a href="/painel/maquinas/{{.MachineID}}"><code>{{.Short}}</code></a></td><td>{{.Name}}</td>{{if $rv.HasSlot}}<td>{{.Slot}}</td>{{end}}
<td><span class="job {{.State}}">{{.Label}}</span></td><td class="detalhe">{{template "leia-mais" (leia .Detail)}}</td></tr>{{end}}</tbody></table></div>
<nav class="paginas" aria-label="páginas"><span class="muted">{{.Shown}}</span>{{if .Prev}}<a href="{{.Prev}}">‹ anterior</a>{{end}}{{if .Next}}<a href="{{.Next}}">próxima ›</a>{{end}}<a href="{{.CSV}}">Baixar CSV{{if or .Q .Filter .Slot}} com este filtro{{end}}</a></nav>
{{else if .Total}}<p class="muted">Nenhum job com esse filtro.</p>{{end}}{{end}}</div>{{end}}
{{template "fim"}}{{end}}

{{define "campanha-nao-encontrada"}}{{template "topo" .}}
<h1>Campanha não encontrada</h1>
<p><a href="/painel/campanhas">Voltar às campanhas</a>.</p>
{{template "fim"}}{{end}}

{{define "segbar"}}<div class="seg seg-{{.Size}} w{{.W}}" role="group" aria-label="{{.Label}}">{{range .Parts}}{{if .Href}}<a class="seg-p {{.Class}} w{{.W}}" href="{{.Href}}">{{else}}<span class="seg-p {{.Class}} w{{.W}}" tabindex="0">{{end}}{{if .Inline}}<span class="seg-rot">{{.Pct}}%</span>{{end}}<span class="seg-dica dica-{{.Align}}" role="tooltip">{{.Tip}}</span>{{if .Href}}</a>{{else}}</span>{{end}}{{end}}</div>{{end}}

{{define "estados-legenda"}}<ul class="seg-legenda"><li><i class="st-ok"></i>Em dia</li><li><i class="st-falta"></i>Faltando</li><li><i class="st-reinicio"></i>Reinício pendente</li><li><i class="st-sem"></i>Sem contato</li><li><i class="st-desc"></i>Desconhecido</li></ul>{{end}}

{{define "perf-grafico"}}<figure class="grafico-cartao">
<figcaption><span class="g-titulo">{{.Title}}</span>{{if .Now}} <span class="g-agora">{{.Now}}</span>{{end}}
{{if .Legend}}<span class="g-legenda">{{range .Series}}<span class="g-chave {{.Class}}">{{.Name}}</span>{{end}}</span>{{end}}{{if .Sub}}<span class="g-sub">{{.Sub}}</span>{{end}}</figcaption>
{{if .Empty}}<p class="muted">Sem medidas neste período.</p>{{else}}
<svg class="grafico" viewBox="0 0 {{.W}} {{.H}}" role="img" aria-label="{{.Label}}">
{{range .Bands}}<rect class="g-alerta" x="{{.X}}" y="{{$.T}}" width="{{.W}}" height="{{$.PlotH}}"/>{{end}}
{{range .Grid}}<line class="g-grade" x1="{{$.L}}" x2="{{$.R}}" y1="{{.Y}}" y2="{{.Y}}"/><text class="g-eixo" x="{{$.AxisX}}" y="{{.Y}}" dy="3" text-anchor="end">{{.Label}}</text>{{end}}
{{range .XTicks}}<text class="g-eixo" x="{{.X}}" y="{{$.AxisY}}" text-anchor="{{.Anchor}}">{{.Label}}</text>{{end}}
{{if .LimitLabel}}<line class="g-limite" x1="{{.L}}" x2="{{.R}}" y1="{{.LimitY}}" y2="{{.LimitY}}"/>{{end}}
{{range .Series}}{{$c := .Class}}{{range .Areas}}<polygon class="g-area {{$c}}" points="{{.}}"/>{{end}}{{range .Lines}}<polyline class="g-linha {{$c}}" points="{{.}}"/>{{end}}
{{if .Lines}}<circle class="g-ponta {{.Class}}" cx="{{.EndX}}" cy="{{.EndY}}" r="4"/>{{if .EndLabel}}<text class="g-valor" x="{{.EndTextX}}" y="{{.EndY}}" dy="4">{{.End}}</text>{{end}}{{end}}{{end}}
{{range .Zones}}<g class="g-zona"><rect class="g-alvo" x="{{.X}}" y="0" width="{{.W}}" height="{{$.B}}"/>
<g class="g-dica"><line class="g-guia" x1="{{.LineX}}" x2="{{.LineX}}" y1="{{$.T}}" y2="{{$.B}}"/>{{range .Dots}}<circle class="g-ponta {{.Class}}" cx="{{.X}}" cy="{{.Y}}" r="4"/>{{end}}
<rect class="g-caixa" x="{{.BoxX}}" y="{{.BoxY}}" width="{{.BoxW}}" height="{{.BoxH}}" rx="6"/><text class="g-quando" x="{{.TextX}}" y="{{.WhenY}}">{{.When}}</text>
{{range .Rows}}<line class="g-chave-linha {{.Class}}" x1="{{.KeyX1}}" x2="{{.KeyX2}}" y1="{{.Y}}" y2="{{.Y}}" transform="translate(0 -4)"/><text class="g-dica-valor" x="{{.ValueX}}" y="{{.Y}}">{{.Value}}</text><text class="g-dica-nome" x="{{.NameX}}" y="{{.Y}}">{{.Name}}</text>{{end}}
</g></g>{{end}}
</svg>{{end}}
</figure>{{end}}

{{define "alertas"}}{{template "topo" .}}
<h1>Alertas de desempenho</h1>
{{template "alertas-telas" .Top}}
<div class="card"><div class="card-cab"><h2>{{if .All}}Todos{{else}}Abertos{{end}}</h2><span class="muted">{{.Open}} abertos · {{.Unacked}} sem reconhecimento</span></div>
<nav class="abas" aria-label="filtro dos alertas">{{range .Tabs}}<a href="{{.Href}}"{{if .Active}} class="ativa" aria-current="page"{{end}}>{{.Label}}</a>{{end}}</nav>
<form class="busca" method="get" action="/painel/alertas">{{if .All}}<input type="hidden" name="estado" value="todos">{{end}}{{if .Metric}}<input type="hidden" name="medida" value="{{.Metric}}">{{end}}<input type="search" name="busca" value="{{.Q}}" maxlength="100" placeholder="Computador, prédio ou sala" aria-label="buscar nos alertas"><button type="submit">Buscar</button>{{if .Q}} <a href="{{.Back}}">Limpar</a>{{end}}</form>
{{if .Capped}}<p class="muted">Aqui estão os {{.Capped}} mais recentes; há mais. Filtre por medida para ver os outros.</p>{{end}}
{{if .Batch}}<form id="alertas-lote" class="lote" method="post" action="/painel/alertas/lote">{{template "alertas-volta" .List}}
<strong>Em lote:</strong>
<label><input type="radio" name="quais" value="marcados" checked> os marcados na tabela</label>
<label><input type="radio" name="quais" value="todos"> todos os {{.InFilter}} abertos{{if .Metric}} desta medida{{end}}{{if .Q}} com “{{.Q}}”{{end}}</label>
<input name="nota" maxlength="{{.MaxNote}}" placeholder="nota (opcional)" aria-label="nota do lote">
<button type="submit" name="acao" value="fechar">Fechar</button> <button class="sec" type="submit" name="acao" value="reconhecer">Reconhecer</button> <button class="sec" type="submit" name="acao" value="limpar" title="só os alertas de disco">Limpar temporários</button>
<span class="muted">Nada muda antes da conferência.</span></form>{{end}}
{{if .Rows}}{{template "alertas-tabela" .}}
{{if .Shown}}<nav class="paginas" aria-label="páginas"><span class="muted">{{.Shown}}</span>{{if .Prev}}<a href="{{.Prev}}">‹ anterior</a>{{end}}{{if .Next}}<a href="{{.Next}}">próxima ›</a>{{end}}</nav>{{end}}
{{else if .Q}}<p class="vazio"><strong>Nenhum alerta com “{{.Q}}”.</strong> A busca olha o nome do computador, o prédio e a sala. <a href="{{.Back}}">Ver todos</a></p>
{{else if .All}}<p class="vazio"><strong>Nenhum alerta nos últimos 90 dias.</strong> Os alertas nascem das medidas de processador, memória e disco que os agentes mandam.</p>
{{else}}<p class="vazio"><strong>Nenhum alerta aberto.</strong> Nenhuma máquina passa dos limites agora. <a href="/painel/alertas?estado=todos">Ver os últimos 90 dias</a></p>{{end}}
<p class="muted">Abre com: {{.Policy}}. Fecha quando a medida fica dentro do limite pelo mesmo tempo. Reconhecer tira do contador do menu, sem fechar. Fechar à mão (em lote) zera a contagem da medida: se o problema continuar, um alerta novo abre depois dos minutos seguidos.</p>
</div>
{{template "fim"}}{{end}}

{{define "alertas-volta"}}{{if .All}}<input type="hidden" name="estado" value="todos">{{end}}{{if .Metric}}<input type="hidden" name="medida" value="{{.Metric}}">{{end}}{{if .Q}}<input type="hidden" name="busca" value="{{.Q}}">{{end}}{{if .Page}}<input type="hidden" name="pagina" value="{{.Page}}">{{end}}{{end}}

{{define "alertas-tabela"}}<div class="tabela"><table>
<thead><tr>{{if $.Batch}}<th></th>{{end}}<th>Computador</th><th>Medida</th><th>Duração</th><th>Pico</th><th>Último</th><th>Estado</th>{{if $.Support}}<th></th>{{end}}</tr></thead>
<tbody>{{range .Rows}}<tr>{{if $.Batch}}<td>{{if .Open}}<input type="checkbox" name="alerta" value="{{.ID}}" form="alertas-lote" aria-label="marcar o alerta {{.ID}}">{{end}}</td>{{end}}<td class="nowrap"><a href="/painel/maquinas/{{.MachineID}}?aba=desempenho">{{if .Name}}{{.Name}}{{else}}<code>{{.Short}}</code>{{end}}</a>{{if .Place}}<div class="muted nota">{{.Place}}</div>{{end}}</td><td class="nowrap">{{.Label}}</td><td class="nowrap">{{.Duration}}<div class="muted nota">desde {{.Opened}}</div></td><td class="num">{{.Peak}}</td><td class="num">{{.Last}}</td>
<td><span class="nivel-{{.Level}}">{{.State}}</span>{{if .Closed}}<br><span class="muted">{{.Closed}}</span>{{end}}{{if .Ack}}<br><span class="muted">{{.Ack}}</span>{{end}}</td>
{{if $.Support}}<td class="alerta-acoes">{{if .CanClean}}<form class="inline" method="post" action="/painel/alertas/lote">{{template "alertas-volta" $.List}}<input type="hidden" name="acao" value="limpar"><input type="hidden" name="quais" value="marcados"><input type="hidden" name="alerta" value="{{.ID}}"><button class="sec" type="submit">Limpar temporários</button></form> {{end}}{{if .CanAck}}<form class="inline" method="post" action="/painel/alertas/{{.ID}}/reconhecer">{{template "alertas-volta" $.List}}<button class="sec" type="submit">Reconhecer</button><details><summary>com nota</summary><input name="nota" maxlength="{{$.MaxNote}}" placeholder="nota (opcional)" aria-label="nota do reconhecimento do alerta {{.ID}}"></details></form>{{end}}</td>{{end}}</tr>{{end}}</tbody></table></div>{{end}}

{{define "alertas-lote"}}{{template "topo" .}}
<p><a href="{{.Back}}">← Alertas</a></p>
<h1>Conferir: {{.ActionLabel}} {{.N}} alerta(s)</h1>
{{if .Changed}}<p class="aviso atencao">A lista mudou desde a conferência (um alerta fechou, abriu ou foi reconhecido): confira de novo.</p>{{end}}
<div class="card"><dl class="dados">
<dt>Quais</dt><dd>{{if eq .Which "todos"}}todos os abertos{{else}}os marcados{{end}}{{if .MetricL}} de {{.MetricL}}{{end}}{{if .Q}} com “{{.Q}}”{{end}}{{if eq .Action "reconhecer"}}, ainda sem reconhecimento{{end}}: {{.N}}</dd>
<dt>Nota</dt><dd>{{if .Note}}{{.Note}}{{else}}—{{end}}</dd>
</dl>
{{if eq .Action "fechar"}}<p class="aviso atencao">Fechar à mão tira o alerta da lista de abertos e zera a contagem da medida. Se o problema continuar, um alerta novo abre depois dos minutos seguidos: fechar não esconde problema que continua.</p>
{{else}}<p class="muted">Reconhecer tira do contador do menu; o alerta continua aberto até a medida voltar ao normal.</p>{{end}}
{{template "alertas-tabela" .}}
{{if .More}}<p class="muted">e mais {{.More}} alerta(s).</p>{{end}}
<form class="lote" method="post" action="/painel/alertas/lote">
<input type="hidden" name="acao" value="{{.Action}}"><input type="hidden" name="quais" value="{{.Which}}">{{template "alertas-volta" .List}}
<input type="hidden" name="nota" value="{{.Note}}"><input type="hidden" name="lista" value="{{.Digest}}">
{{range .IDs}}<input type="hidden" name="alerta" value="{{.}}">{{end}}
<button type="submit" name="confirmar" value="1">{{.ActionLabel}} {{.N}} alerta(s)</button> <a href="{{.Back}}">Cancelar</a>
</form></div>
{{template "fim"}}{{end}}

{{define "perguntas"}}{{template "topo" .}}
<h1>Perguntas ao parque</h1>
{{template "automacao-abas" "perguntas"}}
<p class="muted">Uma pergunta de um catálogo fechado (só leitura) a todas as máquinas, ou às de um prédio; as respostas chegam agrupadas. {{if .ChannelOn}}<strong>{{.Connected}}</strong> máquina(s) no canal em tempo real agora: essas respondem em segundos; as outras, no próximo check-in (a pergunta vale 1 h).{{else}}O canal em tempo real está desligado (Configuração › Parâmetros › Agentes): as máquinas respondem no próximo check-in (a pergunta vale 1 h).{{end}}</p>
{{if .CanAsk}}<section class="card"><div class="card-cab"><h2>Nova pergunta</h2></div>
<form class="formulario pergunta" method="post" action="/painel/perguntas">
<div class="campo"><label for="sensor">O que perguntar</label><select id="sensor" name="sensor">{{range .Groups}}<optgroup label="{{.Label}}">{{range .Options}}<option value="{{.Value}}" {{if .Selected}}selected{{end}}>{{.Label}}</option>{{end}}</optgroup>{{end}}</select></div>
<div class="campo"><label for="arg">Sobre o quê</label><input id="arg" name="arg" type="text" maxlength="300" value="{{.Arg}}" autocomplete="off" spellcheck="false">
{{range .Sensors}}<small class="muted dica dica-{{.Value}}"><b>{{.Label}}</b> {{.Hint}}{{if .Examples}} Ex.: {{range $i, $e := .Examples}}{{if $i}}, {{end}}<code>{{$e}}</code>{{end}}.{{end}}</small>{{end}}</div>
<div class="campo so-registro"><label for="nome">Nome do valor <span class="muted">(só na pergunta de registro)</span></label><input id="nome" name="nome" type="text" maxlength="128" value="{{.Name}}" autocomplete="off" spellcheck="false"><small class="muted">Vazio: o valor padrão da chave.</small></div>
<div class="campo"><label for="alvo">Para</label><select id="alvo" name="alvo"><option value="todas">todas as máquinas</option>{{range .Targets}}<option value="{{.Value}}">{{.Label}} · {{.Machines}} máq.</option>{{end}}</select></div>
<p class="acoes"><button type="submit">Perguntar</button> <span class="muted">Só leitura: nada muda nas máquinas. Valores de registro com nome de senha voltam ocultos.</span></p>
<p class="muted nota so-usuario">As perguntas sobre cada usuário mostram o que as pessoas instalaram ou guardaram no perfil delas: faça com um motivo (um pedido da segurança, uma auditoria) e guarde o resultado com o mesmo cuidado. A pergunta e a exportação ficam na trilha de auditoria.</p>
</form></section>{{else}}<p class="aviso atencao">O servidor está sem a chave de jobs (PATCHD_JOB_SIGNING_KEY_FILE): as perguntas vão assinadas, como os jobs.</p>{{end}}
<div class="card"><div class="card-cab"><h2>Perguntas recentes</h2></div>{{if .Rows}}<div class="tabela"><table>
<thead><tr><th>ID</th><th>Pergunta</th><th>Sobre o quê</th><th>Para</th><th>Respostas</th><th>Por</th><th>Quando</th></tr></thead>
<tbody>{{range .Rows}}<tr><td class="num"><a href="/painel/perguntas/{{.ID}}">{{.ID}}</a></td><td>{{.Sensor}}</td><td><a href="/painel/perguntas/{{.ID}}"><code>{{.Question}}</code></a></td><td>{{.Target}}</td><td class="num">{{.Answered}} de {{.Machines}}</td><td>{{.By}}</td><td class="nowrap">{{.When}}</td></tr>{{end}}</tbody></table></div>
{{else}}<p class="vazio"><strong>Nenhuma pergunta ainda.</strong>{{if .CanAsk}} Escolha acima o que perguntar: as respostas chegam aqui, agrupadas.{{else}} As perguntas feitas ao parque aparecem aqui, com as respostas agrupadas.{{end}}</p>{{end}}</div>
{{template "fim"}}{{end}}

{{define "pergunta"}}{{template "topo" .}}
<p><a href="/painel/perguntas">← Perguntas ao parque</a></p>
<h1>{{.Title}}: {{.Sensor}} <code>{{.Question}}</code></h1>
<div class="card"><dl class="dados">
<dt>Para</dt><dd>{{.Q.Target}} · {{.Q.Machines}} máquina(s){{if .Q.Skipped}} <span class="nivel-atencao">· {{.Q.Skipped}} de fora: o agente delas é anterior a esta pergunta (atualize o agente)</span>{{end}}</dd>
<dt>Respostas</dt><dd>{{.Answered}} de {{.Q.Machines}}{{if .Waiting}} · {{.Waiting}} aguardando{{if .Live}} <span class="muted">(a página se atualiza sozinha)</span>{{end}}{{end}}</dd>
{{if .List}}<dt>Achados</dt><dd>{{if .Shares}}{{.Totals.Keys}} nome(s) de compartilhamento diferente(s), em {{.Totals.Machines}} máquina(s){{else if .Auto}}{{.Totals.Keys}} item(ns) diferente(s), em {{.Totals.Machines}} máquina(s){{else if .Certs}}{{.Totals.Keys}} certificado(s) diferente(s), em {{.Totals.Machines}} máquina(s){{else}}{{.Totals.Keys}} {{if .Extensions}}extensão(ões) diferente(s){{else}}resposta(s) diferente(s){{end}}, em {{.Totals.Users}} usuário(s) de {{.Totals.Machines}} máquina(s){{end}}</dd>{{end}}
<dt>Por</dt><dd>{{.Q.CreatedBy}} · {{.When}}</dd>
</dl><p><a href="/painel/perguntas/{{.Q.ID}}/csv">Baixar CSV</a> ({{if .List}}uma linha por {{if .Extensions}}extensão de cada usuário{{else if .Shares}}compartilhamento de cada máquina{{else if .Auto}}item de cada máquina{{else if .Certs}}certificado de cada máquina{{else}}arquivo de cada usuário{{end}}{{else}}uma linha por máquina{{end}})</p></div>
{{if .List}}<div class="card"><div class="card-cab"><h2>{{if .Extensions}}Extensões encontradas{{else if .Shares}}Pastas compartilhadas{{else if .Auto}}O que inicia sozinho{{else if .Certs}}Certificados digitais{{else}}O que foi encontrado{{end}}</h2>{{if .Text}}<span class="muted">{{.Found}} com “{{.Text}}”</span>{{end}}</div>
{{if or .Items .Text}}<form class="busca" method="get" action="/painel/perguntas/{{.Q.ID}}" role="search">
<input type="search" name="q" value="{{.Text}}" maxlength="100" placeholder="{{if .Extensions}}nome, ID, usuário, navegador ou observação (ex.: desenvolvedor){{else if .Shares}}nome ou permissão (ex.: aberto a todos, Todos){{else if .Auto}}nome, usuário ou observação (ex.: atenção){{else if .Certs}}nome, usuário ou situação (ex.: vencido, vence em){{else}}resposta ou usuário{{end}}" aria-label="filtrar os achados">
<select name="ordem" aria-label="ordem">{{range .Sorts}}<option value="{{.Value}}" {{if .Selected}}selected{{end}}>{{.Label}}</option>{{end}}</select>
<button type="submit">Filtrar</button>{{if .Text}} <a href="/painel/perguntas/{{.Q.ID}}">limpar</a>{{end}}</form>{{end}}
{{if .Items}}<div class="tabela"><table>
{{if .Shares}}<thead><tr><th>Compartilhamento</th><th>Tipo</th><th>Permissões mais comuns</th><th>Máquinas</th></tr></thead>
<tbody>{{range .Items}}<tr><td class="item-nome"><a href="{{.Href}}">{{.Name}}</a></td><td>{{.Sources}}</td><td class="muted">{{.Note}}</td><td class="num">{{.Machines}}</td></tr>{{end}}</tbody></table></div>
{{else if .Auto}}<thead><tr><th>Item</th><th>Onde está</th><th>Observação mais comum</th><th>Máquinas</th></tr></thead>
<tbody>{{range .Items}}<tr><td class="item-nome"><a href="{{.Href}}">{{.Name}}</a>{{if .Key}}<code class="item-id">{{.Key}}</code>{{end}}</td><td>{{.Sources}}</td><td class="muted">{{.Note}}</td><td class="num">{{.Machines}}</td></tr>{{end}}</tbody></table></div>
{{else if .Certs}}<thead><tr><th>Certificado</th><th>Tipo</th><th>Válido até</th><th>Situação</th><th>Máquinas</th></tr></thead>
<tbody>{{range .Items}}<tr><td class="item-nome"><a href="{{.Href}}">{{.Name}}</a></td><td>{{.Sources}}</td><td>{{.Versions}}</td><td class="muted">{{.Note}}</td><td class="num">{{.Machines}}</td></tr>{{end}}</tbody></table></div>
{{else}}<thead><tr>{{if .Extensions}}<th>Extensão</th><th>Navegador</th><th>Versões</th><th>Observação mais comum</th>{{else}}<th>Resposta</th>{{end}}<th>Máquinas</th><th>Usuários</th></tr></thead>
<tbody>{{range .Items}}<tr><td class="item-nome"><a href="{{.Href}}">{{.Name}}</a>{{if $.Extensions}}<code class="item-id">{{.Key}}</code>{{end}}</td>{{if $.Extensions}}<td>{{.Sources}}</td><td>{{.Versions}}</td><td class="muted">{{.Note}}</td>{{end}}<td class="num">{{.Machines}}</td><td class="num">{{.Users}}</td></tr>{{end}}</tbody></table></div>{{end}}
{{if .Range}}<nav class="paginas" aria-label="páginas"><span class="muted">{{.Range}}</span>{{if .Prev}}<a href="{{.Prev}}">‹ anterior</a>{{end}}{{if .Next}}<a href="{{.Next}}">próxima ›</a>{{end}}</nav>{{end}}
{{if .Shares}}<p class="muted nota">Clique no nome para ver em quais máquinas, com o caminho e as permissões. Procure por <code>aberto a todos</code> para ver os compartilhamentos que Todos, Usuários autenticados, Usuários do domínio ou Convidados alcançam. As permissões são as do compartilhamento; as da pasta (NTFS) também valem e não entram aqui.</p>{{end}}
{{if .Auto}}<p class="muted nota">Clique no nome para ver em quais máquinas e o comando. Procure por <code>atenção</code>: o que roda de uma pasta temporária ou chama um interpretador (powershell, wscript...). “Em menos máquinas primeiro” traz para cima o que só uma ou duas têm. Atenção não é vírus: há programa legítimo que faz isso.</p>{{end}}
{{if .Certs}}<p class="muted nota">Procure por <code>vencido</code> ou <code>vence em</code> (os próximos 60 dias). O certificado é o de quem estava com a sessão aberta na hora da resposta; o já renovado não aparece. Num token, só se ele já foi ligado naquele computador.</p>{{end}}
{{if .Extensions}}<p class="muted nota">Clique no nome para ver em quais máquinas e de quais usuários. “Em menos máquinas primeiro” traz para cima o que só uma ou duas pessoas têm. Procure por <code>desenvolvedor</code> para ver as carregadas de uma pasta, sem passar pela loja; por <code>fora da loja</code>, as instaladas por arquivo; por <code>todos os sites</code>, as que leem todas as páginas.</p>{{end}}
{{else if .Text}}<p class="vazio"><strong>Nada com “{{.Text}}”.</strong> <a href="/painel/perguntas/{{.Q.ID}}">Ver tudo</a>.</p>
{{else if .Waiting}}<p class="vazio"><strong>Ainda sem achados.</strong> As respostas entram aqui conforme as máquinas respondem.</p>
{{else}}<p class="vazio"><strong>Nenhuma máquina encontrou nada.</strong> As respostas de cada uma estão logo abaixo.</p>{{end}}</div>
<h2>Máquinas, pela resposta</h2>{{end}}
{{range .Groups}}<div class="card"><div class="card-cab"><h2><span class="nivel-{{.Level}}">{{.Value}}</span></h2><span class="muted"><span class="barra" title="{{.Pct}}%"><span class="w{{.Pct}}"></span></span> {{.Count}} máquina(s) · {{.Pct}}%</span></div>
<details><summary>Ver as máquinas</summary><div class="tabela"><table><thead><tr><th>Máquina</th><th>Detalhe</th></tr></thead>
<tbody>{{range .Machines}}<tr><td><a href="/painel/maquinas/{{.ID}}">{{.Name}}</a></td><td class="muted">{{.Extra}}</td></tr>{{end}}</tbody></table></div>{{if .More}}<p class="muted">e mais {{.More}} (no CSV).</p>{{end}}</details></div>{{else}}<p class="muted">Nenhuma máquina no alvo.</p>{{end}}
{{template "fim"}}{{end}}

{{define "pergunta-item"}}{{template "topo" .}}
<p><a href="/painel/perguntas/{{.Q.ID}}">← {{.Title}}: {{.Sensor}}</a></p>
<h1>{{.Name}}</h1>
<div class="card"><dl class="dados">
{{if .Extensions}}<dt>ID</dt><dd><code class="quebra">{{.Key}}</code></dd>
<dt>Conferir na loja</dt><dd>{{if .StoreChrome}}<a href="{{.StoreChrome}}" rel="noopener noreferrer" target="_blank">Chrome Web Store</a> · <a href="{{.StoreEdge}}" rel="noopener noreferrer" target="_blank">Complementos do Edge</a> <span class="muted">(se a página não existir, a extensão não está, ou não está mais, nessa loja)</span>{{else}}<a href="{{.StoreFirefox}}" rel="noopener noreferrer" target="_blank">Complementos do Firefox</a> <span class="muted">(se a página não existir, a extensão não veio da loja da Mozilla)</span>{{end}}</dd>{{end}}
<dt>Onde</dt><dd>{{if .Shares}}{{.Machines}} máquina(s){{else}}{{.Users}} usuário(s) em {{.Machines}} máquina(s){{end}}{{if .More}} <span class="muted">(nas {{len .Rows}} primeiras linhas; todas no CSV da pergunta)</span>{{end}}</dd>
</dl></div>
<div class="card"><div class="tabela"><table>
{{if .Shares}}<thead><tr><th>Máquina</th><th>Caminho</th><th>Tipo</th><th>Permissões</th></tr></thead>
<tbody>{{range .Rows}}<tr><td class="nowrap"><a href="/painel/maquinas/{{.ID}}">{{.Machine}}</a></td><td><code class="quebra">{{.Where}}</code></td><td>{{.Source}}</td><td class="muted">{{.Note}}</td></tr>{{end}}</tbody></table></div>
{{else if .Auto}}<thead><tr><th>Máquina</th><th>Usuário</th><th>Onde está</th><th>O que roda</th><th>Observação</th></tr></thead>
<tbody>{{range .Rows}}<tr><td class="nowrap"><a href="/painel/maquinas/{{.ID}}">{{.Machine}}</a></td><td>{{if .User}}{{.User}}{{else}}todos{{end}}</td><td>{{.Source}}</td><td class="col-texto"><code class="quebra">{{.Where}}</code></td><td class="muted">{{.Note}}</td></tr>{{end}}</tbody></table></div>
{{else if .Certs}}<thead><tr><th>Máquina</th><th>De quem</th><th>Tipo</th><th>Emitido por</th><th>Válido até</th><th>Situação</th></tr></thead>
<tbody>{{range .Rows}}<tr><td class="nowrap"><a href="/painel/maquinas/{{.ID}}">{{.Machine}}</a></td><td>{{if .User}}{{.User}}{{else}}do computador{{end}}</td><td>{{.Source}}</td><td>{{.Where}}</td><td class="nowrap">{{.Version}}</td><td class="muted">{{.Note}}</td></tr>{{end}}</tbody></table></div>
{{else}}<thead><tr><th>Máquina</th><th>Usuário</th>{{if .Extensions}}<th>Navegador</th><th>Perfil</th><th>Versão</th><th>Observação</th>{{else}}<th>Caminho</th><th>Detalhe</th>{{end}}</tr></thead>
<tbody>{{range .Rows}}<tr><td class="nowrap"><a href="/painel/maquinas/{{.ID}}">{{.Machine}}</a></td><td>{{.User}}</td>{{if $.Extensions}}<td>{{.Source}}</td><td>{{.Where}}</td><td>{{.Version}}</td><td class="muted">{{.Note}}</td>{{else}}<td><code class="quebra">{{.Where}}</code></td><td class="muted">{{.Note}}</td>{{end}}</tr>{{end}}</tbody></table></div>{{end}}
{{if .More}}<p class="muted">e mais {{.More}} linha(s): <a href="/painel/perguntas/{{.Q.ID}}/csv">baixe o CSV</a> da pergunta.</p>{{end}}</div>
{{template "fim"}}{{end}}

{{define "alertas-limpeza"}}{{template "topo" .}}
<p><a href="{{.Back}}">← Alertas</a></p>
<h1>Limpar temporários: {{len .Machines}} máquina(s)</h1>
{{if .Changed}}<p class="aviso atencao">A lista de alertas mudou desde a conferência (um alerta fechou ou abriu): confira de novo.</p>{{end}}
{{if .NoKey}}<p class="aviso atencao">O servidor está sem a chave de jobs (PATCHD_JOB_SIGNING_KEY_FILE): a limpeza vai como job assinado.</p>{{end}}
<form class="card limpeza" method="post" action="/painel/alertas/lote">
<input type="hidden" name="acao" value="limpar"><input type="hidden" name="quais" value="{{.Which}}">{{template "alertas-volta" .List}}
<input type="hidden" name="lista" value="{{.Digest}}">{{range .IDs}}<input type="hidden" name="alerta" value="{{.}}">{{end}}
<fieldset class="escolhas"><legend>O que limpar</legend>
{{range .Items}}{{if not .Optional}}<label class="opcao"><input type="checkbox" name="item" value="{{.Value}}" {{if .Checked}}checked{{end}}><span><b>{{.Label}}</b><small>{{.Hint}}</small></span></label>{{end}}{{end}}
</fieldset>
<fieldset class="escolhas"><legend>Opcionais <small>mais demorados; desmarcados por padrão</small></legend>
{{range .Items}}{{if .Optional}}<label class="opcao"><input type="checkbox" name="item" value="{{.Value}}" {{if .Checked}}checked{{end}}><span><b>{{.Label}}</b><small>{{.Hint}}</small></span></label>{{end}}{{end}}
</fieldset>
<p class="muted nota-limpeza">Sai só arquivo sem mudança há mais de 2 dias, e só das pastas acima: nada de Downloads, Documentos ou Lixeira. Arquivo em uso fica. O agente não segue links: um atalho de pasta plantado num temporário não leva a limpeza para outro lugar.</p>
<div class="tabela"><table><thead><tr><th>Máquina</th><th>Volumes em alerta</th></tr></thead>
<tbody>{{range .Machines}}<tr><td><a href="/painel/maquinas/{{.ID}}?aba=desempenho">{{.Name}}</a></td><td>{{.Volumes}}</td></tr>{{end}}</tbody></table></div>
<div class="acoes"><button type="submit" name="confirmar" value="1" {{if .NoKey}}disabled{{end}}>Limpar em {{len .Machines}} máquina(s)</button> <a href="{{.Back}}">Cancelar</a></div>
</form>
{{template "fim"}}{{end}}

{{define "terminal-historico"}}{{template "topo" .}}
<p><a href="/painel/configuracao?aba=auditoria">← Auditoria</a></p>
<h1>Terminal do administrador <span class="muted">› histórico</span></h1>
<p class="muted">Todos os comandos enviados pelo terminal, do mais novo para o mais antigo, com quem mandou, de onde, o motivo da sessão, o código de saída e a saída. Nada aqui se edita nem se apaga pelo painel; o registro sai sozinho depois de 365 dias.</p>
<form class="busca" method="get" action="/painel/terminal"><input type="text" name="maquina" value="{{.Machine}}" placeholder="ID da máquina" aria-label="ID da máquina"> <input type="text" name="usuario" value="{{.User}}" placeholder="administrador" aria-label="administrador"> <button type="submit">Filtrar</button>{{if or .Machine .User}} <a href="/painel/terminal">limpar</a>{{end}}</form>
{{if .Rows}}<div class="terminal" role="log">{{range .Rows}}<div class="term-item"><div class="term-cab"><span class="term-prompt">{{.Prompt}}</span> <span class="term-cmd">{{.Command}}</span></div>
<div class="term-meta">#{{.ID}} · <a href="/painel/maquinas/{{.MachineID}}?aba=terminal">{{.Machine}}</a> · {{.User}}{{if .Remote}} ({{.Remote}}){{end}} · {{.When}} · <span class="job {{.Class}}">{{.State}}</span>{{if .Note}} · {{.Note}}{{end}} · motivo: {{.Reason}}</div>
{{if .HasOutput}}<details class="term-det"><summary>saída{{if .Truncated}} (cortada: ficou o fim){{end}}</summary><pre class="term-saida">{{.Output}}</pre></details>{{end}}</div>{{end}}</div>
<p class="acoes">{{if .Prev}}<a href="{{.Prev}}">‹ mais novos</a>{{end}} {{if .Next}}<a href="{{.Next}}">mais antigos ›</a>{{end}}</p>
{{else}}<p class="muted">Nenhum comando{{if or .Machine .User}} neste filtro{{end}}.</p>{{end}}
{{template "fim"}}{{end}}

{{define "bios-padrao"}}{{template "topo" .}}
<p><a href="/painel/bios">← Controle da BIOS</a></p>
<h1>Padrão da BIOS</h1>
<p class="muted">O que toda máquina deve ter, de qualquer marca e modelo. O patchd lê as configurações que cada BIOS informa no inventário e resolve, máquina por máquina, o que mudar: só propõe o que a máquina mostrou que tem, com um valor que ela mostrou que aceita. O modelo que não tem a configuração fica marcado, sem tentativa às cegas.</p>
{{if .NoJobs}}<p class="aviso atencao">O servidor está sem a chave de jobs (PATCHD_JOB_SIGNING_KEY_FILE): a alteração vai como job assinado.</p>{{end}}
<div class="card">
<div class="card-cab"><h2>Conformidade</h2><span class="muted">{{.Total}} máquina(s)</span></div>
<div class="tabela"><table><thead><tr><th>No lote</th><th>Objetivo</th>{{range .Buckets}}<th class="num">{{.}}</th>{{end}}</tr></thead><tbody>
{{range .Goals}}<tr><td>{{if .Link}}<span class="muted">—</span>{{else}}<input form="padrao-filtro" type="checkbox" name="objetivo" value="{{.Key}}" id="obj-{{.Key}}"{{if .Checked}} checked{{end}} aria-label="incluir no lote: {{.Name}}">{{end}}</td>
<td>{{if .Link}}{{.Name}}<br><a href="{{.Link}}">senha em lote →</a>{{else}}<label for="obj-{{.Key}}">{{.Name}}</label>{{end}}</td>
{{range .Cells}}<td class="num">{{if and .N .Href}}<a href="{{.Href}}">{{.N}}</a>{{else}}{{.N}}{{end}}</td>{{end}}</tr>{{end}}
</tbody></table></div>
<p class="muted">Quem tem senha na BIOS fora da guarda aparece em "não dá agora": a alteração precisa da senha em uso, então essas máquinas passam antes pela senha em lote. Na linha da senha, "aguardando" são as gravações a caminho.</p>
<h3>Montar um lote</h3>
<form id="padrao-filtro" class="grade" method="get" action="/painel/bios/padrao">
<label for="padrao-predio">Prédio</label><select id="padrao-predio" name="predio">{{range .Buildings}}<option value="{{.Value}}"{{if .Selected}} selected{{end}}>{{.Label}}</option>{{end}}</select>
<label for="padrao-limite">Tamanho do lote</label><select id="padrao-limite" name="limite">{{range .Sizes}}<option value="{{.Value}}"{{if .Selected}} selected{{end}}>{{.Label}}</option>{{end}}</select>
<span></span><span><button type="submit">Ver as máquinas do lote</button> <span class="muted">Nada é enviado neste passo. Comece por 1 máquina de cada modelo e confira na frente dela.</span></span>
</form>
</div>
{{if .Chosen}}<div class="card" id="conferencia"><div class="card-cab"><h2>Conferência</h2><span class="muted">{{.Selected}} máquina(s) neste lote</span></div>
{{if .Preview}}<h3>O que o padrão vira em cada fabricante</h3>
<div class="tabela"><table><thead><tr><th>Fabricante</th><th>Configuração</th><th>De</th><th>Para</th><th class="num">Máquinas</th></tr></thead><tbody>
{{range .Mapping}}<tr><td>{{.Vendor}}</td><td><b>{{.Title}}</b>{{if ne .Title .Name}}<br><small class="muted">na BIOS: {{.Name}}</small>{{end}}</td><td>{{.FromText}}{{if ne .FromText .From}}<br><small class="muted">{{.From}}</small>{{end}}</td><td><b>{{.ToText}}</b>{{if ne .ToText .To}}<br><small class="muted">{{.To}}</small>{{end}}</td><td class="num">{{.N}}</td></tr>{{end}}
</tbody></table></div>
<h3>As máquinas</h3>
<div class="tabela"><table><thead><tr><th>Máquina</th><th>Fabricante</th><th>Prédio</th><th>Alterações</th></tr></thead><tbody>
{{range .Preview}}<tr><td><a href="/painel/maquinas/{{.ID}}?aba=bios">{{.Name}}</a></td><td>{{.Vendor}}</td><td>{{.Building}}</td><td>{{range $i, $c := .Changes}}{{if $i}}<br>{{end}}{{$c}}{{end}}</td></tr>{{end}}
</tbody></table></div>
{{if .More}}<p class="muted">e mais {{.More}} máquina(s), na ordem do nome.</p>{{end}}
<h3>Confirmar o lote</h3>
<form class="grade" method="post" action="/painel/bios/padrao" autocomplete="off">
{{range .Hidden}}<input type="hidden" name="{{.Name}}" value="{{.Value}}">{{end}}<input type="hidden" name="lista" value="{{.Digest}}">
<label for="padrao-motivo">Motivo</label><input id="padrao-motivo" name="motivo" required minlength="{{.MinReason}}" maxlength="{{.MaxReason}}" placeholder="chamado, ordem de serviço...">
<span></span><span><button type="submit">Aplicar o padrão em {{.Selected}} máquina(s)</button> <span class="muted">Cada máquina grava no próximo check-in; em vários modelos a mudança vale depois do reinício. Fica na auditoria.</span></span>
</form>
{{else}}<p class="muted">Nenhuma máquina a corrigir nos objetivos e no grupo escolhidos.</p>{{end}}
</div>{{end}}
{{with .Auto}}<div class="card" id="automatico"><div class="card-cab"><h2>Manter sozinho</h2><span class="nivel-pill {{if .Holds}}erro{{else if .Goals}}ok{{end}}">{{if not .Goals}}desligado{{else if .Holds}}parado{{else}}ligado{{end}}</span></div>
{{range $i, $h := .Holds}}<div class="aviso erro" role="alert"><p><b>Parado em {{$h.Label}}</b>, desde {{$h.When}}: {{$h.Reason}}.</p>
<form class="acao" method="post" action="/painel/bios/padrao/continuar"><input type="hidden" name="escopo" value="{{$h.Scope}}"><label for="cont-{{$i}}">Já viu o que falhou?</label> <input id="cont-{{$i}}" name="motivo" required minlength="{{$.Auto.MinReason}}" maxlength="{{$.Auto.MaxReason}}" placeholder="O que foi visto e resolvido"> <button type="submit">Continuar</button></form></div>
{{end}}{{if .Goals}}<p>O computador que sai daqui volta sozinho: {{range $i, $g := .Goals}}{{if $i}}; {{end}}<b>{{$g}}</b>{{end}}. Até {{.Limit}} por dia; hoje ainda cabem {{.Left}}.</p>
{{if .Rows}}<div class="tabela"><table><thead><tr><th>Computador</th><th>O que muda</th><th>O que falta</th></tr></thead><tbody>
{{range .Rows}}<tr><td><a href="/painel/maquinas/{{.ID}}?aba=bios">{{.Name}}</a><br><small class="muted">{{.Vendor}}</small></td><td>{{range $i, $c := .Changes}}{{if $i}}<br>{{end}}{{$c}}{{end}}</td><td>{{if .Detail}}{{.Detail}}{{else}}<span class="nivel-ok">vai na próxima passada, em até 10 minutos</span>{{end}}</td></tr>{{end}}</tbody></table></div>
{{if .More}}<p class="muted">E mais {{.More}}.</p>{{end}}{{else}}<p class="muted">Nada a pedir agora. Quem espera o reinício, tem uma tarefa a caminho ou falhou há pouco está na contagem de cada objetivo, acima.</p>{{end}}{{else}}<p>Hoje, quem sai do padrão só volta quando alguém monta um lote. Ligado, o patchd corrige sozinho os objetivos escolhidos, um computador de cada modelo antes dos outros, e para se der errado.</p>{{end}}
<p class="muted"><a href="/painel/configuracao?aba=parametros">Mudar em Parâmetros › Senha da BIOS e padrão</a></p></div>{{end}}
{{if .Listing}}<div class="card" id="lista"><div class="card-cab"><h2>{{.Listing}}</h2><span class="muted"><a href="/painel/bios/padrao">fechar a lista</a></span></div>
{{if .ListRows}}<div class="tabela"><table><thead><tr><th>Máquina</th><th>Fabricante</th><th>Prédio</th><th>Na BIOS</th><th>Detalhe</th></tr></thead><tbody>
{{range .ListRows}}<tr><td><a href="/painel/maquinas/{{.ID}}?aba=bios">{{.Name}}</a></td><td>{{.Vendor}}</td><td>{{.Building}}</td><td>{{range $i, $c := .Changes}}{{if $i}}<br>{{end}}{{$c}}{{else}}—{{end}}</td><td>{{if .Detail}}{{.Detail}}{{else}}—{{end}}</td></tr>{{end}}
</tbody></table></div>{{if .ListMore}}<p class="muted">e mais {{.ListMore}} máquina(s).</p>{{end}}
{{else}}<p class="muted">Nenhuma máquina nesta situação.</p>{{end}}
</div>{{end}}
{{template "fim"}}{{end}}

{{define "bios-lote"}}{{template "topo" .}}
<p><a href="/painel/bios">← Controle da BIOS</a></p>
<h1>Senha da BIOS <span class="muted">› em lote</span></h1>
<p class="muted">O mesmo que o cartão Senha faz numa máquina, para várias: o servidor sorteia uma senha por máquina, guarda-a cifrada e manda o job de gravação. Cada máquina grava no próximo check-in, com uma chamada só ao fabricante; se a BIOS recusar, o agente não repete.</p>
{{if not .On}}<p class="aviso atencao">Guarda desligada: o servidor está sem a chave de guarda (<code>PATCHD_BIOS_ESCROW_KEY_FILE</code>; crie com <code>patchd-server bios keygen</code>).</p>{{else}}
{{if .NoJobs}}<p class="aviso atencao">O servidor está sem a chave de jobs (PATCHD_JOB_SIGNING_KEY_FILE): a gravação vai como job assinado.</p>{{end}}
<div class="card">
<div class="card-cab"><h2>A frota</h2><span class="muted">{{.Total}} máquina(s) · chave de guarda <code>{{.KeyID}}</code></span></div>
<div class="tabela"><table><thead><tr><th>No lote</th><th>Situação</th><th class="num">Máquinas</th><th>O que acontece</th></tr></thead><tbody>
{{range .Counts}}<tr><td>{{if .Selectable}}<input form="lote-filtro" type="checkbox" name="sit" value="{{.Key}}" id="sit-{{.Key}}"{{if .Checked}} checked{{end}}{{if not .N}} disabled{{end}} aria-label="incluir no lote: {{.Name}}">{{else}}<span class="muted">—</span>{{end}}</td>
<td>{{if .Selectable}}<label for="sit-{{.Key}}">{{.Name}}</label>{{else}}{{.Name}}{{end}}</td><td class="num">{{if .N}}<a href="{{.Href}}">{{.N}}</a>{{else}}0{{end}}</td><td class="muted">{{.Does}}</td></tr>{{end}}
</tbody></table></div>
<h3>Montar um lote</h3>
<form id="lote-filtro" class="grade" method="get" action="/painel/bios/lote">
<label for="lote-predio">Prédio</label><select id="lote-predio" name="predio">{{range .Buildings}}<option value="{{.Value}}"{{if .Selected}} selected{{end}}>{{.Label}}</option>{{end}}</select>
<label for="lote-limite">Tamanho do lote</label><select id="lote-limite" name="limite">{{range .Sizes}}<option value="{{.Value}}"{{if .Selected}} selected{{end}}>{{.Label}}</option>{{end}}</select>
<label for="lote-idade">Das que já têm a da guarda</label><select id="lote-idade" name="idade">{{range .Ages}}<option value="{{.Value}}"{{if .Selected}} selected{{end}}>{{.Label}}</option>{{end}}</select>
<span>Falhas</span><fieldset class="escolhas"><label class="opcao"><input type="checkbox" name="falhas" value="1"{{if .Failed}} checked{{end}}><span><b>Incluir as máquinas em que a última tentativa falhou</b><small>{{.FailedCount}} máquina(s) agora. As sem senha tentam de novo; as com senha, só com outra senha digitada na conferência. Com {{.MaxFailures}} falhas em 24 horas a máquina sai dos lotes: senha errada repetida trava a BIOS até reiniciar.</small></span></label></fieldset>
<span></span><span><button type="submit">Ver as máquinas do lote</button> <span class="muted">Nada é enviado neste passo. Comece por 1 máquina e confira na frente dela antes de seguir.</span></span>
</form>
</div>
{{if .Chosen}}<div class="card" id="conferencia"><div class="card-cab"><h2>Conferência</h2><span class="muted">{{.Selected}} máquina(s) neste lote</span></div>
{{if .Preview}}<div class="tabela"><table><thead><tr><th>Máquina</th><th>Fabricante</th><th>Prédio</th><th>Situação</th><th>Senha atual usada</th></tr></thead><tbody>
{{range .Preview}}<tr><td><a href="/painel/maquinas/{{.ID}}?aba=bios">{{.Name}}</a>{{if .Detail}}<br><span class="muted">{{.Detail}}</span>{{end}}</td><td>{{.Vendor}}</td><td>{{.Building}}</td><td>{{.Situation}}</td><td{{if .Level}} class="nivel-{{.Level}}"{{end}}>{{.Current}}</td></tr>{{end}}
</tbody></table></div>
{{if .More}}<p class="muted">e mais {{.More}} máquina(s), na ordem do nome.</p>{{end}}
<h3>Confirmar o lote</h3>
<form class="grade" method="post" action="/painel/bios/lote" autocomplete="off">
{{range .Hidden}}<input type="hidden" name="{{.Name}}" value="{{.Value}}">{{end}}<input type="hidden" name="lista" value="{{.Digest}}">
{{if .AskCurrent}}<label for="lote-senha">Senha atual das máquinas com senha</label><span><input id="lote-senha" type="password" name="senha_atual" maxlength="{{.MaxCurrent}}" autocomplete="off"{{if .NeedTyped}} required{{end}} placeholder="{{if .NeedTyped}}a senha em uso nessas máquinas{{else}}em branco: a padrão cadastrada{{end}}">
<small class="muted">{{if .NeedTyped}}{{.NeedTyped}} máquina(s) deste lote só entram com a senha digitada (fabricante sem senha padrão cadastrada, ou a última tentativa falhou). {{end}}Digitada, ela vale para todas as máquinas "com senha, sem marcador" deste lote, no lugar da padrão cadastrada{{if .Defaults}} ({{.Defaults}}){{end}}. Vai cifrada para cada máquina e não fica guardada. As do marcador do <code>.bat</code> usam sempre a do Registro.</small></span>{{end}}
<label for="lote-motivo">Motivo</label><input id="lote-motivo" name="motivo" required minlength="{{.MinReason}}" maxlength="{{.MaxReason}}" placeholder="chamado, ordem de serviço...">
<span></span><span><button type="submit">Gravar a senha em {{.Selected}} máquina(s)</button> <span class="muted">Fica na auditoria com quem pediu, o motivo e cada máquina.</span></span>
</form>
{{else}}<p class="muted">Nenhuma máquina nas situações e no grupo escolhidos.</p>{{end}}
</div>{{end}}
{{if .Listing}}<div class="card" id="lista"><div class="card-cab"><h2>{{.Listing}}</h2><span class="muted"><a href="/painel/bios/lote">fechar a lista</a></span></div>
{{if .ListRows}}<div class="tabela"><table><thead><tr><th>Máquina</th><th>Fabricante</th><th>Prédio</th><th>Detalhe</th></tr></thead><tbody>
{{range .ListRows}}<tr><td><a href="/painel/maquinas/{{.ID}}?aba=bios">{{.Name}}</a></td><td>{{.Vendor}}</td><td>{{.Building}}</td><td>{{if .Detail}}{{.Detail}}{{else}}—{{end}}</td></tr>{{end}}
</tbody></table></div>{{if .ListMore}}<p class="muted">e mais {{.ListMore}} máquina(s).</p>{{end}}
{{else}}<p class="muted">Nenhuma máquina nesta situação.</p>{{end}}
</div>{{end}}
{{end}}
{{template "fim"}}{{end}}

{{define "aposentadas"}}{{template "topo" .}}
<h1>Máquinas aposentadas</h1>
<div class="card">{{if .Rows}}{{if .Admin}}<form id="excluir-aposentadas" method="post" action="/painel/aposentadas/excluir"></form>{{end}}<div class="tabela"><table>
<thead><tr>{{if .Admin}}<th class="col-lote">Excluir</th>{{end}}<th>Máquina</th><th>Nome</th><th>SO</th><th>Aposentada em</th><th>Por</th><th>Motivo</th>{{if .Admin}}<th></th>{{end}}</tr></thead>
<tbody>{{range .Rows}}<tr>{{if $.Admin}}<td class="col-lote"><input form="excluir-aposentadas" type="checkbox" name="maquina" value="{{.ID}}" aria-label="marcar {{.Short}}"></td>{{end}}<td><code>{{.Short}}</code></td><td>{{.Name}}</td><td>{{.OS}}</td><td>{{.When}}</td><td>{{.By}}</td><td>{{.Reason}}</td>
{{if $.Admin}}<td><form method="post" action="/painel/maquinas/{{.ID}}/restaurar"><button class="sec" type="submit">Restaurar</button></form></td>{{end}}</tr>{{end}}
</tbody></table></div>
{{if .Admin}}<div class="lote"><label><input form="excluir-aposentadas" type="checkbox" name="confirmar" value="1" required> Entendo que a exclusão não tem volta: o registro, os inventários, as buscas e os jobs dessas máquinas saem do banco</label>
<button form="excluir-aposentadas" class="perigo" type="submit">Excluir de vez as marcadas</button>
<span class="muted">Ficam as que têm senha da BIOS guardada, as de uma mescla e as com sessões do Terminal. A auditoria fica. Se o agente voltar, ele precisa ser registrado de novo.</span></div>{{end}}
{{else}}<p class="vazio"><strong>Nenhuma máquina aposentada.</strong> Para tirar do parque uma máquina que saiu de uso, abra a página dela e use "Aposentar": nada é apagado, e dá para restaurar aqui.</p>{{end}}</div>
{{template "fim"}}{{end}}

{{define "bios-revelada"}}{{template "topo" .}}
<p><a href="/painel/maquinas/{{if .BackID}}{{.BackID}}/historico{{else}}{{.MachineID}}?aba=bios#bios{{end}}">← {{.Name}}</a></p>
<h1>Senha da BIOS: {{.Name}}</h1>
<div class="card"><dl class="dados">
<dt>Senha</dt><dd><code class="senha-bios">{{.Grouped}}</code> <span class="muted">(digite sem os espaços; só letras minúsculas e números)</span></dd>
<dt>Guarda</dt><dd>#{{.Guard}} · {{.State}}</dd>
</dl>
{{if .Moving}}<p class="aviso atencao">Há uma mudança da BIOS a caminho deste computador. Se ela for uma troca de senha, a de cima deixa de valer quando ele responder: se não abrir, volte e revele a nova.</p>{{end}}
{{if .Hours}}<p>Ela é trocada sozinha daqui a {{.Hours}} horas.</p>{{end}}
<p class="aviso atencao">Esta revelação foi registrada na auditoria{{if .Mailed}} e avisada por e-mail à lista de notificações{{end}}. A página não fica guardada: não copie a senha para chamado, e-mail ou planilha.</p>
</div>
{{template "fim"}}{{end}}

{{define "nao-encontrada"}}{{template "topo" .}}
<h1>Máquina não encontrada</h1>
<p class="card">Ela não existe, está aposentada, ou o estado de compliance está indisponível. <a href="/painel/parque">Voltar ao parque</a>.</p>
{{template "fim"}}{{end}}

{{define "proibido"}}{{template "topo" .}}
<h1>Sem permissão</h1>
<p class="card">O seu perfil ({{.RoleLabel}}) não faz isto{{if .Support}}: é do administrador. O atendimento diagnostica, corrige, responde e anota; aprovar, instalar, reiniciar e configurar ficam com o administrador{{end}}. <a href="/painel/parque">Voltar ao parque</a>.</p>
{{template "fim"}}{{end}}

{{define "scripts"}}{{template "topo" .}}
<h1>Pacotes de scripts</h1>
{{template "automacao-abas" "scripts"}}
{{if .NoStore}}<p class="aviso atencao">Sem PATCHD_CONTENT_DIR: o servidor não tem onde guardar os pacotes.</p>{{end}}
{{if .NoJobKey}}<p class="aviso atencao">Sem chave de jobs: dá para subir pacotes, mas não para executar.</p>{{end}}

<div class="card"><div class="card-cab"><h2>Novo pacote de script</h2><span class="muted">ZIP com arquivos auxiliares ou script avulso</span></div>
<p class="muted">Envie um ZIP de até {{.MaxMiB}} MiB ou um script de até 16 MiB. Windows: PowerShell, Batch e VBScript; Linux/macOS: Bash. A execução começa na raiz do pacote e o script pode acessar os arquivos por caminho relativo.</p>
<form class="formulario" method="post" action="/painel/scripts" enctype="multipart/form-data">
<div class="campo"><label for="script-nome">Nome do pacote</label><input id="script-nome" type="text" name="nome" maxlength="64" placeholder="opcional; usa o nome do arquivo"></div>
<div class="campo"><label for="script-nota">Descrição</label><input id="script-nota" type="text" name="nota" maxlength="200"></div>
<div class="campo"><label for="script-arquivo">Arquivo</label><input id="script-arquivo" type="file" name="arquivo" accept=".zip,.ps1,.bat,.cmd,.vbs,.sh" required></div>
<div class="campo"><label for="script-run">Arquivo que inicia</label><input id="script-run" type="text" name="entrada" placeholder="instalar.cmd ou scripts/instalar.ps1">
<span class="muted">Caminho dentro do ZIP. Em script avulso ou pacote com uma única entrada, é preenchido automaticamente. Se houver várias entradas, escolha aqui ou antes de executar.</span></div>
<div class="campo"><label for="script-interpretador">Interpretador</label><select id="script-interpretador" name="interpretador"><option value="auto">Automático pela extensão do arquivo</option><option value="powershell">PowerShell (.ps1)</option><option value="cmd">Batch (.bat, .cmd)</option><option value="cscript">VBScript (.vbs)</option><option value="bash">Bash (.sh)</option><option value="exe">Executável Windows (.exe dentro do ZIP)</option></select></div>
<div class="campo"><label for="script-argumentos">Parâmetros padrão</label><input id="script-argumentos" type="text" name="argumentos" maxlength="65536" placeholder='/quiet MODO=1 ou -Destino "C:\Program Files\Empresa"'>
<span class="muted">Opcionais. Use aspas para agrupar valores com espaços. Caminhos são aceitos; Batch recusa operadores e expansão de variáveis.</span></div>
<div class="campo"><label for="script-minutos">Tempo máximo (minutos)</label><input id="script-minutos" type="number" name="minutos" value="10" min="0.5" max="60" step="0.5" required></div>
<button type="submit"{{if .NoStore}} disabled{{end}}>Salvar pacote</button></form></div>

<div class="card"><div class="card-cab"><h2>Pacotes guardados</h2><span class="muted">{{len .Bundles}}</span></div>
{{if .Bundles}}<div class="tabela"><table>
<thead><tr><th>Nome</th><th>Sistema</th><th>Arquivos</th><th>Tamanho</th><th>Começa por</th><th>SHA-256</th><th>Subido</th><th>Por</th><th></th></tr></thead>
<tbody>{{range .Bundles}}<tr><td>{{.Name}}{{if .Note}}<div class="muted nota">{{.Note}}</div>{{end}}{{if .OnCall}}<div class="muted nota">liberado para o plantão</div>{{end}}</td>
<td>{{.OSLabel}}</td><td>{{.Files}}</td><td>{{.Size}}</td><td>{{if .Entry}}{{.Entry}}{{else}}Escolher ao executar{{end}}</td><td><code>{{.SHA}}…</code></td><td>{{.Uploaded}}</td><td>{{.By}}</td>
<td class="acoes"><a class="btn sec" href="/painel/scripts?bundle={{.ID}}">Configurar / Executar</a>
<details class="excluir"><summary>Excluir</summary><form method="post" action="/painel/scripts/{{.ID}}/excluir"><p class="muted">Remove o cadastro. Jobs já emitidos continuam podendo baixar o pacote.</p><button class="sec perigo" type="submit">Excluir cadastro</button></form></details></td></tr>{{end}}</tbody></table></div>
{{else}}<p class="muted">Nenhum pacote ainda. Envie um ZIP ou script acima.</p>{{end}}</div>

{{with .Chosen}}{{$chosen := .}}<div class="card" id="executar"><div class="card-cab"><h2>Executar: {{.Name}}</h2><span class="muted">{{.OSLabel}} · {{.Files}} arquivo(s)</span></div>
<form class="formulario" method="post" action="/painel/scripts/{{.ID}}/executar">
<div class="campo"><label for="entrada">Arquivo que inicia</label>
<select id="entrada" name="entrada" required><option value="">Escolha o arquivo de entrada</option>{{range .Entries}}<option value="{{.}}"{{if eq . $chosen.Entry}} selected{{end}}>{{.}}</option>{{end}}</select>
<span class="muted">o arquivo do ZIP por onde a execução começa; ele chama os outros</span></div>
<div class="campo"><label for="argumentos">Argumentos</label>
<input type="text" id="argumentos" name="argumentos" value="{{.Arguments}}" placeholder="/quiet MODO=1" maxlength="65536">
<span class="muted">opcionais; use aspas para valores com espaços. Barras invertidas são preservadas. Em Batch, operadores e expansão de variáveis são recusados</span></div>
<div class="campo"><label for="minutos">Tempo máximo (minutos)</label>
<input type="number" id="minutos" name="minutos" value="{{.TimeoutMinutes}}" min="0.5" max="60" step="0.5" required>
<span class="muted">ao vencer, a execução e seus processos filhos são interrompidos</span></div>
<p><button class="sec" type="submit" formaction="/painel/scripts/{{.ID}}/configurar">Salvar configuração padrão</button></p>
<p class="muted">Salvar não executa nada. Ao executar, os valores acima valem apenas para os jobs criados; salve primeiro se quiser reutilizá-los.</p>
<p class="muted">Marque as máquinas. O script roda com a conta do agente (SYSTEM no Windows, root no Linux), no próximo check-in de cada uma.</p>
{{if $.Machines}}<div class="tabela"><table>
<thead><tr><th></th><th>Máquina</th><th>Sistema</th><th>Prédio</th><th>Último contato</th></tr></thead>
<tbody>{{range $.Machines}}<tr><td><input type="checkbox" name="maquina" value="{{.ID}}" aria-label="{{.Name}}"></td>
<td><a href="/painel/maquinas/{{.ID}}">{{.Name}}</a></td><td>{{.OS}}</td><td>{{.Building}}</td><td>{{.LastSeen}}</td></tr>{{end}}</tbody></table></div>
<p class="mt"><button type="submit"{{if $.NoJobKey}} disabled{{end}}>Executar nas máquinas marcadas</button></p>
{{else}}<p class="muted">Nenhuma máquina do sistema deste pacote no inventário.</p>{{end}}
</form>
<form method="post" action="/painel/scripts/{{.ID}}/plantao"><h3>Plantão (robô do Telegram)</h3>
{{if .OnCall}}<input type="hidden" name="liberar" value="0"><p class="muted">Liberado: o plantonista executa este pacote numa máquina pelo robô, sempre com o arquivo inicial e os parâmetros salvos acima, com a confirmação e o código do autenticador.</p><button class="sec" type="submit">Tirar do plantão</button>
{{else}}<input type="hidden" name="liberar" value="1"><p class="muted">O robô do Telegram só oferece os pacotes liberados, sempre com o arquivo inicial e os parâmetros salvos: o plantonista não muda nada.</p><button class="sec" type="submit">Liberar para o plantão</button>{{end}}</form></div>{{end}}
{{template "fim"}}{{end}}

{{define "mesclar-maquinas"}}{{template "topo" .}}
<p><a href="/painel/maquinas/{{.Target.ID}}">← Voltar ao equipamento</a></p><h1>Mesclar registros de equipamento</h1>
<div class="card"><div class="card-cab"><h2>Registro que continuará ativo</h2></div>
<dl class="dados"><dt>Nome</dt><dd>{{.Target.Name}}</dd><dt>ID</dt><dd><code>{{.Target.ID}}</code></dd><dt>Serial</dt><dd>{{.Target.Serial}}</dd><dt>Agente</dt><dd>{{.Target.Agent}}</dd><dt>Último contato</dt><dd>{{.Target.LastSeen}}</dd><dt>Senhas de BIOS guardadas</dt><dd>{{.Target.BIOS}}</dd></dl>
<p class="muted">Abra a tela a partir do registro da instalação atual, normalmente o de último contato mais recente. A credencial, as chaves e o estado atual desse agente serão mantidos.</p></div>
<div class="card"><div class="card-cab"><h2>Registro duplicado a incorporar</h2></div>
<form method="get" class="linha-faixa mescla-escolha"><select name="origem" required aria-label="Registro duplicado"><option value="">Selecione o registro antigo</option>{{range .Candidates}}<option value="{{.ID}}"{{if $.Source}}{{if eq $.Source.ID .ID}} selected{{end}}{{end}}>{{.Name}} · {{.ID}} · {{.Agent}} · {{.LastSeen}}</option>{{end}}</select><button class="sec" type="submit">Revisar mesclagem</button></form>
{{with .Source}}<dl class="dados"><dt>Nome</dt><dd>{{.Name}}</dd><dt>ID</dt><dd><code>{{.ID}}</code></dd><dt>Serial</dt><dd>{{.Serial}}</dd><dt>Agente</dt><dd>{{.Agent}}</dd><dt>Último contato</dt><dd>{{.LastSeen}}</dd><dt>Senhas de BIOS guardadas</dt><dd>{{.BIOS}}</dd></dl>
<p class="aviso atencao">Confirme que os dois registros representam o mesmo equipamento físico. Nome ou IP iguais, isoladamente, não comprovam isso. A credencial deste registro será revogada, e ele sairá do parque ativo.</p>
<p>Os relatórios, jobs, solicitações, auditoria e senhas de BIOS permanecerão vinculados aos IDs originais e poderão ser consultados no histórico do equipamento ativo. Jobs ainda pendentes na origem serão cancelados; jobs já entregues precisam terminar antes da mesclagem. A operação não instala nem altera o agente.</p>
<form method="post" action="/painel/maquinas/{{$.Target.ID}}/mesclar" class="descoberta-credencial">
<input type="hidden" name="origem" value="{{.ID}}"><div class="descoberta-campo"><label for="mescla-motivo">Motivo da mesclagem</label><input id="mescla-motivo" name="motivo" minlength="10" maxlength="500" required placeholder="Ex.: reinstalação do agente no mesmo equipamento"></div>
<label class="descoberta-opcao"><input type="checkbox" name="confirmo" value="sim" required><span>Conferi que é o mesmo equipamento e quero manter ativo o registro <code>{{$.Target.ID}}</code>.</span></label>
<button type="submit">Mesclar e preservar histórico</button></form>{{end}}</div>
{{template "fim"}}{{end}}

{{define "historico-maquina"}}{{template "topo" .}}
<p><a href="/painel/maquinas/{{.ID}}">← Voltar ao equipamento ativo</a></p><h1>Histórico e registros incorporados</h1>
<div class="card"><div class="card-cab"><h2>Identidades preservadas</h2><a class="btn sec" href="/painel/maquinas/{{.ID}}/mesclar">Mesclar outro registro</a></div>
<p class="muted">Nenhum histórico ou envelope cifrado foi transferido ou apagado. O registro ativo recebe novos dados; os registros incorporados conservam a origem dos dados antigos. A retenção normal dos relatórios continua valendo; as senhas de BIOS ficam fora dessa retenção.</p>
<div class="tabela"><table><thead><tr><th>Nome / ID</th><th>Estado</th><th>Mesclado em</th><th>Por</th><th>Motivo</th></tr></thead><tbody>{{range .Members}}<tr><td><a href="/painel/maquinas/{{$.ID}}/historico?registro={{.ID}}">{{.Name}}</a><br><code>{{.ID}}</code></td><td>{{if .Active}}ativo{{else}}incorporado · credencial revogada{{end}}</td><td>{{.When}}</td><td>{{.By}}</td><td>{{.Reason}}</td></tr>{{end}}</tbody></table></div></div>
<div class="card"><div class="card-cab"><h2>Relatórios do registro <code>{{.Selected}}</code></h2></div>
<p>Selecione uma identidade na tabela acima para consultar seus relatórios e jobs originais.</p>
<h3>Inventários</h3>{{if .Inventories}}<div class="tabela"><table><thead><tr><th>Recebido</th><th>Relatório</th></tr></thead><tbody>{{range .Inventories}}<tr><td>{{.At}}</td><td><a href="{{.Href}}">Ver inventário #{{.ID}} (JSON)</a></td></tr>{{end}}</tbody></table></div>{{else}}<p class="muted">Nenhum inventário retido para este registro.</p>{{end}}{{if .NextInv}}<p><a href="{{.NextInv}}">Inventários anteriores</a></p>{{end}}
<h3>Buscas de atualizações</h3>{{if .Scans}}<div class="tabela"><table><thead><tr><th>Recebida</th><th>Relatório</th></tr></thead><tbody>{{range .Scans}}<tr><td>{{.At}}</td><td><a href="{{.Href}}">Ver busca #{{.ID}} (JSON)</a></td></tr>{{end}}</tbody></table></div>{{else}}<p class="muted">Nenhuma busca retida para este registro.</p>{{end}}{{if .NextScan}}<p><a href="{{.NextScan}}">Buscas anteriores</a></p>{{end}}
<h3>Últimos 100 jobs</h3>{{if .Jobs}}<div class="tabela"><table><thead><tr><th>Job</th><th>O que era</th><th>Estado</th><th>Criado</th><th>Resultado</th></tr></thead><tbody>{{range .Jobs}}<tr><td>{{.ID}}</td><td>{{.Type}}</td><td><span class="job {{.State}}">{{.StateLabel}}</span></td><td class="nowrap">{{.Created}}</td><td class="detalhe">{{.Detail}}</td></tr>{{end}}</tbody></table></div>{{else}}<p class="muted">Nenhum job retido.</p>{{end}}</div>
<div class="card"><div class="card-cab"><h2>Senhas de BIOS de todos os registros</h2></div>
<p class="muted">Cada estado é a última evidência registrada naquela identidade; uma senha antiga marcada como ativa não comprova que ainda seja a atual. As senhas continuam cifradas com a chave de guarda original. A revelação exige motivo e auditoria.</p>
{{if .BIOS}}<div class="tabela"><table><thead><tr><th>Guarda</th><th>Registro de origem</th><th>Estado registrado</th><th>Criada</th><th>Ação</th></tr></thead><tbody>{{range .BIOS}}<tr><td>{{.ID}}</td><td><code>{{.Origin}}</code></td><td>{{.State}}</td><td>{{.When}}</td><td>{{if .CanReveal}}<form method="post" action="/painel/maquinas/{{.Origin}}/bios/{{.ID}}/revelar" class="inline"><input name="motivo" minlength="10" maxlength="200" required placeholder="Motivo / chamado" aria-label="Motivo para revelar a guarda {{.ID}}"><button class="sec" type="submit">Revelar</button></form>{{else}}<span class="muted">Revelação indisponível: confira a chave de guarda e o estado.</span>{{end}}</td></tr>{{end}}</tbody></table></div>{{else}}<p class="muted">Nenhuma senha de BIOS guardada nos registros.</p>{{end}}</div>
{{template "fim"}}{{end}}

{{define "descoberta-credencial"}}
<div class="card"><div class="card-cab"><h2>Instalação automática do agente Windows</h2><span class="muted">Após cada varredura</span></div>
<p><a href="/painel/descoberta">Abrir visão consolidada da rede</a></p>
<p class="muted">Cadastre uma conta com administração local nas estações. O servidor usa WinRM HTTPS (porta 5986) para instalar nas máquinas Windows sem agente das faixas habilitadas.</p>
{{if .Blocker}}<p class="aviso atencao" role="status">{{.Blocker}}</p>{{else}}<p class="aviso ok">Instalação automática habilitada. Inicie uma varredura para procurar estações.</p>{{end}}
{{if not .KeyReady}}<details class="descoberta-ajuda"><summary>Como configurar a chave de cifragem</summary>
<p>No servidor, gere uma chave em uma pasta segura e configure o arquivo antes de reiniciar o serviço:</p>
<pre class="comando">patchd-server discovery keygen -out /caminho/seguro/discovery.key
PATCHD_DISCOVERY_KEY_FILE=/caminho/seguro/discovery.key</pre>
<p>No deploy Compose/Podman: PATCHD_DISCOVERY_KEY_HOST_FILE aponta para o arquivo no host e PATCHD_DISCOVERY_KEY_FILE=/run/patchd/discovery.key. O processo do servidor precisa de leitura. Guarde uma cópia segura da chave fora do banco.</p></details>{{end}}
<form method="post" action="/painel/configuracao/descoberta" class="descoberta-credencial" autocomplete="off"><input type="hidden" name="voltar" value="descoberta">
<div class="descoberta-campos"><div class="descoberta-campo"><label for="descoberta-usuario">Usuário</label><input id="descoberta-usuario" name="usuario" value="{{.Username}}" maxlength="256" autocomplete="off" placeholder="DOMÍNIO\usuário" required{{if not .KeyReady}} disabled{{end}}><small class="muted">Conta de domínio ou conta administrativa local.</small></div>
<div class="descoberta-campo"><label for="descoberta-senha">Senha</label><input id="descoberta-senha" type="password" name="senha" maxlength="1024" autocomplete="new-password"{{if not .KeyReady}} disabled{{end}}><small class="muted">{{if .HasPassword}}Senha cadastrada. Deixe vazio para manter a senha.{{else}}A senha será cifrada antes de ser salva.{{end}}</small></div></div>
<label class="descoberta-opcao"><input type="checkbox" name="automatico"{{if .Enabled}} checked{{end}}{{if not .KeyReady}} disabled{{end}}><span>Instalar automaticamente após a varredura<small class="muted">Somente Windows sem agente, dentro das faixas habilitadas.</small></span></label>
<div class="descoberta-acoes"><button type="submit"{{if not .KeyReady}} disabled{{end}}>Salvar credencial</button></div>
</form>
<details class="descoberta-ajuda"><summary>Requisitos nas estações e no servidor</summary><ul><li>WinRM HTTPS habilitado na porta 5986, firewall permitindo acesso a partir do servidor e certificado confiável para o IP da estação.</li><li>Conta com permissão para sessão WinRM e instalação de serviços.</li><li>Agente Windows amd64 publicado em Configuração › Agente e PATCHD_PUBLIC_URL com a URL HTTPS alcançável pelas estações.</li></ul><p>Cada instalação usa um token de registro temporário de uso único. A senha não é exibida nem registrada na auditoria.</p></details></div>
{{end}}

{{define "descoberta"}}{{template "topo" .}}
<div class="descoberta-cab"><div><p class="descoberta-eyebrow">AMPLIE A COBERTURA DO PARQUE</p><h1>Descoberta de rede</h1><p class="muted">Veja os endereços encontrados pelo servidor e pelos agentes em um só lugar.</p></div><a class="btn sec" href="/painel/inventario">Abrir inventário</a></div>
{{template "descoberta-resumo" .Overview}}
{{if eq .Tab "geral"}}{{with .Watch}}{{if .Without}}<p class="aviso atencao">{{len .Without}} rede(s) sem vigia: lá, ninguém avisa quando um computador sem o agente liga. <a href="/painel/descoberta?aba=agentes#vigias">Ver quais e o que fazer</a></p>{{end}}{{end}}{{end}}
<nav class="abas" aria-label="Seções da descoberta de rede"><a href="/painel/descoberta"{{if eq .Tab "geral"}} class="ativa" aria-current="page"{{end}}>Visão consolidada</a><a href="/painel/descoberta?aba=agentes"{{if eq .Tab "agentes"}} class="ativa" aria-current="page"{{end}}>Redes dos agentes</a><a href="/painel/descoberta?aba=servidor"{{if eq .Tab "servidor"}} class="ativa" aria-current="page"{{end}}>Faixas e varredura</a><a href="/painel/descoberta?aba=instalacao"{{if eq .Tab "instalacao"}} class="ativa" aria-current="page"{{end}}>Instalação e resultados</a></nav>
{{if ne .Tab "instalacao"}}{{with .Config}}{{if .Blocker}}<details class="descoberta-ajuda descoberta-pendente"><summary>Instalação automática: atenção à configuração</summary><p>{{.Blocker}} <a href="/painel/descoberta?aba=instalacao">Configurar instalação</a></p></details>{{end}}{{end}}{{end}}
{{if or .Scanning (eq .Tab "servidor")}}<div class="card descoberta-status" aria-live="polite"><div class="card-cab"><h2>{{if .Scanning}}Varrendo… · {{.Phase}}{{else if .Phase}}{{.Phase}}{{else if .LastRun}}Última varredura concluída{{else}}Aguardando varredura{{end}}</h2>{{if .Scanning}}<span class="muted">{{.Elapsed}} · atualização a cada 3 segundos</span>{{end}}</div>
{{if .Scanning}}<label for="descoberta-progresso">{{.ScanDone}} de {{.ScanTotal}} endereços processados · {{.Found}} com portas abertas</label><progress id="descoberta-progresso" max="{{.ScanTotal}}" value="{{.ScanDone}}"></progress>{{if .LastIP}}<p class="muted">Último endereço sondado: <code>{{.LastIP}}</code></p>{{end}}{{end}}
{{if .Diagnostics}}<p class="muted">{{.Diagnostics}}</p>{{end}}
{{if .Detail}}<p>{{.Detail}}</p>{{else if .LastRun}}<p>A sondagem terminou. Consulte os totais e o diagnóstico em Últimas varreduras; não há varredura em andamento neste servidor.</p>{{else}}<p>Cadastre uma faixa e clique em Varrer agora. A tela mostrará a sondagem, a consulta ao inventário e cada tentativa de instalação.</p>{{end}}
{{if and .LastRun (eq .Alive 0)}}<p class="aviso atencao">A última varredura não recebeu respostas nas portas 445, 3389, 5986 e 22. Isso não comprova que os equipamentos estejam desligados: pode haver bloqueio no firewall, falta de rota ou serviços desabilitados. Verifique a conectividade a partir da VM ou contêiner do servidor patchd.</p>{{end}}
{{if .Events}}<details class="descoberta-ajuda" open><summary>Atividade desta execução</summary><ol class="descoberta-atividade">{{range .Events}}<li><time>{{.At}}</time><span>{{.Detail}}</span></li>{{end}}</ol><p class="muted">Últimos 30 eventos deste processo. Resultados por estação e histórico de varreduras permanecem no banco.</p></details>{{end}}</div>

{{end}}
{{if eq .Tab "geral"}}<div class="descoberta-contexto"><p>{{if .LastRun}}Última varredura do servidor: {{.LastRun}}.{{else}}O servidor ainda não realizou uma varredura.{{end}}{{if .Alive}} {{.WithAgent}} com agente de {{.Alive}} vivos na descoberta do servidor.{{end}} <a href="/painel/descoberta?aba=servidor">Gerenciar faixas e varrer</a></p></div>
{{if not .PublicURL}}<p class="aviso atencao">Sem PATCHD_PUBLIC_URL: os comandos saem com &lt;endereço-do-servidor&gt; a preencher.</p>{{end}}
<div{{if .Neighbors}} id="vizinhos"{{end}}>{{template "descoberta-lista" .Overview}}</div>{{end}}
{{if eq .Tab "agentes"}}<p class="muted">As redes abaixo usam os relatos dos agentes. A <a href="/painel/descoberta">visão consolidada</a> reúne todos os endereços e permite buscar em todas as redes.</p>{{template "vigias" .Watch}}{{if .Neighbors}}{{template "vizinhos" .Neighbors}}{{else}}<div class="card"><h2>Ative a descoberta pelos agentes</h2><p>Os agentes podem informar vizinhos nas redes que o servidor não alcança.</p><a class="btn sec" href="/painel/configuracao?aba=parametros">Configurar Vizinhos na rede</a></div>{{end}}{{end}}
{{if eq .Tab "servidor"}}<div class="card"><div class="card-cab"><h2>Faixas de busca</h2><span class="muted">{{len .Ranges}} de {{.MaxRanges}}</span></div>
<p class="muted">CIDR (<code>10.0.0.0/24</code>) ou intervalo (<code>10.0.0.10-60</code>). O servidor só alcança as sub-redes que a VM enxerga.</p>
<form method="post" action="/painel/descoberta/faixas" class="linha-faixa">
<input type="text" name="faixa" placeholder="10.0.0.0/24" required aria-label="faixa de IP">
<input type="text" name="nota" placeholder="descrição (opcional)" maxlength="120" aria-label="descrição">
<button type="submit">Cadastrar</button></form>
{{if .Ranges}}<div class="tabela"><table>
<thead><tr><th>Faixa</th><th>Descrição</th><th>Estado</th><th>Criada</th><th></th></tr></thead>
<tbody>{{range .Ranges}}<tr><td><code>{{.Spec}}</code></td><td>{{if .Note}}{{.Note}}{{else}}<span class="muted">—</span>{{end}}</td>
<td>{{if .Enabled}}<span class="descoberta-estado ok">ligada</span>{{else}}<span class="muted">desligada</span>{{end}}</td><td>{{.Created}}</td>
<td class="acoes">{{if .Enabled}}<form method="post" action="/painel/descoberta/faixas/{{.ID}}/desligar" class="inline"><button class="sec" type="submit">Desligar</button></form>{{else}}<form method="post" action="/painel/descoberta/faixas/{{.ID}}/ligar" class="inline"><button class="sec" type="submit">Ligar</button></form>{{end}}
<form method="post" action="/painel/descoberta/faixas/{{.ID}}/remover" class="inline"><button class="sec perigo" type="submit">Remover</button></form></td></tr>{{end}}</tbody></table></div>{{end}}
<form method="post" action="/painel/descoberta/varrer" class="mt"><button type="submit"{{if .Scanning}} disabled{{end}}>Varrer agora</button>{{if .LastRun}} <span class="muted">última: {{.LastRun}}</span>{{end}}</form></div>

{{if .Runs}}<div class="card"><div class="card-cab"><h2>Últimas varreduras</h2></div>
<div class="tabela"><table><thead><tr><th>Quando</th><th>Por</th><th>Endereços</th><th>Com portas abertas</th><th>Sem agente</th><th>Diagnóstico</th></tr></thead>
<tbody>{{range .Runs}}<tr><td>{{.When}}</td><td>{{.By}}</td><td>{{.Scanned}}{{if .Partial}} <span class="muted">(parcial)</span>{{end}}</td><td>{{.Alive}}</td><td>{{.SemAg}}</td><td>{{if .Note}}{{.Note}}{{else}}Concluída{{end}}</td></tr>{{end}}</tbody></table></div></div>{{end}}
{{end}}
{{if eq .Tab "instalacao"}}{{with .Config}}{{template "descoberta-credencial" .}}{{end}}{{if .Installs}}<div class="card"><div class="card-cab"><h2>Instalações automáticas</h2></div><p>Aguardando registro significa que o serviço foi verificado na estação. O registro e o inventário ainda precisam ser recebidos para confirmar a presença do agente.</p><div class="tabela"><table><thead><tr><th>IP</th><th>Resultado</th><th>Atualizado</th><th>Solicitado por</th></tr></thead><tbody>{{range .Installs}}<tr><td>{{.IP}}</td><td>{{.State}}</td><td>{{.At}}</td><td>{{.By}}</td></tr>{{end}}</tbody></table></div></div>{{end}}
{{if not .Installs}}<div class="card"><h2>Resultados de instalação</h2><p class="muted">Nenhuma tentativa registrada. Configure a credencial e as faixas antes de iniciar uma varredura.</p></div>{{end}}{{end}}
{{template "fim"}}{{end}}
` + systemsStrip + dashboardTemplates + myTelegramTemplate + telegramMineTemplate + gaugeTemplates + liveTemplates + outageTemplate + standardizationTemplates + panelGuidanceTemplates))
