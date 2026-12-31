package api

import (
	"bytes"
	"cmp"
	"fmt"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/export"
	"github.com/tasantiago/patchd/internal/identity"
	"github.com/tasantiago/patchd/internal/patrimonio"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/texto"
	"github.com/tasantiago/patchd/internal/version"
)

// Inventário › Equipamentos (Aula 12.2): a frota como o inventário a vê, no formato das
// listas do ITOM: busca por campo, ordem por coluna, páginas de 15, 25 ou 50, e CSV com o
// mesmo filtro. A Frota continua sendo a visão do compliance.
//
// Filtro, ordem e páginas são feitos aqui, em Go, sobre a frota inteira: uma consulta
// (InventoryList) traz 1500 máquinas em milissegundos, e o IP principal sai do estado
// (Aula 12.1), que o banco não sabe escolher. Com dezenas de milhares de máquinas, o
// filtro e a página iriam para o SQL.

// onlineWithin: sem check-in há mais que isso, a máquina aparece offline. O check-in é de
// hora em hora (±10%); dois perdidos seguidos já dizem que a máquina não está na rede.
const onlineWithin = 2 * time.Hour

// Páginas: as opções do ITOM, e 25 de partida.
var perPageOptions = []int{15, 25, 50}

const (
	defaultPerPage = 25
	maxSearchLen   = 100
)

// Campos da busca: a chave vai na URL (?campo=); "todos" procura em todos.
var searchFields = []struct{ Key, Label string }{
	{"todos", "Todos os campos"}, {"nome", "Nome"}, {"ip", "IP"}, {"serial", "Serial"},
	{"so", "Sistema"}, {"modelo", "Fabricante e modelo"}, {"agente", "Versão do agente"}, {"categoria", "Categoria"},
	{"usuario", "Usuário conectado"},
	{"tombo", "Tombo"}, {"local", "Prédio, sala e unidade"}, {"bem", "Descrição do bem"}, // Aula 23.6
}

// Colunas da tabela, na ordem; a chave vai na URL (?ordem=).
var equipColumns = []struct{ Key, Label string }{
	{"nome", "Nome"}, {"tombo", "Tombo"}, {"local", "Local"}, // Aula 23.6
	{"status", "Status"}, {"agente", "Agente"}, {"ip", "IP"}, {"usuario", "Usuário"},
	{"inventario", "Inventário"}, {"contato", "Último contato"}, {"canal", "Canal"},
	{"so", "Sistema"}, {"categoria", "Categoria"}, {"serial", "Serial"}, {"bios", "Senha da BIOS"},
}

// Filtros do firmware (Aula 21.2): os cartões da segunda linha.
const (
	fwSemSenha      = "sem-senha"             // senha de administrador da BIOS não definida
	fwSecureBootOff = "secure-boot-desligado" // Secure Boot desligado (inclui o BIOS legado)
	fwTPM           = "tpm"                   // sem TPM, ou TPM 1.2
	fwUnknown       = "sem-info"              // a senha não foi informada (agente anterior, modelo sem a interface)
)

var fwFilters = []string{fwSemSenha, fwSecureBootOff, fwTPM, fwUnknown}

// Filtros de status (os cartões do topo).
const (
	statusOnline  = "online"
	statusOffline = "offline"
	statusNoState = "sem-estado"
	// statusNoInventory: registrou e nunca mandou o inventário (sem nome, sem sistema).
	statusNoInventory = "sem-inventario"
)

// --- Categoria pelo hardware -------------------------------------------------------

// Tipos de chassi do SMBIOS (DMTF DSP0134, 7.4.1), agrupados como o ITOM mostra.
var chassisCategory = map[string]string{
	"3": "Desktop", "4": "Desktop", "5": "Desktop", "6": "Desktop", "7": "Desktop", "13": "Desktop",
	"15": "Desktop", "16": "Desktop", "24": "Desktop", "34": "Desktop", "35": "Desktop", "36": "Desktop",
	"8": "Notebook", "9": "Notebook", "10": "Notebook", "14": "Notebook", "31": "Notebook", "32": "Notebook",
	"30": "Tablet",
	"17": "Servidor", "23": "Servidor", "25": "Servidor", "28": "Servidor", "29": "Servidor",
}

