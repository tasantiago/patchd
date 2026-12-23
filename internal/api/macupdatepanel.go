package api

import (
	"cmp"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/adminpw"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/machinebox"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/settings"
	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/texto"
	"github.com/tasantiago/patchd/internal/version"
)

// Atualizações do macOS pelo próprio agente, sem Apple Business nem MDM (docs/macos.md). Na aba Pendências de
// um Mac: o que a lista da Apple mostra, o que está aprovado em Patch, em que pé está a encomenda e o que a
// segura. O botão cria o job macos_update com os rótulos que a busca da própria máquina mostrou.

// MacDaysKey: quantos dias a pessoa tem para escolher a hora (Configuração › Parâmetros › Agentes).
const MacDaysKey = "PATCHD_MAC_PRAZO_DIAS"

const macDaysDefault = 7

// macDayOptions: as opções do prazo no formulário.
var macDayOptions = []int{3, 7, 14, 30}

// MacDays confere o valor do parâmetro.
func MacDays(v string) (int, error) {
	if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil && slices.Contains(macDayOptions, n) {
		return n, nil
	}
	return 0, errors.New("use 3, 7, 14 ou 30 dias")
}

func macDaysOf(value func(key string) string) int {
	if n, err := MacDays(value(MacDaysKey)); err == nil {
		return n
	}
	return macDaysDefault
}

func (a *api) macDays() int {
	if a.params == nil {
		return macDaysDefault
	}
	return macDaysOf(a.params.Value)
}

// macDeadline: até quando a pessoa pode escolher a hora: às 18:00 (fuso do painel), daqui a tantos dias.
func macDeadline(now time.Time, loc *time.Location, days int) time.Time {
	d := now.In(loc).AddDate(0, 0, days)
	return time.Date(d.Year(), d.Month(), d.Day(), 18, 0, 0, 0, loc)
}

// MacDeadlineFor: o prazo das campanhas, com os parâmetros de agora.
func MacDeadlineFor(params *settings.Service, now time.Time) time.Time {
	loc, err := loadZone(params.Value("PATCHD_TIMEZONE"))
	if err != nil {
		loc = time.UTC
	}
	return macDeadline(now, loc, macDaysOf(params.Value))
}

type macUpdateRow struct {
	Label, Name, Size          string
	Restart, CanAsk, Checked   bool
	System                     bool // é o macOS: tem CVE e aprovação
	Approved, Waiting, Exploit int
	State, Class, Note         string
	WaitingHref                string
}

type macUpdateCard struct {
	Rows    []macUpdateRow
	Problem string // a busca deste Mac falhou
	ScanAt  string
	Who     string // quem pode autorizar, ou que o agente instala sozinho
	NoOwner bool
	Alone   bool // o agente instala e reinicia sozinho, se a TI deixar: Mac com Intel, ou a conta de suporte autoriza
	Old     bool // o agente deste Mac não sabe cuidar da atualização
	Order   *macOrderView
	Open    int64
	CanAsk  bool
	Days    []int
	Day     int
}

type macOrderView struct{ Title, Text, Class string }

