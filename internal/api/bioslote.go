package api

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/tasantiago/patchd/internal/biospw"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/machinebox"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/patrimonio"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/texto"
)

// Senha da BIOS em lote (docs/bios-senha.md, seção 12). A tela da máquina prepara e grava uma
// senha por vez; aqui o admin escolhe as situações (sem senha, com a senha do .bat no
// Registro, com uma senha padrão), confere a lista e o servidor faz, máquina por máquina, o
// mesmo que a tela faz: sorteia a senha da guarda e cria o job bios_password. As regras da
// gravação não mudam: uma chamada ao fabricante por job, sem nova tentativa automática.

// As situações de uma máquina. As quatro primeiras entram num lote; as outras só aparecem na
// contagem.
const (
	loteDefine    = "definir"   // a BIOS está sem senha: a da guarda é definida
	loteMarker    = "marcador"  // com senha, e o Registro tem a que o .bat deixou (seção 11)
	loteDefault   = "padrao"    // com senha, sem marcador: a padrão do fabricante ou a digitada no lote
	loteSeen      = "vista"     // a senha da guarda vale, e alguém já a revelou: trocar (só nesta tela; ver lot)
	loteGuard     = "guarda"    // a senha da guarda já vale
	loteLost      = "sumiu"     // a guarda tem uma senha ativa, e a BIOS está sem nenhuma: definir outra
	loteRunning   = "andamento" // um job de gravação está a caminho
	loteUncertain = "incerta"   // há uma senha incerta: alguém confere na BIOS
	lotePerson    = "pessoa"    // precisa de uma decisão (a tela da máquina)
	loteExempt    = "excecao"   // fora do controle da BIOS: máquina virtual, ou decisão de um administrador (docs/excecoes.md)
	loteBlocked   = "bloqueada" // o patchd não grava nesta máquina (ou ainda não sabe)
)

var loteSelectable = []string{loteDefine, loteLost, loteMarker, loteDefault, loteSeen, loteGuard}

var loteLabel = map[string]struct{ name, does string }{
	loteDefine:    {"Sem senha na BIOS", "define a senha da guarda"},
	loteLost:      {"Tinha a da guarda, e hoje está sem senha", "define outra; alguém a tirou na tela da BIOS, ou a placa foi trocada"},
	loteMarker:    {"Com a senha que o .bat deixou no Registro", "troca pela da guarda; o agente lê a atual na própria máquina e a apaga do Registro"},
	loteDefault:   {"Com senha, sem marcador", "troca pela da guarda, usando como atual a padrão do fabricante ou a digitada no lote"},
	loteSeen:      {"Com a senha da guarda, já vista por alguém", "troca por outra: a que foi revelada deixa de valer"},
	loteGuard:     {"Já com a senha da guarda", "nada a fazer; marcada, troca por outra as que têm a idade escolhida abaixo"},
	loteRunning:   {"Gravação a caminho", "o job espera o check-in da máquina (até 24 h)"},
	loteUncertain: {"Senha incerta", "alguém confere na BIOS qual vale, na tela da máquina"},
	lotePerson:    {"Precisa de uma pessoa", "a tela da máquina decide"},
	loteExempt:    {"Exceção", "máquina virtual, ou posta de fora por um administrador: nada a fazer"},
	loteBlocked:   {"Fora do alcance", "o patchd não grava nesta máquina"},
}

// Limites do lote.
const (
	loteMax         = 500 // máquinas por lote: o pedido assina e cifra um job por máquina
	loteDefaultSize = 10
	lotePreviewRows = 50
	loteListRows    = 200
	// loteMaxFailures: com tantas falhas em loteFailureWindow, a máquina sai dos lotes. Senha
	// errada repetida trava a BIOS até reiniciar; a terceira tentativa é de uma pessoa.
	loteMaxFailures   = 2
	loteFailureWindow = 24 * time.Hour
)

