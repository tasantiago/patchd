package api

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"html/template"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/tasantiago/patchd/internal/alerts"
	"github.com/tasantiago/patchd/internal/helpdesk"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/posture"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/provision"
	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/telegram"
	"github.com/tasantiago/patchd/internal/texto"
)

// A aba Linha do tempo da máquina (docs/linha-do-tempo.md): "o que mudou antes de o problema
// começar", num lugar só: programas que entraram e saíram, tarefas, reinícios, segurança,
// alertas, pedidos de ajuda e o que a equipe anotou. Nada novo é guardado: ela junta o que o
// servidor já tem. As anotações (o que o próximo a atender precisa saber) se escrevem aqui, e a
// fixada aparece no topo da página da máquina, em todas as abas.

const (
	timelineDays    = 90
	timelineReports = 15      // buscas lidas
	timelineBytes   = 8 << 20 // inventários lidos: no Windows, os 51 que o banco devolve; no Linux, uns 15
	timelineJobs    = 100
	timelinePerPage = 60
	timelineNames   = 8 // programas por linha
)

// Os tipos, para o filtro.
var timelineKinds = []struct{ ID, Label, Icon string }{
	{"programas", "Programas", "📦"}, {"tarefas", "Tarefas", "⚙️"}, {"reinicios", "Reinícios", "🔄"}, {"seguranca", "Segurança", "🛡"},
	{"desempenho", "Desempenho", "📈"}, {"ajuda", "Pedidos de ajuda", "🙋"}, {"notas", "Anotações", "📝"}, {"formatacoes", "Formatações", "💽"}, {"bios", "BIOS", "🔧"}, {"agente", "O agente", "🩺"},
}

type timelineItem struct {
	At    time.Time
	Kind  string
	Title string
	Text  string
	By    string
	Href  string
	Level string // ok, atencao, erro ou vazio
	Job   string // o tipo da tarefa
}

// reportDiff: o que mudou de um inventário para o seguinte.
type reportDiff struct {
	Added, Removed, Changed []string
	names                   map[string]string // a linha ("Editor (1 → 2)") → o programa, como no programSet
	Parts                   *reportDiff       // no Linux, os pacotes que não são programas do menu
}

func (d *reportDiff) empty() bool { return d == nil || len(d.Added)+len(d.Removed)+len(d.Changed) == 0 }

type timelineReport struct {
	OS struct {
		Family  string `json:"family"`
		Name    string `json:"name"`
		Version string `json:"version"`
		Build   string `json:"build"`
	} `json:"os"`
	Software []struct {
		Name    string `json:"name"`
		Title   string `json:"title"` // no Linux, o nome do menu
		Version string `json:"version"`
		Update  bool   `json:"is_update"`
		System  bool   `json:"system_component"`
		User    string `json:"user"`         // de quem é a instalação; vazio: do computador
		Date    string `json:"install_date"` // AAAA-MM-DD, quando o instalador diz
		Source  string `json:"source"`
	} `json:"software"`
	Errors []string `json:"errors"`
}

// softwareErrors: o que falhou na leitura dos programas.
func (r timelineReport) softwareErrors() string {
	return strings.Join(slices.DeleteFunc(slices.Clone(r.Errors), func(e string) bool { return !strings.HasPrefix(e, "software: ") }), "\n")
}

// programSet: programa → versões → a data da instalação. O programa é o nome sem a versão; no Linux, o do pacote, inteiro, ou a origem na
// loja ("snap:firefox"), que o pacote de mesmo nome não confunde.
type programSet map[string]map[string]string

func (r timelineReport) linux() bool { return r.OS.Family == "linux" }

// storeOf: a loja de onde veio um programa do programSet do Linux, e o nome dele lá.
func storeOf(program string) (store, id string) { return protocol.Software{Source: program}.Store() }

// menu soma os programas do Linux que as pessoas conhecem, com o nome que têm no menu. Os outros pacotes são peças do sistema.
func (r timelineReport) menu(names map[string]string) (titled bool) {
	for _, s := range r.Software {
		store, _ := storeOf(s.Source)
		if titled = titled || s.Title != "" || store != ""; s.Title == "" && (store == "" || s.System) {
			continue
		}
		key := s.Name
		if store != "" {
			key = s.Source
		}
		if names[key] == "" {
			names[key] = cmp.Or(s.Title, s.Name)
		}
	}
	return titled
}

// packages: sem os das lojas, que o agente anterior não lia.
func (p programSet) packages() programSet {
	out := programSet{}
	for n, v := range p {
		if store, _ := storeOf(n); store == "" {
			out[n] = v
		}
	}
	return out
}