// macPlan confere cada item da lista da Apple contra as aprovações. Puro: a página e a ação chamam com o
// que leram do banco.
func macPlan(items []protocol.PendingItem, approvals []store.PatchApproval, rep protocol.PatchScanReport) (rows []macUpdateRow, problem string) {
	s, ok := jobs.MacScan(rep)
	if !ok {
		return nil, ""
	}
	if s.Missing == nil {
		return nil, "a última busca deste Mac falhou: " + cmp.Or(s.Error, "sem resposta da Apple")
	}
	approved, waiting := splitApproved(items, approvals)
	for _, u := range s.Missing {
		r := macUpdateRow{Label: u.ID, Name: macItemName(u), Restart: u.RestartRequired, System: u.Package == "macOS" && u.Classification != "upgrade"}
		if u.SizeBytes > 0 {
			r.Size = bytesLabel(uint64(u.SizeBytes))
		}
		if r.System {
			r.Approved, r.Exploit = countUpTo(approved, u.FixedVersion)
			r.Waiting, _ = countUpTo(waiting, u.FixedVersion)
			r.WaitingHref = (patchQuery{Status: "aguardando", OS: "macos"}).href()
		}
		switch why := jobs.MacUpdateFor(u, approved, waiting, true); {
		case why == jobs.MacSkipUpgrade:
			r.State, r.Class, r.Note = "só mostrada", "desconhecido", "é outra versão principal do macOS: o patchd não troca a versão"
		case why == jobs.MacSkipApproval && r.Approved+r.Waiting == 0:
			r.State, r.Class, r.Note = "sem CVE no catálogo", "desconhecido", "o catálogo ainda não tem o que esta versão corrige: espere a próxima sincronização"
		case why == jobs.MacSkipApproval:
			r.State, r.Class, r.Note = "espera aprovação", "reboot_pendente", "corrige CVEs que ainda não foram aprovadas em Patch"
		case why != "":
			r.State, r.Class, r.Note = "não vai pelo patchd", "desconhecido", why
		case r.System:
			r.State, r.Class, r.CanAsk, r.Checked = "aprovada", "faltando", true, true
		default:
			r.State, r.Class, r.CanAsk = "disponível", "faltando", true
			r.Note = "não reinicia; não tem CVE no catálogo, então quem decide é você"
		}
		rows = append(rows, r)
	}
	return rows, ""
}

// macItemName: "Safari 27.3.1", "macOS Tahoe 26.7.5".
func macItemName(u protocol.MissingUpdate) string {
	if u.FixedVersion == "" || strings.Contains(u.Title, u.FixedVersion) {
		return cmp.Or(u.Title, u.ID)
	}
	return u.Title + " " + u.FixedVersion
}

func splitApproved(items []protocol.PendingItem, approvals []store.PatchApproval) (approved, waiting []protocol.PendingItem) {
	ok := map[string]bool{}
	for _, a := range approvals {
		ok[store.ApprovalKey(a.Item, a.FixedIn)] = true
	}
	for _, it := range items {
		if ok[store.ApprovalKey(it.ID, it.FixedIn)] {
			approved = append(approved, it)
		} else {
			waiting = append(waiting, it)
		}
	}
	return approved, waiting
}

// countUpTo: quantas pendências a versão v resolve, e quantas delas com exploração conhecida.
func countUpTo(items []protocol.PendingItem, v string) (n, exploited int) {
	for _, it := range items {
		if c, err := version.CompareDotted(it.FixedIn, v); err == nil && c <= 0 {
			n++
			if it.Exploited {
				exploited++
			}
		}
	}
	return n, exploited
}

// macUpdateView monta o cartão (nil: a máquina não é um Mac com busca).
func (a *api) macUpdateView(ctx context.Context, d protocol.ComplianceDetail, admin bool) (*macUpdateCard, error) {
	rep, found, err := a.store.LatestScan(ctx, d.MachineID)
	if err != nil || !found {
		return nil, err
	}
	if _, ok := jobs.MacScan(rep); !ok {
		return nil, nil
	}
	approvals, err := a.store.PatchApprovals(ctx)
	if err != nil {
		return nil, err
	}
	c := &macUpdateCard{ScanAt: a.stamp(rep.ScannedAt), Days: macDayOptions, Day: a.macDays()}
	c.Rows, c.Problem = macPlan(d.Items, approvals, rep)
	h, found, err := a.store.HostState(ctx, d.MachineID)
	if err != nil {
		return nil, err
	}
	if found && h.State != nil && h.State.Mac != nil {
		m := h.State.Mac
		auth, err := a.macAuthority(ctx, d.MachineID)
		if err != nil {
			return nil, err
		}
		c.Who, c.NoOwner = macWho(m, auth.Account)
		c.Alone = auth.Account != "" || m.AppleSilicon != nil && !*m.AppleSilicon
		if m.Update != nil {
			v := a.macOrder(*m.Update)
			c.Order = &v
		}
	}
	caps, err := a.store.MachineCapabilities(ctx, d.MachineID)
	if err != nil {
		return nil, err
	}
	c.Old = !slices.Contains(caps, protocol.CapabilityMacUpdate)
	if c.Open, err = a.openJob(ctx, d.MachineID, jobs.TypeMacUpdate); err != nil {
		return nil, err
	}
	c.CanAsk = admin && a.jobKey != nil && !c.Old && c.Open == 0 && slices.ContainsFunc(c.Rows, func(r macUpdateRow) bool { return r.CanAsk })
	return c, nil
}