var loteSizes = []int{1, 10, 50, 200, loteMax}

// loteAges: a idade mínima, em dias, da senha da guarda que um lote troca (0: qualquer uma).
var loteAges = []int{0, 90, 180, 365}

// lotePlan: uma máquina, classificada.
type lotePlan struct {
	row       store.BIOSFleetRow
	building  string // o prédio do patrimônio (pelo tombo no nome); vazio: não identificado
	facts     biosFacts
	Situation string
	Detail    string              // o motivo, nas situações que não entram em lote
	pending   *store.BIOSPassword // a pendente sem job, que a gravação usa (nil: sorteia)
	Failed    bool                // a última tentativa falhou
	Failures  int                 // falhas na janela
	active    *store.BIOSPassword // a senha da guarda que vale na BIOS (só em loteGuard)
	NeedTyped bool                // padrao: o fabricante não tem senha padrão cadastrada
}

// classifyBIOS decide a situação de uma máquina. fleetVendors: os fabricantes com senha padrão
// cadastrada e legível com a chave de guarda atual.
func classifyBIOS(row store.BIOSFleetRow, escrowID string, fleetVendors map[string]bool, now time.Time) lotePlan {
	p := lotePlan{row: row}
	if row.Interface != "" || row.AdminPassword != nil || row.SureAdmin != nil {
		p.facts.Firmware = &protocol.Firmware{Interface: row.Interface, AdminPassword: row.AdminPassword, SureAdmin: row.SureAdmin}
	}
	if pub, err := machinebox.ParsePublic(row.BoxKey); err == nil {
		p.facts.BoxKey, p.facts.BoxKeyID = pub, machinebox.KeyID(pub)
	}
	p.facts.CopyOK, p.facts.Legacy = row.CopyOK, row.Legacy
	p.facts.Outside, p.facts.Virtual = biosOutside(row.Manufacturer, row.Model, row.Exempt)

	var active, pending *store.BIOSPassword
	uncertain, lastSeen := false, false
	for i := range row.Passwords {
		b := &row.Passwords[i]
		switch b.State {
		case store.BIOSUncertain:
			uncertain = true
		case store.BIOSActive:
			active = b
		case store.BIOSPending:
			pending = b
		case store.BIOSFailed:
			if now.Sub(b.UpdatedAt) < loteFailureWindow {
				p.Failures++
			}
		}
		// A última tentativa: a linha mais nova que não é a pendente à espera.
		if !lastSeen && b.State != store.BIOSPending {
			// "A anterior vale", dito por quem conferiu na BIOS, também a deixa como falhou: aí a guarda está certa.
			lastSeen, p.Failed = true, b.State == store.BIOSFailed && !strings.HasPrefix(b.Result, biosCheckedBy)
		}
	}
	set := func(sit, detail string) lotePlan {
		p.Situation, p.Detail = sit, detail
		return p
	}
	switch {
	case p.facts.Outside != "":
		p.Failed = false
		return set(loteExempt, p.facts.Outside)
	case uncertain:
		return set(loteUncertain, "há uma senha incerta: confira na BIOS qual vale")
	case pending != nil && pending.JobID != 0:
		return set(loteRunning, fmt.Sprintf("job %d", pending.JobID))
	case active != nil && row.AdminPassword != nil && !*row.AdminPassword:
		// A BIOS está sem senha: a da guarda não abre mais nada. Segue como as sem senha, abaixo.
	case active != nil && active.EscrowKeyID == escrowID:
		p.active = active
		return set(loteGuard, fmt.Sprintf("guarda #%d", active.ID))
	case active != nil:
		return set(lotePerson, "a senha ativa foi fechada com outra chave de guarda ("+active.EscrowKeyID+")")
	}
	if b := p.facts.blocker(); b != "" {
		return set(loteBlocked, b)
	}
	if pending != nil {
		if pending.EscrowKeyID != escrowID {
			return set(lotePerson, "a senha pendente foi fechada com outra chave de guarda ("+pending.EscrowKeyID+")")
		}
		p.pending = pending
	}
	switch {
	case active != nil:
		return set(loteLost, fmt.Sprintf("a da guarda #%d não está mais na BIOS", active.ID))
	case !*p.facts.Firmware.AdminPassword:
		return set(loteDefine, "")
	case p.facts.legacyOK() && p.Failed:
		// A do marcador já foi recusada: tentar de novo é repetir a mesma senha errada.
		return set(lotePerson, "a BIOS recusou a senha do marcador do .bat: confira a senha em uso (o histórico do .bat pode ter a certa)")
	case p.facts.legacyOK():
		return set(loteMarker, "")
	}
	p.NeedTyped = !fleetVendors[row.Interface]
	return set(loteDefault, "")
}