// virtualHints: o fabricante ou o modelo que os hipervisores gravam no SMBIOS da VM. Vem
// antes do chassi: a VM do VMware diz chassi 1 (outro) e a do Hyper-V diz 3 (desktop).
var virtualHints = []string{"vmware", "virtualbox", "innotek", "qemu", "kvm", "xen", "parallels", "bochs", "virtual machine", "red hat", "nutanix", "openstack", "ovirt", "google compute", "amazon ec2"}

// virtualMachine diz se o hardware é de uma VM: a BIOS dela é a do servidor que a hospeda.
func virtualMachine(manufacturer, model string) bool {
	hw := strings.ToLower(manufacturer + " " + model)
	return slices.ContainsFunc(virtualHints, func(h string) bool { return strings.Contains(hw, h) })
}

// category: Virtual, Desktop, Notebook, Tablet, Servidor, Outro ou "" (não informado).
func category(manufacturer, model, chassis string) string {
	if virtualMachine(manufacturer, model) {
		return "Virtual"
	}
	// macOS: o modelo diz a família (MacBookPro18,1, iMac21,1...). "Mac14,2" pode ser
	// notebook ou desktop: fica sem categoria, em vez de um palpite.
	switch {
	case strings.HasPrefix(model, "MacBook"):
		return "Notebook"
	case strings.HasPrefix(model, "iMac"), strings.HasPrefix(model, "Macmini"), strings.HasPrefix(model, "MacPro"):
		return "Desktop"
	}
	if c, ok := chassisCategory[strings.TrimSpace(chassis)]; ok {
		return c
	}
	if chassis == "" || chassis == "1" || chassis == "2" { // vazio, "outro", "desconhecido"
		return ""
	}
	return "Outro"
}

// --- A lista ------------------------------------------------------------------------

// equip é uma máquina na lista: os valores mostrados e as chaves de ordem.
type equip struct {
	ID, Name, OS, Agent, IP, Channel, Category, Serial, Manufacturer, Model string
	OSFamily                                                                string
	Server                                                                  bool // servidor ou máquina virtual (servers.go)
	IPFromCheckin                                                           bool // sem estado: o IP é o que o servidor viu
	Online, HasState                                                        bool
	LastSeen                                                                time.Time
	Collected                                                               *time.Time
	ip                                                                      netip.Addr
	ips                                                                     []netip.Addr          // todos os IPv4 (placas e check-in), para a faixa
	Users                                                                   []protocol.LoggedUser // Aula 15.6
	Central                                                                 *protocol.CentralGone // o arquivo da Central sumiu
	// Aula 21.2: o firmware, das colunas do inventário.
	FWMode, FWTPM, FWInterface string
	FWSecureBoot, FWAdmin      *bool
	// Aula 23.6: o bem do patrimônio, pelo tombo no nome (vazio: nenhum casou).
	Asset store.AssetLocation
	// SysDisk: o disco do sistema, do estado (docs/renovacao.md); nil: não informado.
	SysDisk *protocol.Disk
}

// withAssets liga cada máquina ao bem do patrimônio pelos dígitos do nome (Aula 23.6).
func withAssets(list []equip, byTombo map[string]store.AssetLocation) {
	if len(byTombo) == 0 {
		return
	}
	for i := range list {
		if a, ok := patrimonio.Match(list[i].Name, byTombo); ok {
			list[i].Asset = a
		}
	}
}

// localText: prédio e sala, numa linha (a coluna Local e a ordem dela).
func (e equip) localText() string {
	switch {
	case e.Asset.Building == "":
		return e.Asset.Room
	case e.Asset.Room == "":
		return texto.PlaceName(e.Asset.Building)
	}
	return texto.PlaceName(e.Asset.Building) + " · " + texto.PlaceName(e.Asset.Room)
}

// fwMatch: a máquina entra no filtro do firmware.
func (e equip) fwMatch(f string) bool {
	switch f {
	case fwSemSenha:
		return e.FWAdmin != nil && !*e.FWAdmin
	case fwSecureBootOff:
		return e.FWSecureBoot != nil && !*e.FWSecureBoot
	case fwTPM:
		return e.FWTPM == protocol.TPMNone || e.FWTPM == "1.2"
	case fwUnknown:
		return e.FWAdmin == nil
	}
	return true
}

// biosText: a coluna "Senha da BIOS".
func (e equip) biosText() string {
	switch {
	case e.FWAdmin == nil:
		return ""
	case *e.FWAdmin:
		return "definida"
	}
	return "não definida"
}