func (a *api) macAuthority(ctx context.Context, id string) (jobs.MacAuthority, error) {
	if a.escrow == nil {
		return jobs.MacAuthority{}, nil
	}
	return MacAuthority(ctx, a.store, a.escrow.priv, a.localAdminMac(), id)
}

// MacAuthority: a conta de suporte de que o patchd cuida (account), com a senha fechada para este Mac, se ele tem Apple Silicon e
// ela autoriza a atualização do sistema. Vazia: não há. escrow: a chave de guarda, privada.
func MacAuthority(ctx context.Context, st Store, escrow []byte, account, id string) (auth jobs.MacAuthority, err error) {
	if escrow == nil || account == "" {
		return auth, nil
	}
	caps, err := st.MachineCapabilities(ctx, id)
	if err != nil || !slices.Contains(caps, protocol.CapabilityMacAlone) {
		return auth, err
	}
	h, found, err := st.HostState(ctx, id)
	if err != nil || !found || h.State == nil || h.State.Mac == nil || h.State.Mac.AppleSilicon == nil || !*h.State.Mac.AppleSilicon ||
		!slices.Contains(h.State.Mac.Owners, account) {
		return auth, err
	}
	box, err := machinebox.ParsePublic(h.State.BoxKey)
	if err != nil {
		return auth, nil //nolint:nilerr // sem chave, ou ilegível: o agente a manda de novo no próximo contato
	}
	pub, err := machinebox.Public(escrow)
	if err != nil {
		return auth, err
	}
	kept, err := supportKept(ctx, st, machinebox.KeyID(pub), account, id)
	if err != nil || kept == nil {
		return auth, err
	}
	pw, err := openLocalAdmin(ctx, st, escrow, id, kept)
	if err != nil {
		return auth, fmt.Errorf("abrir a senha da conta de suporte: %w", err)
	}
	sealed, err := machinebox.Seal(box, adminpw.PurposeMachine, []byte(pw))
	if err != nil {
		return auth, err
	}
	return jobs.MacAuthority{Account: account, Password: base64.StdEncoding.EncodeToString(sealed), BoxKey: machinebox.KeyID(box)}, nil
}

// macStranger: há gente na frente deste Mac, e a conta dela não autoriza a atualização.
func macStranger(s *protocol.MachineState) bool {
	seen := false
	for _, u := range s.Users {
		if u.Session != protocol.SessionConsole {
			continue
		}
		name := u.Account[strings.LastIndexByte(u.Account, '\\')+1:]
		if slices.ContainsFunc(s.Mac.Owners, func(o string) bool { return strings.EqualFold(o, name) }) {
			return false
		}
		seen = true
	}
	return seen
}