// byOwner separa os programas do computador ("") dos de cada conta: os da conta só aparecem no inventário com a
// sessão dela aberta.
func (r timelineReport) byOwner() map[string]programSet {
	out := map[string]programSet{"": {}}
	for _, s := range r.Software {
		if s.Name == "" || s.Update || s.Source == protocol.SourceMacReceipt { // cada atualização do macOS e de um programa deixa vários recibos
			continue
		}
		if out[s.User] == nil {
			out[s.User] = programSet{}
		}
		n := programName(s.Name)
		if r.linux() {
			if n = s.Name; strings.HasPrefix(s.Source, protocol.SourceSnap) || strings.HasPrefix(s.Source, protocol.SourceFlatpak) {
				n = s.Source
			}
		}
		if out[s.User][n] == nil {
			out[s.User][n] = map[string]string{}
		}
		out[s.User][n][cmp.Or(s.Version, "sem versão")] = s.Date
	}
	return out
}

func (d *reportDiff) add(l *[]string, name, line string) {
	if d.names == nil {
		d.names = map[string]string{}
	}
	*l, d.names[line] = append(*l, line), name
}

// place diz onde a mudança de um programa entra, e com que nome. menu: os nomes do Linux; nil: outro sistema.
func (d *reportDiff) place(program string, menu map[string]string) (*reportDiff, string) {
	if menu == nil {
		return d, program
	}
	if t := menu[program]; t != "" {
		return d, t
	}
	if d.Parts == nil {
		d.Parts = &reportDiff{}
	}
	if store, id := storeOf(program); store != "" {
		return d.Parts, id + " (" + store + ")"
	}
	return d.Parts, program
}

// addNew: o programa com as versões que not não tem.
func (d *reportDiff) addNew(program string, v, not, menu map[string]string) {
	to, name := d.place(program, menu)
	to.add(&to.Added, program, strings.TrimSpace(name+" "+strings.TrimSuffix(versionsNotIn(v, not), "sem versão")))
}

func versionsNotIn(m, not map[string]string) string {
	var l []string
	for v := range m {
		if _, ok := not[v]; !ok {
			l = append(l, v)
		}
	}
	slices.Sort(l)
	return strings.Join(l, ", ")
}

// compare soma o que mudou de um conjunto para o outro, pelo nome sem a versão: a versão nova é mudança, não uma
// saída e uma entrada.
func (d *reportDiff) compare(old, now programSet, menu map[string]string) {
	for n, v := range now {
		was, had := old[n]
		from, to := versionsNotIn(was, v), versionsNotIn(v, was)
		switch {
		case !had:
			d.addNew(n, v, nil, menu)
			continue
		case from == "" && to == "":
			continue
		}
		l, name := d.place(n, menu)
		switch {
		case from != "" && to != "":
			l.add(&l.Changed, n, fmt.Sprintf("%s (%s → %s)", name, from, to))
		case to != "": // mais uma versão do mesmo programa
			l.add(&l.Added, n, name+" "+to)
		default:
			l.add(&l.Removed, n, name+" "+from)
		}
	}
	for n := range old {
		if _, still := now[n]; !still {
			l, name := d.place(n, menu)
			l.add(&l.Removed, n, name)
		}
	}
}

// tidy põe em ordem, sem repetir (o mesmo programa, do computador e de uma conta).
func (d *reportDiff) tidy() {
	for _, l := range []*[]string{&d.Added, &d.Removed, &d.Changed} {
		slices.SortFunc(*l, func(x, y string) int {
			return cmp.Or(cmp.Compare(strings.ToLower(x), strings.ToLower(y)), cmp.Compare(x, y))
		})
		*l = slices.Compact(*l)
	}
	if d.Parts != nil {
		d.Parts.tidy()
	}
}

// partsFirst: os pacotes do Linux que costumam explicar um problema novo: o kernel, o vídeo, a rede, o som, a área de trabalho, o login e a
// impressão. A ordem é a de quem olha primeiro.
var partsFirst = []*regexp.Regexp{
	regexp.MustCompile(`^(linux-image-(unsigned-)?\d|kernel(-core|-uek|-uek-core|-rt-core)? |linux-firmware |akmod-|.*-dkms )`),
	regexp.MustCompile(`^(nvidia-driver|nvidia-kernel|libnvidia-gl|mesa-dri-drivers|mesa-vulkan-drivers|libgl1-mesa-dri|xserver-xorg-(core|video)|xorg-x11-(server|drv)|libgl1-amber)`),
	regexp.MustCompile(`^(gnome-shell|mutter|libmutter|plasma-workspace|kwin|cinnamon|xfwm4|xfce4-session|gdm3?|lightdm|sddm|systemd|dbus|polkitd?) `),
	regexp.MustCompile(`^(network-manager|NetworkManager|wpasupplicant|wpa_supplicant|openvpn|pipewire|wireplumber|pulseaudio|bluez|sssd|winbind|samba-winbind|adcli|krb5|cups|cups-daemon|hplip|sudo|openssl|libc6|glibc) `),
}