// out: o patchd não grava nele.
func (p lotePlan) out() bool { return p.Situation == loteBlocked || p.Situation == loteExempt }

// lot é a situação para a troca da senha: a de Situation, menos quem já está com a da guarda e teve a senha revelada, que ganha outra. Se a última troca falhou, a BIOS
// recusou a senha que a guarda tem: repetir em lote é errar de novo, e fica para uma pessoa.
func (p lotePlan) lot() string {
	if p.swappable() && p.active.Reveals > 0 {
		return loteSeen
	}
	return p.Situation
}

// swappable: a senha da guarda vale, a última troca não falhou, e a BIOS aceita outra.
func (p lotePlan) swappable() bool {
	return p.Situation == loteGuard && p.active != nil && !p.Failed && p.facts.blocker() == "" && *p.facts.Firmware.AdminPassword
}

// loteFilter: o que o admin escolheu.
type loteFilter struct {
	Sits     []string // as situações (loteSelectable)
	Failed   bool     // incluir as que falharam na última tentativa
	Building string   // vazio: todos os prédios
	Limit    int
	Age      int // das que já estão com a da guarda, só as gravadas há pelo menos tantos dias
}

func parseLoteFilter(q url.Values) loteFilter {
	f := loteFilter{Failed: q.Get("falhas") == "1", Limit: loteDefaultSize}
	for _, s := range q["sit"] {
		if slices.Contains(loteSelectable, s) && !slices.Contains(f.Sits, s) {
			f.Sits = append(f.Sits, s)
		}
	}
	slices.Sort(f.Sits)
	f.Building = loteBuilding(q)
	if n, err := strconv.Atoi(q.Get("limite")); err == nil && slices.Contains(loteSizes, n) {
		f.Limit = n
	}
	if n, err := strconv.Atoi(q.Get("idade")); err == nil && slices.Contains(loteAges, n) {
		f.Age = n
	}
	return f
}

// loteBuilding: o prédio do filtro (o nome exato do patrimônio; vazio: todos).
func loteBuilding(q url.Values) string {
	if b := q.Get("predio"); len(b) <= 200 && utf8.ValidString(b) {
		return b
	}
	return ""
}

// loteBuildingOptions: "todos os prédios" e os prédios das máquinas, em ordem.
func loteBuildingOptions(set map[string]bool, selected string) []loteOption {
	out := []loteOption{{Value: "", Label: "todos os prédios", Selected: selected == ""}}
	for _, b := range slices.SortedFunc(maps.Keys(set), func(x, y string) int { return strings.Compare(texto.PlaceName(x), texto.PlaceName(y)) }) {
		out = append(out, loteOption{Value: b, Label: texto.PlaceName(b), Selected: selected == b})
	}
	return out
}

func loteBuildingText(b string) string {
	if b == "" {
		return "todos os prédios"
	}
	return "prédio " + texto.PlaceName(b)
}