// macWho: quem autoriza a atualização do sistema neste Mac. support: a conta de suporte, se ela pode.
func macWho(m *protocol.MacState, support string) (text string, none bool) {
	switch {
	case m.AppleSilicon == nil:
		return "", false
	case !*m.AppleSilicon:
		return "Mac com Intel: o agente instala e reinicia sozinho, se você deixar e ninguém estiver com a sessão aberta.", false
	case support != "":
		people := slices.DeleteFunc(slices.Clone(m.Owners), func(o string) bool { return o == support })
		text = "Apple Silicon: o patchd autoriza com a conta " + support + ". O agente instala e reinicia sozinho, se você deixar e ninguém estiver com a sessão aberta."
		if len(people) > 0 {
			text += " Também " + plural(len(people), "pode autorizar", "podem autorizar") + ", na janela do próprio macOS: " + strings.Join(people, ", ") + "."
		}
		return text, false
	case m.Owners == nil:
		return "Apple Silicon: a atualização do sistema precisa da senha de uma conta deste Mac, na janela do próprio macOS.", false
	case len(m.Owners) == 0:
		return "Apple Silicon, e nenhuma conta deste Mac pode autorizar a atualização do sistema (nenhuma tem o token seguro).", true
	}
	return "Apple Silicon: só uma conta deste Mac autoriza a atualização do sistema, na janela do próprio macOS. Podem: " + strings.Join(m.Owners, ", ") + ".", false
}

// macBlockText: o que segura a atualização, em palavras.
func macBlockText(b string, u protocol.MacUpdate) string {
	switch b {
	case protocol.MacBlockTime:
		return "a janela de manutenção"
	case protocol.MacBlockBattery:
		return "o Mac na tomada"
	case protocol.MacBlockSpace:
		if u.Need > 0 {
			return fmt.Sprintf("espaço no disco (%s livres; precisa de %s)", bytesLabel(uint64(max(u.Free, 0))), bytesLabel(uint64(u.Need)))
		}
		return "espaço no disco"
	case protocol.MacBlockHotspot:
		return "uma rede que não seja a do celular"
	case protocol.MacBlockInUse:
		return "ninguém com a sessão aberta"
	case protocol.MacBlockNoOwner:
		return "uma conta que possa autorizar (nenhuma deste Mac tem o token seguro)"
	case protocol.MacBlockAccount:
		return "uma pessoa que possa autorizar (a conta de quem está usando não pode)"
	}
	return b
}

// macOrder: o andamento da encomenda em uma frase.
func (a *api) macOrder(u protocol.MacUpdate) macOrderView {
	v := macOrderView{Title: cmp.Or(u.Title, "macOS")}
	var need []string
	for _, b := range u.Blockers {
		need = append(need, macBlockText(b, u))
	}
	since := " (" + ago(a.now().Sub(u.Since)) + ")"
	switch u.Phase {
	case protocol.MacWaiting:
		v.Text = "na fila do próprio Mac" + since
		if len(need) > 0 {
			v.Text = "espera " + strings.Join(need, ", ") + since
		}
	case protocol.MacDownloading:
		v.Text = fmt.Sprintf("baixando, %d%%%s", u.Percent, since)
	case protocol.MacInstalling:
		v.Text = "instalando" + since + "; se for o sistema, o Mac reinicia em seguida"
	case protocol.MacPerson:
		v.Class = "atencao"
		v.Text = "é a vez de quem usa o Mac: escolher a hora e autorizar na janela do macOS" + since
		if u.Downloaded {
			v.Text += "; já está baixada"
		}
		if u.Deadline != nil {
			if a.now().After(*u.Deadline) {
				v.Text += "; o prazo passou em " + a.stamp(*u.Deadline)
			} else {
				v.Text += "; prazo: " + a.stamp(*u.Deadline)
			}
		}
		switch {
		case u.Reminded == 1:
			v.Text += "; já lembrada uma vez pela Central"
		case u.Reminded > 1:
			v.Text += fmt.Sprintf("; já lembrada %d vezes pela Central", u.Reminded)
		}
		if len(need) > 0 {
			v.Text += ". Antes, falta " + strings.Join(need, ", ")
		}
	case protocol.MacInstalled:
		v.Class, v.Text = "ok", "instalada"+since
	case protocol.MacFailed:
		v.Class, v.Text = "erro", "não deu"+since
	default:
		v.Text = u.Phase + since
	}
	if u.Detail != "" && u.Phase != protocol.MacInstalling && u.Phase != protocol.MacDownloading {
		v.Text += ". " + texto.Capital(u.Detail)
	}
	return v
}