// userLabel: como a conta aparece nas listas: o nome de exibição, ou a conta.
func userLabel(u protocol.LoggedUser) string {
	if u.DisplayName != "" {
		return u.DisplayName
	}
	return u.Account
}

// userKey: o usuário da lista (o primeiro: ativo, de console), para ordenar e mostrar.
func (e equip) userKey() string {
	if len(e.Users) == 0 {
		return ""
	}
	return userLabel(e.Users[0])
}

func buildEquip(rows []store.InventoryRow, now time.Time) []equip {
	out := make([]equip, 0, len(rows))
	for _, r := range rows {
		e := equip{ID: r.ID, Name: r.Hostname, OS: strings.TrimSpace(r.OSName + " " + r.OSVersion), Agent: r.AgentVersion,
			Manufacturer: r.Manufacturer, Model: r.Model, Category: category(r.Manufacturer, r.Model, r.ChassisType),
			LastSeen: r.LastSeenAt, Collected: r.CollectedAt, Online: now.Sub(r.LastSeenAt) <= onlineWithin,
			FWMode: r.FWMode, FWTPM: r.FWTPM, FWInterface: r.FWInterface, FWSecureBoot: r.FWSecureBoot, FWAdmin: r.FWAdmin}
		e.OSFamily = strings.ToLower(strings.TrimSpace(r.OSFamily))
		// Para inventários antigos sem família, use apenas o nome do sistema.
		if e.OSFamily == "" {
			name := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(r.OSName)), "microsoft ")
			if name == "windows" || strings.HasPrefix(name, "windows ") {
				e.OSFamily = "windows"
			}
		}
		if s, ok := identity.NormalizeSerial(r.Serial); ok {
			e.Serial = s
		}
		switch {
		case r.CheckinTLS == nil:
		case *r.CheckinTLS:
			e.Channel = "HTTPS"
		default:
			e.Channel = "HTTP"
		}
		e.Server = serverLike(e.Category, r.OSName, r.State)
		if r.State != nil {
			e.HasState = true
			e.IP = r.State.PrimaryIPv4(r.CheckinAddr)
			e.Users = r.State.Users
			e.Central = r.State.Central
			if i := slices.IndexFunc(r.State.Disks, func(d protocol.Disk) bool { return d.Mount == "C:" || d.Mount == "/" }); i >= 0 {
				e.SysDisk = &r.State.Disks[i]
			}
			for _, n := range r.State.Interfaces {
				for _, a := range n.IPv4 {
					if p, err := netip.ParsePrefix(a); err == nil && !p.Addr().IsLinkLocalUnicast() && !p.Addr().IsLoopback() {
						e.ips = append(e.ips, p.Addr())
					}
				}
			}
		}
		if a, err := netip.ParseAddr(r.CheckinAddr); err == nil {
			e.ips = append(e.ips, a.Unmap())
		}
		if e.IP == "" && r.CheckinAddr != "" {
			e.IP, e.IPFromCheckin = r.CheckinAddr, true
		}
		e.ip, _ = netip.ParseAddr(e.IP)
		out = append(out, e)
	}
	return out
}

// equipQuery é o que a URL pede, já conferido.
type equipQuery struct {
	OS                      string // família do sistema da visão atual
	Field, Q, Status, Order string
	Firmware                string // Aula 21.2
	Building                string // Aula 23.6: o prédio do patrimônio (exato)
	Desc                    bool
	Per, Page               int
}

func parseEquipQuery(v url.Values) equipQuery {
	q := equipQuery{Field: "todos", Order: "nome", Per: defaultPerPage, Page: 1}
	if v.Get("so") == "windows" {
		q.OS = "windows"
	}
	if f := v.Get("campo"); slices.ContainsFunc(searchFields, func(s struct{ Key, Label string }) bool { return s.Key == f }) {
		q.Field = f
	}
	q.Q = strings.TrimSpace(v.Get("q"))
	q.Q = texto.Clip(q.Q, maxSearchLen) // Aula 20.3: sem partir caractere, sem UTF-8 inválido da URL
	if s := v.Get("status"); s == statusOnline || s == statusOffline || s == statusNoState || s == statusNoInventory {
		q.Status = s
	}
	if f := v.Get("firmware"); slices.Contains(fwFilters, f) {
		q.Firmware = f
	}
	q.Building = texto.Clip(strings.TrimSpace(v.Get("predio")), 200)
	if o := v.Get("ordem"); slices.ContainsFunc(equipColumns, func(c struct{ Key, Label string }) bool { return c.Key == o }) {
		q.Order = o
	}
	q.Desc = v.Get("dir") == "desc"
	if n, _ := strconv.Atoi(v.Get("por")); slices.Contains(perPageOptions, n) {
		q.Per = n
	}
	if n, _ := strconv.Atoi(v.Get("pagina")); n > 1 {
		q.Page = n
	}
	return q
}