func (f loteFilter) values() url.Values {
	v := url.Values{"sit": f.Sits, "limite": {strconv.Itoa(f.Limit)}}
	if f.Failed {
		v.Set("falhas", "1")
	}
	if f.Building != "" {
		v.Set("predio", f.Building)
	}
	if f.Age > 0 {
		v.Set("idade", strconv.Itoa(f.Age))
	}
	return v
}

// pick escolhe as máquinas do lote, na ordem do nome, até o limite. Uma máquina cuja última
// tentativa falhou só entra a pedido, abaixo do teto de falhas; as sem senha tentam de novo
// como estão, e as com senha exigem a senha digitada (outra padrão), conferida em runBIOSLote.
func (f loteFilter) pick(plans []lotePlan, now time.Time) []lotePlan {
	var out []lotePlan
	for _, p := range plans {
		switch {
		case !slices.Contains(f.Sits, p.lot()), f.Building != "" && p.building != f.Building:
			continue
		case p.lot() == loteGuard && (!p.swappable() || now.Sub(p.active.UpdatedAt) < time.Duration(f.Age)*24*time.Hour):
			continue
		case p.Failed && (!f.Failed || p.Failures >= loteMaxFailures):
			continue
		}
		if len(out) == f.Limit {
			break
		}
		out = append(out, p)
	}
	return out
}

// loteDigest: a impressão da lista conferida (as máquinas e a situação de cada uma).
func loteDigest(plans []lotePlan) string {
	h := sha256.New()
	for _, p := range plans {
		h.Write([]byte(p.row.MachineID + "\x00" + p.lot() + "\n"))
	}
	return hex.EncodeToString(h.Sum(nil)[:16])
}

// biosFleetPlans lê a frota e classifica cada máquina. Antes, fecha as gravações terminadas
// (um job expirado devolve a senha a pendente).
func (a *api) biosFleetPlans(ctx context.Context) ([]lotePlan, map[string]bool, error) {
	rows, err := a.store.BIOSFleet(ctx)
	if err != nil {
		return nil, nil, err
	}
	settled := false
	for _, r := range rows {
		for _, b := range r.Passwords {
			if b.State == store.BIOSPending && b.JobID != 0 {
				if err := a.settleBIOS(ctx, r.MachineID); err != nil {
					return nil, nil, err
				}
				settled = true
				break
			}
		}
	}
	if settled {
		if rows, err = a.store.BIOSFleet(ctx); err != nil {
			return nil, nil, err
		}
	}
	vendors := map[string]bool{}
	fleet, err := a.store.BIOSFleetPasswords(ctx)
	if err != nil {
		return nil, nil, err
	}
	escrowID := "" // guarda desligada: nenhuma senha guardada serve
	if a.escrow != nil {
		escrowID = a.escrow.id
	}
	for _, b := range fleet {
		vendors[b.Vendor] = b.EscrowKeyID == escrowID
	}
	assets, err := a.assetMap(ctx)
	if err != nil {
		return nil, nil, err
	}
	plans := make([]lotePlan, len(rows))
	for i, r := range rows {
		plans[i] = classifyBIOS(r, escrowID, vendors, a.now())
		if loc, ok := patrimonio.Match(r.Hostname, assets); ok {
			plans[i].building = loc.Building
		}
	}
	return plans, vendors, nil
}

type loteCount struct {
	Key, Name, Does string
	N               int
	Selectable      bool
	Checked         bool
	Href            string
}

type loteRow struct {
	ID, Name, Vendor, Building string
	Situation, Detail          string
	Current                    string // a senha atual que o lote usa
	Level                      string
}

type loteOption struct {
	Value, Label string
	Selected     bool
}