// macOrderAction cria a encomenda com os itens marcados. Tudo é refeito aqui: a página pode ter ficado
// velha, e o rótulo só vale se a busca da máquina o mostra e a aprovação deixa.
func (a *api) macOrderAction(w http.ResponseWriter, r *http.Request, s panel.Session) {
	id := r.PathValue("id")
	if !machineIDPattern.MatchString(id) {
		http.NotFound(w, r)
		return
	}
	back := machinePath(id)
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "formulário inválido", http.StatusBadRequest)
		return
	}
	chosen, when := r.PostForm["item"], r.PostFormValue("quando")
	days, _ := strconv.Atoi(r.PostFormValue("prazo"))
	stop := func(code string) { http.Redirect(w, r, back+"?erro="+code, http.StatusSeeOther) }
	switch {
	case a.jobKey == nil:
		stop("sem-chave")
		return
	case a.compliance == nil:
		http.Redirect(w, r, back, http.StatusSeeOther)
		return
	case when != "agora" && when != "janela":
		stop("quando")
		return
	case !slices.Contains(macDayOptions, days):
		stop("macos-prazo")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), complianceTimeout)
	defer cancel()
	d, found, err := a.compliance.Detail(ctx, id)
	if err != nil {
		a.internalError(w, r, "avaliar a máquina", err)
		return
	}
	if !found {
		http.Redirect(w, r, back, http.StatusSeeOther)
		return
	}
	c, err := a.macUpdateView(ctx, d, true)
	if err != nil {
		a.internalError(w, r, "montar as atualizações do macOS", err)
		return
	}
	rep, _, err := a.store.LatestScan(ctx, id)
	if err != nil {
		a.internalError(w, r, "ler a busca", err)
		return
	}
	var p jobs.MacUpdateParams
	switch {
	case c == nil:
		stop("macos-nada")
		return
	case c.Old:
		stop("macos-agente")
		return
	case c.Open > 0:
		stop("macos-aberto&job=" + strconv.FormatInt(c.Open, 10))
		return
	}
	scan, _ := jobs.MacScan(rep)
	for _, row := range c.Rows {
		if !row.CanAsk || !slices.Contains(chosen, row.Label) {
			continue
		}
		i := slices.IndexFunc(scan.Missing, func(u protocol.MissingUpdate) bool { return u.ID == row.Label })
		if i >= 0 {
			p.Updates = append(p.Updates, jobs.MacUpdate{Label: row.Label, Version: scan.Missing[i].FixedVersion})
		}
	}
	if len(p.Updates) == 0 {
		stop("macos-nada")
		return
	}
	job, code, err := a.orderMac(r, s, id, p.Updates, macOrderWant{Days: days, Window: when == "janela", Alone: r.PostFormValue("sozinho") == "1"})
	switch {
	case err != nil:
		a.internalError(w, r, "criar o pedido do Mac", err)
	case code == macOrderGone:
		http.Redirect(w, r, back, http.StatusSeeOther)
	case code != "":
		stop(code)
	default:
		http.Redirect(w, r, fmt.Sprintf("%s?criado=1&job=%d", back, job), http.StatusSeeOther)
	}
}

// macOrderWant é o que quem pede escolhe, além das atualizações.
type macOrderWant struct {
	Days   int  // até quando a pessoa escolhe a hora
	Window bool // espera a janela do prédio
	Alone  bool // o Mac que pode instala e reinicia sozinho, se ninguém estiver com a sessão aberta
}

// macOrderGone: a máquina saiu do parque enquanto a página estava aberta.
const macOrderGone = "sumiu"