// values é a URL canônica da consulta (sem os valores de partida).
func (q equipQuery) values() url.Values {
	v := url.Values{}
	if q.OS != "" {
		v.Set("so", q.OS)
	}
	if q.Q != "" {
		v.Set("q", q.Q)
		if q.Field != "todos" {
			v.Set("campo", q.Field)
		}
	}
	if q.Status != "" {
		v.Set("status", q.Status)
	}
	if q.Firmware != "" {
		v.Set("firmware", q.Firmware)
	}
	if q.Building != "" {
		v.Set("predio", q.Building)
	}
	if q.Order != "nome" {
		v.Set("ordem", q.Order)
	}
	if q.Desc {
		v.Set("dir", "desc")
	}
	if q.Per != defaultPerPage {
		v.Set("por", strconv.Itoa(q.Per))
	}
	if q.Page > 1 {
		v.Set("pagina", strconv.Itoa(q.Page))
	}
	return v
}

// ipRange: a busca é uma faixa de IP (no campo IP ou em todos os campos).
func (q equipQuery) ipRange() (ipRange, bool) {
	if q.Field != "ip" && q.Field != "todos" {
		return ipRange{}, false
	}
	return parseIPRange(q.Q)
}

// A visão por sistema sozinha não libera um lote de aposentadoria.
func (q equipQuery) hasFilter() bool {
	return q.Q != "" || q.Status != "" || q.Firmware != "" || q.Building != ""
}

func (q equipQuery) href(path string) string {
	if v := q.values(); len(v) > 0 {
		return path + "?" + v.Encode()
	}
	return path
}

// texts: onde a busca procura, campo a campo.
func (e equip) texts(field string) []string {
	switch field {
	case "nome":
		return []string{e.Name, e.ID}
	case "ip":
		return []string{e.IP}
	case "serial":
		return []string{e.Serial}
	case "so":
		return []string{e.OS}
	case "modelo":
		return []string{e.Manufacturer + " " + e.Model}
	case "agente":
		return []string{e.Agent}
	case "categoria":
		return []string{e.Category}
	case "usuario":
		return e.userTexts()
	case "tombo":
		return []string{e.Asset.Tombo}
	case "local":
		return []string{e.Asset.Building, e.Asset.Room, e.Asset.Unit}
	case "bem":
		return []string{e.Asset.Description, e.Asset.Subgroup}
	}
	return append([]string{e.Name, e.ID, e.IP, e.Serial, e.OS, e.Manufacturer + " " + e.Model, e.Agent, e.Category,
		e.Asset.Tombo, e.Asset.Building, e.Asset.Room, e.Asset.Unit, e.Asset.Description}, e.userTexts()...)
}

// userTexts: a conta (com e sem o domínio) e o nome de cada usuário conectado.
func (e equip) userTexts() []string {
	var out []string
	for _, u := range e.Users {
		out = append(out, u.Account, u.DisplayName)
	}
	return out
}

// inRange: algum IPv4 da máquina está na faixa.
func (e equip) inRange(r ipRange) bool { return slices.ContainsFunc(e.ips, r.contains) }

func (q equipQuery) outsideOS(e equip) bool {
	return q.OS != "" && e.OSFamily != q.OS
}