type loteView struct {
	pageBase
	On, NoJobs  bool
	KeyID       string
	Total       int
	Counts      []loteCount
	FailedCount int // máquinas cuja última tentativa falhou (em qualquer situação de lote)
	Failed      bool
	Buildings   []loteOption
	Sizes       []loteOption
	Ages        []loteOption
	// A prévia do lote escolhido.
	Chosen     bool
	Preview    []loteRow
	More       int
	Selected   int
	Digest     string
	Hidden     []loteHidden
	AskCurrent bool   // o lote tem máquinas com senha e sem marcador: o campo da senha digitada
	NeedTyped  int    // quantas só entram com a senha digitada
	Defaults   string // os fabricantes com senha padrão cadastrada
	MaxCurrent int
	MinReason  int
	MaxReason  int
	// A lista de uma situação (?ver=).
	Listing     string
	ListRows    []loteRow
	ListMore    int
	MaxFailures int
}

type loteHidden struct{ Name, Value string }

func (a *api) loteRow(p lotePlan, typed bool) loteRow {
	r := loteRow{ID: p.row.MachineID, Name: cmp.Or(p.row.Hostname, p.row.MachineID), Vendor: dash(vendorLabel(p.row.Interface)),
		Building: dash(texto.PlaceName(p.building)), Situation: loteLabel[p.lot()].name, Detail: p.Detail}
	switch p.lot() {
	case loteSeen:
		r.Current = "a da guarda"
		if at := p.active.LastRevealedAt; at != nil {
			r.Detail = "revelada em " + a.stamp(*at) + " por " + p.active.LastRevealedBy
		}
	case loteGuard:
		r.Current = "a da guarda"
		if p.active != nil {
			r.Detail = strings.TrimSpace(r.Detail + ", desde " + a.stamp(p.active.UpdatedAt))
		}
	case loteDefine, loteLost:
		r.Current = "nenhuma (a BIOS está sem senha)"
	case loteMarker:
		r.Current = "a do Registro, lida pelo agente"
	case loteDefault:
		switch {
		case typed:
			r.Current = "a digitada neste lote"
		case p.NeedTyped || p.Failed:
			r.Current, r.Level = "só com a senha digitada abaixo", "atencao"
		default:
			r.Current = "a padrão da " + vendorLabel(p.row.Interface)
		}
	}
	if p.Failed {
		r.Detail = strings.TrimSpace(r.Detail + " a última tentativa falhou")
	}
	return r
}

const loteBase = "/painel/bios/lote"