// partsText descreve os pacotes do sistema que mudaram de um inventário para o outro.
func (d *reportDiff) partsText() (title, text string) {
	var n, all []string
	for _, x := range []struct {
		l         []string
		one, many string
	}{{d.Changed, "atualizado", "atualizados"}, {d.Added, "instalado", "instalados"}, {d.Removed, "removido", "removidos"}} {
		switch len(x.l) {
		case 0:
			continue
		case 1:
			n = append(n, "1 "+x.one)
		default:
			n = append(n, fmt.Sprintf("%d %s", len(x.l), x.many))
		}
		for _, line := range x.l {
			if x.one != "atualizado" { // a mudança de versão já se explica
				line += " " + x.one
			}
			all = append(all, line)
		}
	}
	rank := func(line string) int {
		if i := slices.IndexFunc(partsFirst, func(re *regexp.Regexp) bool { return re.MatchString(line) }); i >= 0 {
			return i
		}
		return len(partsFirst)
	}
	slices.SortStableFunc(all, func(x, y string) int { return cmp.Compare(rank(x), rank(y)) })
	title = "Pacotes do sistema: " + n[0]
	if len(n) > 1 {
		title = "Pacotes do sistema: " + strings.Join(n[:len(n)-1], ", ") + " e " + n[len(n)-1]
	}
	return title, clipNames(all)
}

func osText(r timelineReport) string {
	return strings.Join(strings.Fields(r.OS.Name+" "+r.OS.Version+" "+r.OS.Build), " ")
}

func clipNames(l []string) string {
	s := strings.Join(l[:min(len(l), timelineNames)], "; ")
	if n := len(l) - timelineNames; n > 0 {
		s += fmt.Sprintf(" e mais %d", n)
	}
	return s
}

// softwareDiff é o que mudou entre dois inventários seguidos.
type softwareDiff struct {
	reportDiff
	At           time.Time // quando chegou o que mostra a mudança
	OSFrom, OSTo string    // vazios: o sistema é o mesmo
}

// softwareDiffs compara os inventários guardados, do mais novo ao mais velho. mine diz de quem são os programas que
// entram ("": do computador; nil: de todos). from é o mais velho que entrou na conta: antes dele, nada se sabe (zero:
// nenhum inventário).
func (a *api) softwareDiffs(ctx context.Context, id string, since time.Time, mine func(owner string) bool) (out []softwareDiff, from time.Time, err error) {
	recs, err := a.store.MachineReportHistory(ctx, id, "inventario", 0)
	if err != nil {
		return nil, from, err
	}
	type seen struct {
		at       int // o inventário mais velho em que ele já estava assim
		programs programSet
	}
	all, last := make([]softwareDiff, len(recs)), map[string]seen{}
	var menu map[string]string // no Linux
	var newestErrors, newerOS string
	newerAt, read := 0, 0
	for i, rec := range recs {
		raw, err := a.store.MachineReportByID(ctx, id, "inventario", rec.ID)
		if err != nil {
			return nil, from, err
		}
		var r timelineReport
		if err := json.Unmarshal(raw, &r); err != nil {
			return nil, from, err
		}
		all[i].At, from = rec.At, rec.At
		if i == 0 {
			newestErrors = r.softwareErrors()
		}
		// A leitura que falhou no meio não conta: o que faltou nela não saiu do computador. A que falha sempre
		// do mesmo jeito falta igual em todas.
		if e := r.softwareErrors(); r.Software != nil && (e == "" || e == newestErrors) {
			stores := true
			if r.linux() {
				if menu == nil {
					menu = map[string]string{}
				}
				stores = r.menu(menu)
			}
			for owner, now := range r.byOwner() {
				if mine != nil && !mine(owner) {
					continue
				}
				if l, ok := last[owner]; ok {
					if !stores { // o agente anterior não lia as lojas: o que há nelas não entrou agora
						l.programs = l.programs.packages()
					}
					all[l.at].compare(now, l.programs, menu)
				}
				last[owner] = seen{i, now}
			}
		}
		if os := osText(r); os != "" {
			if newerOS != "" && os != newerOS {
				all[newerAt].OSFrom, all[newerAt].OSTo = os, newerOS
			}
			newerOS, newerAt = os, i
		}
		if read += len(raw); rec.At.Before(since) || read > timelineBytes {
			break
		}
	}
	for owner, l := range last {
		// A conta não aparece antes: ou não tinha programa, ou a sessão dela estava fechada. Vale a data que o
		// instalador gravou, se é daqueles dias.
		at := all[l.at].At
		if owner == "" || at.Before(since) {
			continue
		}
		for n, v := range l.programs {
			for _, date := range v {
				if day, err := time.Parse(time.DateOnly, date); err == nil && at.Sub(day) > -24*time.Hour && at.Sub(day) < 72*time.Hour {
					all[l.at].addNew(n, v, nil, menu)
					break
				}
			}
		}
	}
	for _, d := range all {
		if d.tidy(); !d.empty() || !d.Parts.empty() || d.OSFrom != "" {
			out = append(out, d)
		}
	}
	return out, from, nil
}