// filterEquip: status e busca (sem diferença de maiúsculas, em qualquer parte do texto). Na
// busca por IP (ou em todos os campos), uma faixa (10.1.2.0/24, 10.1.2.10-50, 10.1.2.*) vale
// pela faixa, não pelo texto.
func filterEquip(list []equip, q equipQuery) []equip {
	needle := foldText(q.Q)
	rng, isRange := q.ipRange()
	out := []equip{}
	for _, e := range list {
		if q.outsideOS(e) {
			continue
		}
		switch q.Status {
		case statusOnline:
			if !e.Online {
				continue
			}
		case statusOffline:
			if e.Online {
				continue
			}
		case statusNoState:
			if e.HasState {
				continue
			}
		case statusNoInventory:
			if e.Collected != nil {
				continue
			}
		}
		if !e.fwMatch(q.Firmware) {
			continue
		}
		if q.Building != "" && e.Asset.Building != q.Building {
			continue
		}
		if isRange {
			if !e.inRange(rng) {
				continue
			}
		} else if needle != "" && !slices.ContainsFunc(e.texts(q.Field), func(s string) bool { return strings.Contains(foldText(s), needle) }) {
			continue
		}
		out = append(out, e)
	}
	return out
}

// emptyLast: valor vazio vai para o fim nas duas direções (uma coluna ordenada não
// começa com uma página de "—").
func emptyLast(a, b bool) (int, bool) {
	switch {
	case a && b:
		return 0, true
	case a:
		return 1, true
	case b:
		return -1, true
	}
	return 0, false
}

// compareEquip compara pela coluna; 0 quando iguais (o desempate é o nome).
func compareEquip(a, b equip, order string) int {
	text := func(x, y string) int { return cmp.Compare(strings.ToLower(x), strings.ToLower(y)) }
	switch order {
	case "status":
		return cmp.Compare(btoi(!a.Online), btoi(!b.Online))
	case "agente":
		if c, err := version.CompareSemver(a.Agent, b.Agent); err == nil {
			return c
		}
		return text(a.Agent, b.Agent)
	case "ip":
		return a.ip.Compare(b.ip)
	case "usuario":
		return text(a.userKey(), b.userKey())
	case "inventario":
		if a.Collected == nil || b.Collected == nil {
			return 0 // o vazio já foi para o fim em sortEquip
		}
		return a.Collected.Compare(*b.Collected)
	case "contato":
		return a.LastSeen.Compare(b.LastSeen)
	case "canal":
		return text(a.Channel, b.Channel)
	case "so":
		return text(a.OS, b.OS)
	case "categoria":
		return text(a.Category, b.Category)
	case "serial":
		return text(a.Serial, b.Serial)
	case "tombo": // como número: 9999 antes de 10000
		if c := cmp.Compare(len(a.Asset.Tombo), len(b.Asset.Tombo)); c != 0 {
			return c
		}
		return cmp.Compare(a.Asset.Tombo, b.Asset.Tombo)
	case "local":
		return text(a.localText(), b.localText())
	case "bios": // não definida antes de definida (o vazio já foi para o fim)
		if a.FWAdmin == nil || b.FWAdmin == nil {
			return 0 // duas sem o dado: empate
		}
		return cmp.Compare(btoi(*a.FWAdmin), btoi(*b.FWAdmin))
	}
	return text(a.Name, b.Name)
}

func btoi(b bool) int {
	if b {
		return 1
	}
	return 0
}

// isEmpty: a coluna não tem valor nessa máquina.
func (e equip) isEmpty(order string) bool {
	switch order {
	case "nome":
		return e.Name == ""
	case "agente":
		return e.Agent == ""
	case "ip":
		return !e.ip.IsValid()
	case "usuario":
		return len(e.Users) == 0
	case "inventario":
		return e.Collected == nil
	case "canal":
		return e.Channel == ""
	case "so":
		return e.OS == ""
	case "categoria":
		return e.Category == ""
	case "serial":
		return e.Serial == ""
	case "bios":
		return e.FWAdmin == nil
	case "tombo":
		return e.Asset.Tombo == ""
	case "local":
		return e.localText() == ""
	}
	return false
}

func sortEquip(list []equip, order string, desc bool) {
	slices.SortStableFunc(list, func(a, b equip) int {
		if c, ok := emptyLast(a.isEmpty(order), b.isEmpty(order)); ok && c != 0 {
			return c
		}
		c := compareEquip(a, b, order)
		if desc {
			c = -c
		}
		if c != 0 {
			return c
		}
		if c := cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)); c != 0 {
			return c
		}
		return cmp.Compare(a.ID, b.ID)
	})
}

// --- A página -----------------------------------------------------------------------

type equipRow struct {
	ID, Name, Agent, IP, Collected, Seen, Channel, OS, Category, Serial string
	BIOS                                                                string // Aula 21.2
	BIOSMissing                                                         bool
	Tombo, Building, Room, AssetHint                                    string // Aula 23.6
	User, UserAll                                                       string // o primeiro usuário; todos, na dica
	UserMore                                                            int    // quantos além do primeiro
	Online, HasState, IPFromCheckin                                     bool
}