// biosLotePage mostra a contagem da frota, o formulário do lote e, com um lote escolhido, a
// prévia a conferir.
func (a *api) biosLotePage(w http.ResponseWriter, r *http.Request, s panel.Session) {
	v := loteView{pageBase: a.baseFor(r.Context(), s, "Senha da BIOS em lote", "bios"), On: a.escrow != nil, NoJobs: a.jobKey == nil,
		MaxCurrent: maxCurrentPassword, MinReason: minRevealReason, MaxReason: maxRevealReason, MaxFailures: loteMaxFailures}
	q := r.URL.Query()
	loteFlash(q, &v)
	if !v.On {
		a.render(w, r, http.StatusOK, "bios-lote", v)
		return
	}
	v.KeyID = a.escrow.id
	plans, vendors, err := a.biosFleetPlans(r.Context())
	if err != nil {
		a.internalError(w, r, "ler a frota para a senha da BIOS em lote", err)
		return
	}
	f := parseLoteFilter(q)
	v.Total, v.Failed = len(plans), f.Failed
	count, buildings := map[string]int{}, map[string]bool{}
	for _, p := range plans {
		count[p.lot()]++
		if p.building != "" {
			buildings[p.building] = true
		}
		if p.Failed && slices.Contains(loteSelectable, p.Situation) {
			v.FailedCount++
		}
	}
	for _, k := range []string{loteDefine, loteLost, loteMarker, loteDefault, loteSeen, loteGuard, loteRunning, loteUncertain, lotePerson, loteBlocked, loteExempt} {
		l := loteLabel[k]
		v.Counts = append(v.Counts, loteCount{Key: k, Name: l.name, Does: l.does, N: count[k], Selectable: slices.Contains(loteSelectable, k),
			Checked: slices.Contains(f.Sits, k), Href: loteBase + "?ver=" + k})
	}
	v.Buildings = loteBuildingOptions(buildings, f.Building)
	for _, n := range loteSizes {
		label := strconv.Itoa(n) + " máquinas"
		if n == 1 {
			label = "1 máquina (o piloto)"
		}
		v.Sizes = append(v.Sizes, loteOption{Value: strconv.Itoa(n), Label: label, Selected: f.Limit == n})
	}
	for _, n := range loteAges {
		label := "de qualquer idade"
		if n > 0 {
			label = fmt.Sprintf("com %d dias ou mais", n)
		}
		v.Ages = append(v.Ages, loteOption{Value: strconv.Itoa(n), Label: label, Selected: f.Age == n})
	}
	var withDefault []string
	for _, vd := range jobs.BIOSVendors {
		if vendors[vd] {
			withDefault = append(withDefault, vendorLabel(vd))
		}
	}
	v.Defaults = strings.Join(withDefault, ", ")

	if ver := q.Get("ver"); loteLabel[ver].name != "" {
		v.Listing = loteLabel[ver].name
		for _, p := range plans {
			if p.lot() != ver {
				continue
			}
			if len(v.ListRows) == loteListRows {
				v.ListMore++
				continue
			}
			v.ListRows = append(v.ListRows, a.loteRow(p, false))
		}
	}
	if len(f.Sits) > 0 {
		chosen := f.pick(plans, a.now())
		v.Chosen, v.Selected, v.Digest = true, len(chosen), loteDigest(chosen)
		for k, vals := range f.values() {
			for _, val := range vals {
				v.Hidden = append(v.Hidden, loteHidden{k, val})
			}
		}
		slices.SortFunc(v.Hidden, func(x, y loteHidden) int { return strings.Compare(x.Name+x.Value, y.Name+y.Value) })
		for i, p := range chosen {
			if p.Situation == loteDefault {
				v.AskCurrent = true
				if p.NeedTyped || p.Failed {
					v.NeedTyped++
				}
			}
			if i < lotePreviewRows {
				v.Preview = append(v.Preview, a.loteRow(p, false))
			}
		}
		v.More = max(0, len(chosen)-lotePreviewRows)
	}
	a.render(w, r, http.StatusOK, "bios-lote", v)
}