// timelineSoftware: os programas que mudaram, dos relatórios guardados (do mais novo ao mais velho).
func (a *api) timelineSoftware(ctx context.Context, id string, since time.Time) ([]timelineItem, error) {
	diffs, _, err := a.softwareDiffs(ctx, id, since, nil)
	if err != nil {
		return nil, err
	}
	var out []timelineItem
	for _, d := range diffs {
		for _, x := range []struct {
			one, many string
			l         []string
		}{{"Programa instalado", "Programas instalados", d.Added}, {"Programa atualizado", "Programas atualizados", d.Changed}, {"Programa removido", "Programas removidos", d.Removed}} {
			if n := len(x.l); n > 0 {
				t := x.one
				if n > 1 {
					t = fmt.Sprintf("%s (%d)", x.many, n)
				}
				out = append(out, timelineItem{At: d.At, Kind: "programas", Title: t, Text: clipNames(x.l), Href: machinePath(id) + "?aba=software"})
			}
		}
		if !d.Parts.empty() {
			title, text := d.Parts.partsText()
			out = append(out, timelineItem{At: d.At, Kind: "programas", Title: title, Text: text, Href: machinePath(id) + "?aba=software&todos=1"})
		}
		if d.OSFrom != "" {
			out = append(out, timelineItem{At: d.At, Kind: "programas", Title: "Sistema atualizado", Text: d.OSFrom + " → " + d.OSTo})
		}
	}
	return out, nil
}

// timelineBoots: quando a máquina iniciou, das buscas guardadas.
func (a *api) timelineBoots(ctx context.Context, id string, since time.Time) ([]timelineItem, error) {
	recs, err := a.store.MachineReportHistory(ctx, id, "buscas", 0)
	if err != nil {
		return nil, err
	}
	var out []timelineItem
	var last time.Time
	for _, rec := range recs[:min(len(recs), timelineReports)] {
		raw, err := a.store.MachineReportByID(ctx, id, "buscas", rec.ID)
		if err != nil {
			return nil, err
		}
		var r struct {
			Reboot *protocol.RebootStatus `json:"reboot"`
		}
		if err := json.Unmarshal(raw, &r); err != nil {
			return nil, err
		}
		// A hora do início é calculada pelo agente: varia uns segundos de uma leitura para a outra.
		if r.Reboot == nil || r.Reboot.LastBoot == nil || r.Reboot.LastBoot.Sub(last).Abs() < 2*time.Minute {
			continue
		}
		if rec.At.Before(since) {
			break
		}
		last = *r.Reboot.LastBoot
		out = append(out, timelineItem{At: last, Kind: "reinicios", Title: "O computador iniciou"})
	}
	return out, nil
}

// timeline junta tudo, do mais novo para o mais velho.
func (a *api) timeline(ctx context.Context, id string, support bool) ([]timelineItem, error) {
	return a.timelineSince(ctx, id, support, a.now().AddDate(0, 0, -timelineDays))
}