type equipView struct {
	pageBase
	Links                  *screenLinks // as telas do painel com o que se digitou
	Total, Online, Offline int
	NoInventory            int    // registradas que nunca mandaram o inventário
	KPINoInv               string // o link do cartão delas
	Status                 string
	// Aula 21.2: a segunda linha de cartões, a do firmware.
	Firmware                  string
	FWCards                   []fwCard
	KPIAll, KPIOnline, KPIOff string // links dos cartões (mantêm a busca)
	Fields                    []optView
	Q                         string
	Pers                      []optView
	Order, Dir                string // a ordem atual, para o formulário
	Cols                      []colView
	Rows                      []equipRow
	Found                     int
	Shown                     string // "1–25 de 132"
	Prev, Next                string
	Pages                     []pageLink
	CSV, Labels               string
	HasFilter                 bool
	Buildings                 []optView // Aula 23.6: os prédios do patrimônio com máquina
	Building                  string
	Range                     string // a busca é uma faixa de IP: o que ela cobre
	// Retire: o lote "aposentar as encontradas que estão offline" (admin, com filtro).
	Retire *equipBatch
}

// equipBatch: o formulário do lote, com o filtro em campos escondidos e a contagem que o
// admin viu (o servidor refaz o filtro e confere).
type equipBatch struct {
	OS, Q, Field, Status, Firmware, Building string
	N                                        int
	Offline                                  int // aposentar: quantas das encontradas estão offline
}

// fwCard: um cartão do firmware: a contagem e o link do filtro (que mantém a busca e o status).
type fwCard struct {
	Key, Label, Sub, Href, Class string
	N                            int
	Active                       bool
}

type optView struct {
	Value, Label string
	Selected     bool
}

type colView struct {
	Label, Href, Arrow, Sort string // Sort: aria-sort (ascending, descending ou "")
}

type pageLink struct {
	N       int
	Href    string
	Current bool
	Gap     bool // "…" no lugar das páginas omitidas
}

// pageLinks: a primeira, a última e duas de cada lado da atual; o resto vira "…".
func pageLinks(q equipQuery, pages int) []pageLink {
	var out []pageLink
	last := 0
	for n := 1; n <= pages; n++ {
		if n != 1 && n != pages && (n < q.Page-2 || n > q.Page+2) {
			continue
		}
		if last != 0 && n > last+1 {
			out = append(out, pageLink{Gap: true})
		}
		p := q
		p.Page = n
		out = append(out, pageLink{N: n, Href: p.href("/painel/inventario"), Current: n == q.Page})
		last = n
	}
	return out
}