// biosLoteAction confere o lote e cria, para cada máquina, a senha da guarda e o job de
// gravação. A trilha do lote é gravada antes: sem ela, nada sai.
func (a *api) biosLoteAction(w http.ResponseWriter, r *http.Request, s panel.Session) {
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "formulário inválido", http.StatusBadRequest)
		return
	}
	f := parseLoteFilter(r.PostForm)
	back := func(kv ...string) {
		q := f.values()
		for i := 0; i+1 < len(kv); i += 2 {
			q.Set(kv[i], kv[i+1])
		}
		http.Redirect(w, r, loteBase+"?"+q.Encode(), http.StatusSeeOther)
	}
	switch {
	case a.escrow == nil:
		back("erro", "sem-chave")
		return
	case a.jobKey == nil:
		back("erro", "sem-jobs")
		return
	case len(f.Sits) == 0:
		back("erro", "vazio")
		return
	}
	reason := strings.Join(strings.Fields(r.PostFormValue("motivo")), " ")
	if n := len([]rune(reason)); n < minRevealReason || n > maxRevealReason || weakReason(reason, 1) {
		back("erro", "motivo")
		return
	}
	typed := r.PostFormValue("senha_atual")
	if len(typed) > maxCurrentPassword || strings.ContainsFunc(typed, func(c rune) bool { return c < 0x20 || c == 0x7f }) {
		back("erro", "senha")
		return
	}
	ctx := r.Context()
	plans, _, err := a.biosFleetPlans(ctx)
	if err != nil {
		a.internalError(w, r, "ler a frota para a senha da BIOS em lote", err)
		return
	}
	chosen := f.pick(plans, a.now())
	switch {
	case len(chosen) == 0:
		back("erro", "vazio")
		return
	case loteDigest(chosen) != r.PostFormValue("lista"):
		back("erro", "mudou") // a frota mudou entre a conferência e o pedido: conferir de novo
		return
	}
	// As senhas padrão cadastradas, abertas uma vez por fabricante.
	defaults := map[string]string{}
	defer func() { clear(defaults) }()
	per := map[string]int{}
	for _, p := range chosen {
		per[p.lot()]++
		if p.Situation != loteDefault {
			continue
		}
		vendor := p.row.Interface
		switch {
		case typed != "" && biospw.CheckFleet(vendor, typed) != nil:
			back("erro", "senha")
			return
		case typed != "":
			continue
		case p.NeedTyped || p.Failed:
			back("erro", "falta-senha")
			return
		}
		if _, ok := defaults[vendor]; !ok {
			pw, b, err := a.fleetPassword(ctx, vendor)
			if err != nil || b == nil {
				a.logger.Error("senha padrão da BIOS no lote", "fabricante", vendor, "error", err, "request_id", RequestID(ctx))
				back("erro", "envelope")
				return
			}
			defaults[vendor] = pw
		}
	}

	digest := loteDigest(chosen)
	var parts []string
	for _, k := range loteSelectable {
		if per[k] > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", per[k], map[string]string{loteDefine: "sem senha", loteMarker: "com a senha do .bat no Registro",
				loteDefault: "com senha padrão", loteSeen: "com a da guarda já vista", loteGuard: "com a da guarda", loteLost: "que perderam a da guarda"}[k]))
		}
	}
	origin := ""
	if per[loteGuard] > 0 && f.Age > 0 {
		origin = fmt.Sprintf(" há %d dias ou mais", f.Age)
	}
	if per[loteDefault] > 0 {
		current := "; senha atual das com padrão: a cadastrada do fabricante"
		if typed != "" {
			current = "; senha atual das com padrão: digitada pelo admin"
		}
		origin += current
	}
	group := loteBuildingText(f.Building)
	ev := store.AuditEvent{At: a.now(), Username: s.Username, Source: s.Source, Action: "bios.senha.lote", Target: "parque",
		Detail: texto.Clip(fmt.Sprintf("%d máquina(s): %s%s · %s · conferência %s · motivo: %s", len(chosen), strings.Join(parts, ", "), origin, group,
			digest, reason), 1000),
		Remote: remoteIP(r), RequestID: RequestID(ctx)}
	actx, cancel := context.WithTimeout(context.WithoutCancel(ctx), auditTimeout)
	err = a.store.RecordAudit(actx, ev)
	cancel()
	if err != nil {
		a.logger.Error("senha da BIOS em lote não enviada: a auditoria não gravou", "error", err, "request_id", ev.RequestID)
		back("erro", "auditoria")
		return
	}
	a.logger.Warn("senha da BIOS em lote pedida", "maquinas", len(chosen), "conferencia", digest, "username", s.Username, "request_id", ev.RequestID)

	done, skipped := 0, 0
	for _, p := range chosen {
		id := p.row.MachineID
		skip := func(why string, err error) {
			skipped++
			a.logger.Warn("senha da BIOS em lote: máquina pulada", "machine_id", id, "motivo", why, "error", err, "request_id", ev.RequestID)
		}
		target := p.pending
		if target == nil {
			b, created, err := a.prepareBIOS(ctx, id, s.Username)
			if err != nil {
				skip("a senha não pôde ser guardada", err)
				continue
			}
			if created {
				a.audit(r, s, "bios.senha.preparar", id, fmt.Sprintf("guarda #%d, chave %s · lote %s", b.ID, a.escrow.id, digest))
			}
			if b.JobID != 0 || b.EscrowKeyID != a.escrow.id {
				skip("outra gravação chegou antes", nil)
				continue
			}
			target = &b
		}
		var cur biosCurrent
		source := "definição (a BIOS estava sem senha)"
		switch p.lot() {
		case loteSeen, loteGuard:
			pw, err := biospw.Open(a.escrow.priv, id, p.active.Escrow)
			if err != nil {
				skip("a senha em uso não abriu com a chave de guarda", err)
				continue
			}
			cur.pw, source = []byte(pw), fmt.Sprintf("troca (senha atual: guarda #%d)", p.active.ID)
			if p.active.Reveals > 0 {
				source = fmt.Sprintf("troca (senha atual: guarda #%d, já vista por alguém)", p.active.ID)
			}
		case loteMarker:
			cur.from, source = jobs.BIOSCurrentMarker, "troca (senha atual: a que o .bat deixou no Registro da máquina, lida pelo agente)"
		case loteDefault:
			if typed != "" {
				cur.pw, source = []byte(typed), "troca (senha atual informada pelo admin no lote)"
			} else {
				cur.pw, source = []byte(defaults[p.row.Interface]), "troca (senha atual: a padrão da "+vendorLabel(p.row.Interface)+")"
			}
		}
		jobID, ok, err := a.issueBIOSWrite(ctx, id, *target, p.facts, cur, s.Username)
		if err != nil || !ok {
			skip("o job não foi criado", err)
			continue
		}
		done++
		a.audit(r, s, "bios.senha.gravar", id, fmt.Sprintf("guarda #%d, job %d, %s · lote %s", target.ID, jobID, source, digest))
	}
	http.Redirect(w, r, loteBase+"?feitas="+strconv.Itoa(done)+"&puladas="+strconv.Itoa(skipped), http.StatusSeeOther)
}