func (a *api) timelineSince(ctx context.Context, id string, support bool, since time.Time) ([]timelineItem, error) {
	out, err := a.timelineSoftware(ctx, id, since)
	if err != nil {
		return nil, err
	}
	boots, err := a.timelineBoots(ctx, id, since)
	if err != nil {
		return nil, err
	}
	out = append(out, boots...)
	js, err := a.store.Jobs(ctx, id, timelineJobs)
	if err != nil {
		return nil, err
	}
	for _, j := range js {
		it := timelineItem{At: j.CreatedAt, Kind: "tarefas", Job: j.Type, Title: typeLabel(j.Type) + ": " + stateLabel(j.State), By: j.CreatedBy, Href: machinePath(id) + "?aba=tarefas"}
		if j.FinishedAt != nil {
			it.At = *j.FinishedAt
		}
		if r := []rune(it.Title); len(r) > 0 {
			it.Title = string(unicode.ToUpper(r[0])) + string(r[1:])
		}
		switch j.State {
		case jobs.StateDone:
			it.Level = "ok"
		case jobs.StateFailed, jobs.StateRejected:
			it.Level = "erro"
		}
		if support { // o detalhe pode citar arquivos e contas; a resposta de uma pergunta não sai daqui nem para o admin: este texto vai colado no chamado
			it.Text = texto.Clip(strings.Join(strings.Fields(jobDetail(j.Type, j.Detail, false)), " "), 300)
		}
		out = append(out, it)
	}
	fw, err := a.timelineBIOS(ctx, id, since)
	if err != nil {
		return nil, err
	}
	out = append(out, fw...)
	stopped, err := a.timelineRecovery(ctx, id, since)
	if err != nil {
		return nil, err
	}
	out = append(out, stopped...)
	pe, err := a.store.PostureEvents(ctx, store.PostureEventFilter{MachineID: id, Since: since, Limit: 200})
	if err != nil {
		return nil, err
	}
	for _, e := range pe {
		label := e.Check
		if c, ok := posture.ByID(e.Check); ok {
			label = c.Label
		}
		it := timelineItem{At: e.At, Kind: "seguranca", Title: fmt.Sprintf("%s: de %s para %s", label, e.From.Label(), e.To.Label()), Text: e.Detail, Level: "ok", Href: machinePath(id) + "?aba=seguranca"}
		if e.Worse {
			it.Level = "erro"
		}
		out = append(out, it)
	}
	forb, err := a.store.SoftwareFindings(ctx, store.SoftwareFindingFilter{MachineID: id, Since: since})
	if err != nil {
		return nil, err
	}
	for _, f := range forb {
		if !f.Allowed {
			out = append(out, timelineItem{At: f.FirstSeen, Kind: "seguranca", Title: "Programa não autorizado apareceu", Text: strings.TrimSpace(f.Software.Name + " " + f.Software.Version), Level: "erro",
				Href: fmt.Sprintf("%s?regra=%d", softPolicyHref, f.RuleID)})
		}
	}
	miss, err := a.store.MissingCases(ctx, store.MissingFilter{MachineID: id})
	if err != nil {
		return nil, err
	}
	for _, m := range miss {
		href := fmt.Sprintf("%s/%d", missingHref, m.ID)
		out = append(out, timelineItem{At: m.OpenedAt, Kind: "seguranca", Title: "Marcado como " + strings.ToLower(missingLabel(m.Kind)), Text: m.Note, By: m.OpenedBy, Level: "erro", Href: href})
		if m.ClosedAt != nil {
			out = append(out, timelineItem{At: *m.ClosedAt, Kind: "seguranca", Title: "Caso encerrado: " + strings.ToLower(missingLabel(m.Kind)), Text: m.CloseNote, By: m.ClosedBy, Level: "ok", Href: href})
		}
	}
	orders, err := a.store.ProvisionOrders(ctx, store.ProvisionFilter{MachineID: id, Limit: 50})
	if err != nil {
		return nil, err
	}
	for _, o := range orders {
		if o.InstalledAt != nil {
			out = append(out, timelineItem{At: *o.InstalledAt, Kind: "formatacoes", Title: "Voltou formatado: " + o.ImageName, Text: provisionPlace(o), By: o.AuthorizedBy, Href: provisionPath(o.ID)})
			if o.Delivery != nil {
				out = append(out, timelineItem{At: o.Delivery.At, Kind: "formatacoes", Title: "Entregue a " + o.Delivery.To, Text: provisionPlace(o), By: o.Delivery.By, Level: "ok", Href: reportPath(o.ID)})
			}
		} else if o.AuthorizedAt != nil && o.ClosedAt == nil {
			out = append(out, timelineItem{At: *o.AuthorizedAt, Kind: "formatacoes", Title: "Formatação autorizada: " + o.ImageName, By: o.AuthorizedBy, Level: "atencao", Href: provisionPath(o.ID)})
		}
	}
	swapped, err := a.store.ProvisionOrders(ctx, store.ProvisionFilter{Replaces: id, Limit: 20})
	if err != nil {
		return nil, err
	}
	for _, o := range swapped {
		if o.Delivery != nil {
			out = append(out, timelineItem{At: o.Delivery.At, Kind: "formatacoes", Title: "Trocado pelo " + o.Hostname, Text: "O antigo: " + provision.OldLabel(o.Delivery.Old), By: o.Delivery.By, Href: reportPath(o.ID)})
		}
	}
	iso, err := a.store.Isolations(ctx, store.IsolationFilter{MachineID: id, Limit: 50})
	if err != nil {
		return nil, err
	}
	for _, i := range iso {
		href := machinePath(id) + "?aba=seguranca#isolar"
		out = append(out, timelineItem{At: i.RequestedAt, Kind: "seguranca", Title: "Isolamento da rede pedido", Text: i.Reason, By: i.RequestedBy, Level: "erro", Href: href})
		if i.EndedAt != nil {
			out = append(out, timelineItem{At: *i.EndedAt, Kind: "seguranca", Title: "Fim do isolamento da rede", Text: alerts.IsolationEndText(i), By: i.ReleaseBy, Href: href})
		}
	}
	hits, err := a.store.BaitHits(ctx, store.BaitFilter{MachineID: id, Limit: 50})
	if err != nil {
		return nil, err
	}
	for _, h := range hits {
		out = append(out, timelineItem{At: h.At, Kind: "seguranca", Title: "Iscas mexidas: possível sequestro de arquivos", Text: strings.Join(h.What, "; "), Level: "erro",
			Href: machinePath(id) + "?aba=seguranca"})
	}
	if support {
		drives, err := a.store.USBDevices(ctx, store.USBFilter{MachineID: id, Since: since, Limit: 50})
		if err != nil {
			return nil, err
		}
		for _, d := range drives {
			if d.FirstAt.Before(since) {
				continue
			}
			out = append(out, timelineItem{At: d.FirstAt, Kind: "seguranca", Title: "Pen drive ligado pela primeira vez: " + d.Name, Text: "última vez: " + a.stamp(d.LastAt), Href: machinePath(id) + "?aba=seguranca#pen-drives"})
		}
	}
	al, err := a.store.PerfAlerts(ctx, store.PerfAlertFilter{MachineID: id, Limit: 100})
	if err != nil {
		return nil, err
	}
	for _, p := range al {
		it := timelineItem{At: p.OpenedAt, Kind: "desempenho", Level: "atencao", Title: "Alerta: " + metricLabel(p.Metric, p.Target), Text: "pico de " + metricValue(p.Metric, p.Peak),
			Href: machinePath(id) + "?aba=desempenho"}
		if p.ClosedAt != nil {
			it.Text += ", durou " + span(p.ClosedAt.Sub(p.OpenedAt))
		} else {
			it.Text += ", ainda aberto"
		}
		out = append(out, it)
	}
	hs, err := a.store.HelpTickets(ctx, store.HelpFilter{MachineID: id, Since: since, Limit: 100})
	if err != nil {
		return nil, err
	}
	for _, t := range hs {
		out = append(out, timelineItem{At: t.CreatedAt, Kind: "ajuda", Title: fmt.Sprintf("Pedido de ajuda nº %d: %s", t.ID, protocol.HelpCategoryLabel(t.Category)),
			Text: texto.Clip(strings.Join(strings.Fields(t.Text), " "), 300), By: cmp.Or(t.Person, t.Account), Href: fmt.Sprintf("/painel/atendimento/%d", t.ID)})
		if t.ClosedAt != nil {
			out = append(out, timelineItem{At: *t.ClosedAt, Kind: "ajuda", Level: "ok", Title: fmt.Sprintf("Pedido nº %d %s", t.ID, helpdesk.StateLabel(t.State)), By: t.ClosedBy,
				Href: fmt.Sprintf("/painel/atendimento/%d", t.ID)})
		}
	}
	notes, err := a.store.MachineNotes(ctx, id)
	if err != nil {
		return nil, err
	}
	for _, n := range notes {
		out = append(out, timelineItem{At: n.At, Kind: "notas", Title: "Anotação", Text: n.Text, By: n.By})
	}
	out = slices.DeleteFunc(out, func(t timelineItem) bool { return t.At.Before(since) && t.Kind != "notas" })
	slices.SortStableFunc(out, func(x, y timelineItem) int { return y.At.Compare(x.At) })
	return out, nil
}