func (a *api) equipmentPage(w http.ResponseWriter, r *http.Request) {
	q := parseEquipQuery(r.URL.Query())
	v := equipView{pageBase: a.base(r, "Equipamentos", "inventario"), Q: q.Q, Status: q.Status, Order: q.Order}
	v.Sub = q.OS
	if q.Desc {
		v.Dir = "desc"
	}
	rows, err := a.inventoryList(r.Context())
	if err != nil {
		a.internalError(w, r, "listar o inventário", err)
		return
	}
	now := a.now()
	all := buildEquip(rows, now)
	// Os cartões e os prédios também devem refletir o sistema selecionado.
	if q.OS != "" {
		all = slices.DeleteFunc(all, q.outsideOS)
	}
	assets, err := a.assetMap(r.Context())
	if err != nil {
		a.internalError(w, r, "ler o patrimônio", err)
		return
	}
	withAssets(all, assets)
	v.Total = len(all)
	// Aula 23.6: o filtro de prédio lista os prédios que têm máquina na frota.
	v.Building = q.Building
	seen := map[string]bool{}
	for _, e := range all {
		if b := e.Asset.Building; b != "" && !seen[b] {
			seen[b] = true
			v.Buildings = append(v.Buildings, optView{Value: b, Label: texto.PlaceName(b), Selected: b == q.Building})
		}
	}
	slices.SortFunc(v.Buildings, func(x, y optView) int { return cmp.Compare(x.Label, y.Label) })
	for _, e := range all {
		if e.Online {
			v.Online++
		}
		if e.Collected == nil {
			v.NoInventory++
		}
	}
	v.Offline = v.Total - v.Online

	// Os cartões trocam o status e mantêm a busca; voltam para a primeira página.
	kpi := func(status string) string {
		k := q
		k.Status, k.Page = status, 1
		return k.href("/painel/inventario")
	}
	v.KPIAll, v.KPIOnline, v.KPIOff, v.KPINoInv = kpi(""), kpi(statusOnline), kpi(statusOffline), kpi(statusNoInventory)

	// Aula 21.2: os cartões do firmware contam a frota toda (como os de cima) e filtram;
	// clicar no ativo tira o filtro.
	v.Firmware = q.Firmware
	for _, c := range []fwCard{
		{Key: fwSemSenha, Label: "BIOS sem senha", Sub: "senha de administrador não definida", Class: "v-vermelho"},
		{Key: fwSecureBootOff, Label: "Secure Boot desligado", Sub: "inclui o BIOS legado", Class: "v-laranja"},
		{Key: fwTPM, Label: "TPM ausente ou 1.2", Sub: "o Windows 11 pede o 2.0", Class: "v-laranja"},
	} {
		for _, e := range all {
			if e.fwMatch(c.Key) {
				c.N++
			}
		}
		k := q
		k.Firmware, k.Page, c.Active = c.Key, 1, c.Key == q.Firmware
		if c.Active {
			k.Firmware = ""
		}
		c.Href = k.href("/painel/inventario")
		v.FWCards = append(v.FWCards, c)
	}

	for _, f := range searchFields {
		v.Fields = append(v.Fields, optView{Value: f.Key, Label: f.Label, Selected: f.Key == q.Field})
	}
	for _, n := range perPageOptions {
		v.Pers = append(v.Pers, optView{Value: strconv.Itoa(n), Label: strconv.Itoa(n), Selected: n == q.Per})
	}
	for _, c := range equipColumns {
		s := q
		s.Order, s.Page = c.Key, 1
		cv := colView{Label: c.Label}
		if c.Key == q.Order {
			s.Desc = !q.Desc
			cv.Arrow, cv.Sort = "▲", "ascending"
			if q.Desc {
				cv.Arrow, cv.Sort = "▼", "descending"
			}
		} else {
			s.Desc = false
		}
		cv.Href = s.href("/painel/inventario")
		v.Cols = append(v.Cols, cv)
	}

	found := filterEquip(all, q)
	sortEquip(found, q.Order, q.Desc)
	v.Found, v.HasFilter = len(found), q.hasFilter()
	if r, ok := q.ipRange(); ok {
		v.Range = fmt.Sprintf("faixa de IP de %s a %s", r.lo, r.hi)
	}
	equipBatchFlash(r.URL.Query(), &v.pageBase)
	if v.Admin && v.HasFilter && len(found) > 0 {
		off := 0
		for _, e := range found {
			if !e.Online {
				off++
			}
		}
		if off > 0 {
			v.Retire = &equipBatch{OS: q.OS, Q: q.Q, Field: q.Field, Status: q.Status, Firmware: q.Firmware, Building: q.Building, N: len(found), Offline: off}
		}
	}
	csvQ := q
	csvQ.Page, csvQ.Per = 1, defaultPerPage
	v.CSV = csvQ.href("/painel/inventario.csv")
	v.Labels = csvQ.labelsHref()

	pages := max(1, (len(found)+q.Per-1)/q.Per)
	if q.Page > pages {
		q.Page = pages
	}
	from := (q.Page - 1) * q.Per
	to := min(from+q.Per, len(found))
	if len(found) > 0 {
		v.Shown = fmt.Sprintf("%d–%d de %d", from+1, to, len(found))
	}
	if q.Page > 1 {
		p := q
		p.Page--
		v.Prev = p.href("/painel/inventario")
	}
	if q.Page < pages {
		p := q
		p.Page++
		v.Next = p.href("/painel/inventario")
	}
	if pages > 1 {
		v.Pages = pageLinks(q, pages)
	}
	for _, e := range found[from:to] {
		row := equipRow{ID: e.ID, Name: dash(e.Name), Agent: dash(e.Agent), IP: dash(e.IP), Channel: dash(e.Channel),
			OS: dash(e.OS), Category: dash(e.Category), Serial: dash(e.Serial),
			Online: e.Online, HasState: e.HasState, IPFromCheckin: e.IPFromCheckin,
			Seen: ago(now.Sub(e.LastSeen)), Collected: "—", BIOS: dash(e.biosText()), BIOSMissing: e.FWAdmin != nil && !*e.FWAdmin,
			Tombo: e.Asset.Tombo, Building: e.Asset.Building, Room: e.Asset.Room}
		if e.Asset.Tombo != "" {
			var hint []string
			for _, s := range []string{e.Asset.Unit, e.Asset.Description, e.Asset.Subgroup} {
				if s != "" {
					hint = append(hint, s)
				}
			}
			row.AssetHint = strings.Join(hint, " · ")
		}
		if e.Collected != nil {
			row.Collected = a.stamp(*e.Collected)
		}
		row.User, row.UserAll = "—", usersSummary(e.Users)
		if len(e.Users) > 0 {
			row.User, row.UserMore = userLabel(e.Users[0]), len(e.Users)-1
		}
		v.Rows = append(v.Rows, row)
	}
	if q.Q != "" && q.Field == "todos" && q.Page <= 1 {
		v.Links = a.screenLinksFor(r.Context(), v.pageBase, q.Q)
	}
	a.render(w, r, http.StatusOK, "inventario", v)
}