// loteFlash: os avisos da tela.
func loteFlash(q url.Values, v *loteView) {
	if n, err := strconv.Atoi(q.Get("feitas")); err == nil && q.Has("feitas") {
		sk, _ := strconv.Atoi(q.Get("puladas"))
		v.Flash = fmt.Sprintf("Gravação pedida para %d máquina(s). Cada uma grava no próximo check-in e responde no cartão Senha, na aba BIOS; a contagem abaixo acompanha.", n)
		if sk > 0 {
			v.Flash += fmt.Sprintf(" %d ficaram de fora (mudaram de situação entre a conferência e o pedido; o motivo está no log do servidor).", sk)
		}
	}
	v.Error = map[string]string{
		"sem-chave":   "Guarda desligada: o servidor está sem a chave de guarda.",
		"sem-jobs":    "O servidor está sem a chave de jobs (PATCHD_JOB_SIGNING_KEY_FILE): a gravação vai como job assinado.",
		"vazio":       "Nenhuma máquina neste lote: marque ao menos uma situação com máquinas.",
		"motivo":      fmt.Sprintf("Informe o motivo (de %d a %d caracteres): o chamado ou a ordem de serviço.", minRevealReason, maxRevealReason),
		"senha":       fmt.Sprintf("A senha digitada não serve para as máquinas deste lote (até %d caracteres; na Lenovo, sem acento, espaço, vírgula ou ponto e vírgula).", maxCurrentPassword),
		"falta-senha": "Há máquinas neste lote que só entram com a senha atual digitada: o fabricante não tem senha padrão cadastrada, ou a última tentativa falhou. Digite a senha, ou tire essas máquinas do lote.",
		"envelope":    "A senha padrão cadastrada não abriu com a chave de guarda: cadastre de novo em Configuração › BIOS.",
		"mudou":       "A lista mudou desde a conferência (alguma máquina mudou de situação). Confira de novo e repita o pedido.",
		"auditoria":   "A trilha de auditoria não gravou: nada foi enviado.",
	}[q.Get("erro")]
}