type timelineRow struct {
	timelineItem
	Icon, When, Day string // Day: só na primeira linha do dia
}

type noteRow struct {
	store.MachineNote
	When string
}

type timelineView struct {
	ID         string
	Admin      bool // apaga anotação
	Support    bool // anota e fixa
	Kinds      []programTab
	Rows       []timelineRow
	Shown      string
	Prev, Next string
	Notes      []noteRow
	MaxNote    int
	Days       int
}

func timelineIcon(kind string) string {
	for _, k := range timelineKinds {
		if k.ID == kind {
			return k.Icon
		}
	}
	return ""
}

func (a *api) noteRows(l []store.MachineNote, pinnedOnly bool) []noteRow {
	var out []noteRow
	for _, n := range l {
		if n.Pinned || !pinnedOnly {
			out = append(out, noteRow{n, a.stamp(n.At)})
		}
	}
	slices.SortStableFunc(out, func(x, y noteRow) int { // as fixadas primeiro
		switch {
		case x.Pinned == y.Pinned:
			return 0
		case x.Pinned:
			return -1
		}
		return 1
	})
	return out
}

// timelineView: a aba.
func (a *api) timelineTab(ctx context.Context, id string, admin, support bool, notes []store.MachineNote, q url.Values) (*timelineView, error) {
	all, err := a.timeline(ctx, id, support)
	if err != nil {
		return nil, err
	}
	v := &timelineView{ID: id, Admin: admin, Support: support, MaxNote: store.MaxNote, Days: timelineDays, Notes: a.noteRows(notes, false)}
	kind := q.Get("tipo")
	link := func(k string, page int) string {
		u := url.Values{"aba": {"tempo"}}
		if k != "" {
			u.Set("tipo", k)
		}
		if page > 1 {
			u.Set("pagina", strconv.Itoa(page))
		}
		return machinePath(id) + "?" + u.Encode() + "#tempo"
	}
	count := map[string]int{}
	for _, t := range all {
		count[t.Kind]++
	}
	if count[kind] == 0 {
		kind = ""
	}
	v.Kinds = []programTab{{Label: "Tudo", Href: link("", 1), Count: len(all), Active: kind == ""}}
	for _, k := range timelineKinds {
		if count[k.ID] > 0 {
			v.Kinds = append(v.Kinds, programTab{Label: k.Label, Href: link(k.ID, 1), Count: count[k.ID], Active: kind == k.ID})
		}
	}
	if kind != "" {
		all = slices.DeleteFunc(all, func(t timelineItem) bool { return t.Kind != kind })
	}
	page, pages := pageOf(q.Get("pagina"), len(all), timelinePerPage)
	from, to := (page-1)*timelinePerPage, min(page*timelinePerPage, len(all))
	loc, day := a.panelLocation(), ""
	for _, t := range all[from:to] {
		at := t.At.In(loc)
		row := timelineRow{timelineItem: t, Icon: timelineIcon(t.Kind), When: at.Format("15:04")}
		if d := at.Format("02/01/2006"); d != day {
			day, row.Day = d, d
		}
		v.Rows = append(v.Rows, row)
	}
	if len(all) > 0 {
		v.Shown = fmt.Sprintf("%d–%d de %d", from+1, to, len(all))
	}
	if page > 1 {
		v.Prev = link(kind, page-1)
	}
	if page < pages {
		v.Next = link(kind, page+1)
	}
	return v, nil
}