// stamp: a hora no fuso do painel (PATCHD_TIMEZONE, Aula 11.1); sem fuso, em UTC e dito.
// Uma data que não existe (o valor zero) sai como traço, não como "01/01/0001".
func (a *api) stamp(t time.Time) string {
	if t.IsZero() {
		return "—"
	}
	if tz := a.tz(); tz != "" {
		if loc, err := time.LoadLocation(tz); err == nil {
			return t.In(loc).Format("02/01/2006 15:04")
		}
	}
	return t.UTC().Format("02/01/2006 15:04") + " UTC"
}

// equipmentCSV: a mesma busca e a mesma ordem da página, sem páginas.
func (a *api) equipmentCSV(w http.ResponseWriter, r *http.Request) {
	a.syncPlaceAcronyms()
	q := parseEquipQuery(r.URL.Query())
	rows, err := a.inventoryList(r.Context())
	if err != nil {
		a.internalError(w, r, "listar o inventário", err)
		return
	}
	all := buildEquip(rows, a.now())
	assets, err := a.assetMap(r.Context())
	if err != nil {
		a.internalError(w, r, "ler o patrimônio", err)
		return
	}
	withAssets(all, assets)
	found := filterEquip(all, q)
	sortEquip(found, q.Order, q.Desc)
	out := make([][]string, 0, len(found))
	for _, e := range found {
		status, ipSrc, collected := "offline", "", ""
		if e.Online {
			status = "online"
		}
		switch {
		case e.IPFromCheckin:
			ipSrc = "check-in"
		case e.IP != "":
			ipSrc = "interface"
		}
		if e.Collected != nil {
			collected = export.When(*e.Collected)
		}
		out = append(out, []string{e.ID, e.Name, status, e.Agent, e.IP, ipSrc, collected, export.When(e.LastSeen),
			e.Channel, e.OS, e.Category, e.Manufacturer, e.Model, e.Serial, usersSummary(e.Users),
			e.FWMode, yesNoCSV(e.FWSecureBoot), e.FWTPM, yesNoCSV(e.FWAdmin), e.FWInterface, // Aula 21.2
			e.Asset.Tombo, e.Asset.Building, e.Asset.Room, e.Asset.Unit, e.Asset.Description, e.Asset.Subgroup}) // Aula 23.6
	}
	name := "patchd-equipamentos-" + a.now().UTC().Format("20060102-1504") + ".csv"
	a.sendCSV(w, r, name, len(out), func(b *bytes.Buffer) error {
		return export.Table(b, []string{"maquina", "nome", "status", "agente", "ip", "ip_origem", "inventario_coletado_utc",
			"ultimo_contato_utc", "canal", "sistema", "categoria", "fabricante", "modelo", "serial", "usuarios",
			"firmware_modo", "secure_boot", "tpm", "senha_admin_bios", "senha_bios_fonte",
			"tombo", "predio", "sala", "uo", "bem", "subgrupo_bem"}, out)
	})
}

// yesNoCSV: sim, nao ou vazio (não se sabe).
func yesNoCSV(p *bool) string {
	switch {
	case p == nil:
		return ""
	case *p:
		return "sim"
	}
	return "nao"
}