// orderMac cria a encomenda de um Mac. code: por que não criou, para a mensagem da página.
func (a *api) orderMac(r *http.Request, s panel.Session, id string, updates []jobs.MacUpdate, want macOrderWant) (job int64, code string, err error) {
	now := a.now()
	deadline := macDeadline(now, a.panelLocation(), want.Days).UTC()
	p := jobs.MacUpdateParams{Updates: updates, Deadline: &deadline}
	switch {
	case want.Window:
		start, end, ok, err := a.nextWindow(r, id)
		if err != nil {
			return 0, "", fmt.Errorf("ler a janela: %w", err)
		}
		if !ok {
			return 0, "sem-janela", nil
		}
		start, end = start.UTC(), end.UTC()
		p.Start, p.AloneUntil = &start, &end
	case want.Alone:
		until := now.Add(panelUpdateTTL).UTC()
		p.AloneUntil = &until
	}
	if p.AloneUntil != nil {
		if p.MacAuthority, err = a.macAuthority(r.Context(), id); err != nil {
			return 0, "", err
		}
		// A conta de quem usa o Mac não autoriza: a vez da pessoa não resolveria nada. A permissão vale até o prazo.
		if h, ok, err := a.store.HostState(r.Context(), id); err != nil {
			return 0, "", err
		} else if ok && p.Account != "" && !want.Window && macStranger(h.State) {
			p.AloneUntil = &deadline
		}
	}
	if err := p.Validate(); err != nil {
		a.logger.Warn("macos_update pelo painel recusado", "machine_id", id, "error", err, "request_id", RequestID(r.Context()))
		return 0, "macos-nada", nil
	}
	raw, err := json.Marshal(p) // #nosec G117 -- a senha vai fechada para a caixa daquele Mac
	if err != nil {
		return 0, "", err
	}
	// O Mac pode estar fechado na mochila: a encomenda o espera até o prazo da pessoa.
	rec, err := jobs.Issue(r.Context(), a.store, a.jobKey, jobs.Request{MachineID: id, Type: jobs.TypeMacUpdate,
		TTL: min(deadline.Sub(now), jobs.MaxTTL), By: s.Username, Params: raw}, now)
	if errors.Is(err, jobs.ErrMachineUnavailable) {
		return 0, macOrderGone, nil
	}
	if err != nil {
		return 0, "", err
	}
	names := strings.Join(p.Labels(), ", ")
	a.logger.Info("job criado pelo painel", "job_id", rec.ID, "machine_id", id, "type", rec.Type, "updates", names,
		"window", want.Window, "username", s.Username, "request_id", RequestID(r.Context()))
	a.audit(r, s, "job.criar", id, fmt.Sprintf("job %d · %s · %s", rec.ID, typeLabel(rec.Type), names))
	return rec.ID, "", nil
}

// MacUpdatesFor: o que vai no job de um Mac numa campanha: o que a lista da Apple dele mostra e as aprovações
// deixam. skip: por que ele fica fora.
func MacUpdatesFor(ctx context.Context, st Store, detail func(context.Context, string) (protocol.ComplianceDetail, bool, error), id string) ([]jobs.MacUpdate, string, error) {
	rep, found, err := st.LatestScan(ctx, id)
	if err != nil {
		return nil, "", err
	}
	if !found {
		return nil, "sem busca", nil
	}
	if _, ok := jobs.MacScan(rep); !ok {
		return nil, "sem correção que o patchd instale", nil
	}
	caps, err := st.MachineCapabilities(ctx, id)
	if err != nil {
		return nil, "", err
	}
	if !slices.Contains(caps, protocol.CapabilityMacUpdate) {
		return nil, "agente do Mac anterior (atualize o agente)", nil
	}
	d, found, err := detail(ctx, id)
	if err != nil || !found {
		return nil, "fora da avaliação", err
	}
	approvals, err := st.PatchApprovals(ctx)
	if err != nil {
		return nil, "", err
	}
	approved, waiting := splitApproved(d.Items, approvals)
	list, skip := jobs.MacUpdatesAll(rep, approved, waiting)
	return list, skip, nil
}