// addNote confere e grava a anotação. refusal: por que não.
func (a *api) addNote(ctx context.Context, id, by, text string, pinned bool) (refusal string, err error) {
	text = protocol.CleanText(text)
	if err := protocol.CheckSuggestionText(text, 1, store.MaxNote, true); err != nil {
		return "a anotação: " + err.Error(), nil
	}
	_, ok, err := a.store.AddMachineNote(ctx, store.MachineNote{MachineID: id, At: a.now(), By: by, Text: text, Pinned: pinned})
	if err == nil && !ok {
		return "a máquina não existe mais", nil
	}
	return "", err
}

// noteAction: POST /painel/maquinas/{id}/anotacoes (op=anotar com texto e fixar; op=fixar,
// soltar ou apagar com nota).
func (a *api) noteAction(w http.ResponseWriter, r *http.Request, s panel.Session) {
	id := r.PathValue("id")
	if !machineIDPattern.MatchString(id) {
		http.NotFound(w, r)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 32<<10)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "formulário inválido", http.StatusBadRequest)
		return
	}
	back := machinePath(id) + "?aba=tempo"
	op, refusal := r.PostFormValue("op"), ""
	note, _ := strconv.ParseInt(r.PostFormValue("nota"), 10, 64)
	ok, err, detail := true, error(nil), fmt.Sprintf("anotação %d", note)
	switch op {
	case "anotar":
		text := r.PostFormValue("texto")
		refusal, err = a.addNote(r.Context(), id, s.Username, text, r.PostFormValue("fixar") == "1")
		detail = texto.Clip(strings.Join(strings.Fields(text), " "), 200)
	case "fixar", "soltar":
		ok, err = a.store.PinMachineNote(r.Context(), id, note, op == "fixar")
	case "apagar":
		if s.Role != panel.RoleAdmin { // quem atende anota e fixa; apagar o que outro escreveu, não
			a.forbidden(w, r, s, "apagar anotação")
			return
		}
		ok, err = a.store.RemoveMachineNote(r.Context(), id, note, s.Username, a.now())
	default:
		http.Error(w, "pedido inválido", http.StatusBadRequest)
		return
	}
	if err != nil {
		a.internalError(w, r, "gravar a anotação", err)
		return
	}
	if !ok {
		refusal = "a anotação não existe mais"
	}
	if refusal != "" {
		http.Redirect(w, r, back+"&"+url.Values{"nota-erro": {refusal}}.Encode(), http.StatusSeeOther)
		return
	}
	a.audit(r, s, "maquina.anotacao", id, op+" · "+detail)
	http.Redirect(w, r, back, http.StatusSeeOther)
}

func init() {
	template.Must(pages.New("tempo-aba").Parse(`{{define "tempo-aba"}}
<div class="card" id="anotacoes"><div class="card-cab"><h2>Anotações da equipe</h2><span class="muted">o que o próximo a atender precisa saber; só a TI vê</span></div>
{{if .Notes}}<ul class="notas">{{range .Notes}}<li{{if .Pinned}} class="fixa"{{end}}><p class="help-texto">{{.Text}}</p><small class="muted">{{.By}} · {{.When}}{{if .Pinned}} · fixada no topo{{end}}</small>
{{if $.Support}}<form method="post" action="/painel/maquinas/{{$.ID}}/anotacoes"><input type="hidden" name="nota" value="{{.ID}}"><button class="link" type="submit" name="op" value="{{if .Pinned}}soltar{{else}}fixar{{end}}">{{if .Pinned}}Soltar{{else}}Fixar no topo{{end}}</button>{{if $.Admin}} <button class="link perigo" type="submit" name="op" value="apagar">Apagar</button>{{end}}</form>{{end}}</li>{{end}}</ul>
{{else}}<p class="muted">Nenhuma anotação ainda.</p>{{end}}
{{if .Support}}<form class="formulario" method="post" action="/painel/maquinas/{{.ID}}/anotacoes"><input type="hidden" name="op" value="anotar"><div class="campo"><label for="nota-texto">Nova anotação</label><textarea id="nota-texto" name="texto" rows="2" maxlength="{{.MaxNote}}" required placeholder="Ex.: a placa de rede falha com o cabo original; troquei em 12/12. Não escreva senhas."></textarea></div>
<label class="caixa"><input type="checkbox" name="fixar" value="1"> Fixar no topo da página da máquina</label><p class="acoes"><button type="submit">Anotar</button></p></form>{{end}}</div>
<div class="card" id="tempo"><div class="card-cab"><h2>O que mudou</h2><span class="muted">últimos {{.Days}} dias{{if .Shown}} · {{.Shown}}{{end}}</span></div>
<nav class="abas" aria-label="que mudanças">{{range .Kinds}}<a href="{{.Href}}"{{if .Active}} class="ativa" aria-current="page"{{end}}>{{.Label}} <span class="cont">{{.Count}}</span></a>{{end}}</nav>
{{if .Rows}}<ol class="tempo">{{range .Rows}}{{if .Day}}<li class="dia">{{.Day}}</li>{{end}}<li class="{{.Level}}"><span class="hora">{{.When}}</span><span class="ico" aria-hidden="true">{{.Icon}}</span><div>{{if .Href}}<a href="{{.Href}}">{{.Title}}</a>{{else}}<b>{{.Title}}</b>{{end}}{{if .By}} <span class="muted">· {{.By}}</span>{{end}}{{if .Text}}<p class="help-texto">{{.Text}}</p>{{end}}</div></li>{{end}}</ol>
<nav class="paginas" aria-label="páginas">{{if .Prev}}<a href="{{.Prev}}">‹ mais novas</a>{{end}}{{if .Next}}<a href="{{.Next}}">mais antigas ›</a>{{end}}</nav>
{{else}}<p class="vazio"><strong>Nada mudou nesse período</strong>As mudanças aparecem a partir do segundo inventário da máquina.</p>{{end}}</div>{{end}}`))
}

const timelineCSS = `
ul.notas{list-style:none;margin:0 0 1rem;padding:0}ul.notas li{padding:.6rem .85rem;margin:0 0 .5rem;border-left:4px solid var(--borda);background:#fafbfc;border-radius:4px}ul.notas li.fixa{border-left-color:var(--laranja);background:#fffaf0}
ul.notas form{display:inline;margin-left:.5rem}button.link{background:none;border:0;padding:0 .3rem;color:var(--azul);font-size:.82rem;font-weight:500;text-decoration:underline;cursor:pointer;min-height:0;box-shadow:none}
button.link.perigo{color:var(--vermelho);background:none}
ol.tempo{list-style:none;margin:0;padding:0}ol.tempo li{display:grid;grid-template-columns:3.2rem 1.6rem minmax(0,1fr);gap:.4rem;padding:.45rem 0;border-bottom:1px solid var(--borda)}
ol.tempo li.dia{display:block;font-weight:700;padding:.9rem 0 .3rem;border-bottom:2px solid var(--borda)}ol.tempo .hora{color:var(--muted);font-variant-numeric:tabular-nums}
ol.tempo li.erro .hora{color:var(--vermelho);font-weight:600}ol.tempo li.atencao .hora{color:#8a5a00;font-weight:600}
.roteiro{margin:0 0 .9rem;padding-left:1.3rem}.roteiro li{margin:0 0 .35rem}.alerta-golpe{border-left:4px solid var(--vermelho)}.prontas{margin:.9rem 0 0;line-height:2.1}.pronta{display:inline-block;padding:.1rem .7rem;margin:0 .15rem;border:1px solid var(--borda);border-radius:999px;font-size:.85rem;line-height:1.7;text-decoration:none;white-space:nowrap}
.col-texto{min-width:15rem}.nota-fixa{white-space:pre-line;background:#fffaf0;border-color:var(--borda);border-left:4px solid var(--laranja)}
`

// --- No robô do Telegram ---------------------------------------------------------------

const tgMachineNote = "anotar-maquina" // o botão "Anotar" do /maquina

// tgPinnedNotes: as anotações fixadas (ou a mais nova), no detalhe da máquina.
func (a *api) tgPinnedNotes(ctx context.Context, id string) (telegram.HTML, error) {
	l, err := a.store.MachineNotes(ctx, id)
	if err != nil || len(l) == 0 {
		return "", err
	}
	var h telegram.HTML
	n := 0
	for _, x := range l {
		if (x.Pinned || n == 0 && !slices.ContainsFunc(l, func(y store.MachineNote) bool { return y.Pinned })) && n < 3 {
			if n > 0 {
				h += "\n"
			}
			h += telegram.Fmt("📝 %s <i>(%s, %s)</i>", telegram.ClipTo(strings.Join(strings.Fields(x.Text), " "), 300), x.By, ago(a.now().Sub(x.At)))
			n++
		}
	}
	return h, nil
}

func (a *api) tgNoteExecute(ctx context.Context, l store.TelegramLink, act tgAction) string {
	refusal, err := a.addNote(ctx, act.A, l.Username, act.Note, false)
	switch {
	case err != nil:
		a.logger.Error("Telegram: anotar na máquina", "error", err, "machine_id", act.A)
		return "Erro ao gravar; nada mudou. Tente no painel."
	case refusal != "":
		return "Nada mudou: " + refusal + "."
	}
	a.auditTelegram(ctx, l.Username, l.Source, "maquina.anotacao", act.A, "anotar · "+texto.Clip(strings.Join(strings.Fields(act.Note), " "), 200)+" · "+tgViaTelegram)
	return "Anotado por " + l.Username + "."
}
