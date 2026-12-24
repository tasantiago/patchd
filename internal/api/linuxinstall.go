package api

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/thirdparty"
	"github.com/tasantiago/patchd/internal/tpinstall"
)

// Instalar um programa num Linux (docs/linux.md, "Instalar um programa"): a mesma ação no painel, no robô, na Central e na campanha. O job
// leva só nomes de pacote, e o programa vem dos repositórios que o computador já tem. Quem atende escolhe da lista da TI; um pacote
// qualquer, pelo nome, só o administrador pede.

// linuxInstallTTL: o notebook que está fora volta em alguns dias.
const linuxInstallTTL = 3 * 24 * time.Hour

// linuxApps: a lista da TI, por nome.
func (a *api) linuxApps() []thirdparty.App {
	if a.tpManifest == nil {
		return nil
	}
	return a.tpManifest.Get().LinuxApps()
}

// linuxAppParams: o pedido de um programa da lista.
func linuxAppParams(r thirdparty.App) jobs.InstallParams {
	return jobs.InstallParams{App: r.ID, Name: r.Name, LinuxPackages: *r.Install.Linux}
}

func (a *api) linuxAppByID(id string) (thirdparty.App, bool) {
	list := a.linuxApps()
	i := slices.IndexFunc(list, func(r thirdparty.App) bool { return r.ID == id })
	if i < 0 {
		return thirdparty.App{}, false
	}
	return list[i], true
}

// linuxManager: o banco de pacotes da máquina, pelo inventário; vazio: distribuição sem ele.
func linuxManager(sw []protocol.Software) string {
	for _, s := range sw {
		switch s.Source {
		case protocol.SourceDpkg:
			return "dpkg"
		case protocol.SourceRPM:
			return "rpm"
		}
	}
	return ""
}

// installName identifica o que um pedido instala, para não pedir duas vezes.
func installName(p jobs.InstallParams) string {
	if p.App != "" {
		return p.App
	}
	return strings.Join(append(append(slices.Clone(p.Apt), p.Dnf...), p.Snap, p.Flatpak), " ")
}

// jobInstall: o pedido de um job, lido do que foi assinado.
func jobInstall(j store.JobRow) (jobs.InstallParams, bool) {
	var payload jobs.Job
	if json.Unmarshal([]byte(j.Payload), &payload) != nil {
		return jobs.InstallParams{}, false
	}
	p, err := jobs.ParseInstallParams(payload.Params)
	return p, err == nil
}

// openInstalls: as instalações em aberto na máquina.
func (a *api) openInstalls(ctx context.Context, id string) (map[string]int64, error) {
	list, err := a.store.Jobs(ctx, id, openJobsScan)
	if err != nil {
		return nil, err
	}
	out := map[string]int64{}
	for _, j := range list {
		if j.Type != jobs.TypeInstall || jobs.Final(j.State) || !j.NotAfter.After(a.now()) {
			continue
		}
		full, ok, err := a.store.JobForMachine(ctx, id, j.ID)
		if err != nil {
			return nil, err
		}
		if ok {
			if p, ok := jobInstall(full); ok {
				out[installName(p)] = j.ID
			}
		}
	}
	return out, nil
}

// linuxInstallReady: por que esta máquina não instala programas agora ("": instala).
func (a *api) linuxInstallReady(ctx context.Context, id string, inv protocol.InventoryReport) (string, error) {
	switch {
	case inv.OS.Family != "linux":
		return "este computador não é um Linux", nil
	case a.jobKey == nil:
		return "o servidor está sem a chave de jobs", nil
	}
	caps, err := a.store.MachineCapabilities(ctx, id)
	if err != nil {
		return "", err
	}
	if !slices.Contains(caps, protocol.CapabilityLinuxInstall) {
		return "o agente deste computador é anterior à instalação de programas no Linux: atualize o agente", nil
	}
	return "", nil
}

// requestLinuxInstall cria o job. refusal: por que não, para a tela.
func (a *api) requestLinuxInstall(ctx context.Context, id string, p jobs.InstallParams, by string) (rec jobs.Record, refusal string, err error) {
	inv, found, err := a.store.LatestInventory(ctx, id)
	if err != nil {
		return rec, "", err
	}
	if !found {
		return rec, "o computador ainda não mandou o inventário", nil
	}
	if why, err := a.linuxInstallReady(ctx, id, inv); err != nil || why != "" {
		return rec, why, err
	}
	if p.Complete(inv.Software) {
		s, _ := installedLinux(p, inv.Software)
		return rec, fmt.Sprintf("%s já está instalado (%s)", p.Name, cmp.Or(s.Version, "sem versão")), nil
	}
	if err := p.Validate(); err != nil {
		return rec, err.Error(), nil
	}
	open, err := a.openInstalls(ctx, id)
	if err != nil {
		return rec, "", err
	}
	if n := open[installName(p)]; n > 0 {
		return rec, fmt.Sprintf("%s já foi pedido: é o job %d, que espera o computador", p.Name, n), nil
	}
	raw, err := json.Marshal(p)
	if err != nil {
		return rec, "", err
	}
	rec, err = jobs.Issue(ctx, a.store, a.jobKey, jobs.Request{MachineID: id, Type: jobs.TypeInstall, TTL: linuxInstallTTL, By: by, Params: raw}, a.now())
	if errors.Is(err, jobs.ErrMachineUnavailable) {
		return rec, "o computador está aposentado", nil
	}
	return rec, "", err
}

// installedLinux acha o programa entre os do computador inteiro; de uma lista de pacotes, o primeiro.
func installedLinux(p jobs.InstallParams, sw []protocol.Software) (protocol.Software, bool) {
	i := slices.IndexFunc(sw, func(s protocol.Software) bool { return s.Scope != "user" && p.Has(s) })
	if i < 0 {
		return protocol.Software{}, false
	}
	return sw[i], true
}

// linuxInstallCard é o cartão da aba Software.
type linuxInstallCard struct {
	Problem string           // por que não dá
	Apps    []thirdparty.App // os da lista que faltam nesta máquina
	Any     bool             // o administrador pede qualquer pacote pelo nome
	Native  string           // apt ou dnf
	Snap    bool             // a máquina tem o Snap
	Flatpak bool             // e o Flatpak
}

func (a *api) linuxInstallView(ctx context.Context, id string, inv protocol.InventoryReport, admin bool) (*linuxInstallCard, error) {
	c := &linuxInstallCard{Any: admin}
	var err error
	if c.Problem, err = a.linuxInstallReady(ctx, id, inv); err != nil || c.Problem != "" {
		return c, err
	}
	manager := linuxManager(inv.Software)
	c.Native = map[string]string{"dpkg": "apt", "rpm": "dnf"}[manager]
	for _, s := range inv.Software {
		switch store, _ := s.Store(); store {
		case "Snap":
			c.Snap = true
		case "Flatpak":
			c.Flatpak = true
		}
	}
	for _, r := range a.linuxApps() {
		l := *r.Install.Linux
		if l.Complete(inv.Software) || len(l.For(manager)) == 0 && l.Snap == "" && l.Flatpak == "" {
			continue
		}
		c.Apps = append(c.Apps, r)
	}
	return c, nil
}

// linuxInstallAction: POST /painel/maquinas/{id}/software/instalar (app, ou origem e pacote).
func (a *api) linuxInstallAction(w http.ResponseWriter, r *http.Request, s panel.Session) {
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
	refuse := func(why string) {
		http.Redirect(w, r, machinePath(id)+"?"+url.Values{"aba": {"software"}, "erro": {"instalar"}, "motivo": {shortError(why, 300)}}.Encode(), http.StatusSeeOther)
	}
	var p jobs.InstallParams
	switch app, typed := r.PostFormValue("app"), r.PostFormValue("pacote"); {
	case app != "":
		rule, ok := a.linuxAppByID(app)
		if !ok {
			refuse("o programa saiu da lista")
			return
		}
		p = linuxAppParams(rule)
	case typed == "":
		refuse("escolha o programa")
		return
	default:
		if s.Role != panel.RoleAdmin { // fora da lista da TI, só quem cuida dela
			a.forbidden(w, r, s, "instalar um pacote fora da lista")
			return
		}
		var err error
		if p, err = typedInstall(r.PostFormValue("origem"), typed); err != nil {
			refuse(err.Error())
			return
		}
	}
	rec, refusal, err := a.requestLinuxInstall(r.Context(), id, p, s.Username)
	if err != nil {
		a.internalError(w, r, "pedir a instalação", err)
		return
	}
	if refusal != "" {
		refuse(refusal)
		return
	}
	a.logger.Info("job criado pelo painel", "job_id", rec.ID, "machine_id", id, "type", rec.Type, "programa", p.Name, "username", s.Username, "request_id", RequestID(r.Context()))
	a.audit(r, s, "programa.instalar", id, fmt.Sprintf("job %d · %s · %s", rec.ID, p.Name, installSources(p.LinuxPackages)))
	http.Redirect(w, r, machinePath(id)+fmt.Sprintf("?aba=tarefas&criado=1&job=%d", rec.ID), http.StatusSeeOther)
}

// typedInstall monta o pedido do que o administrador escreveu: um ou mais pacotes, separados por espaço; na loja, um programa só.
func typedInstall(source, text string) (jobs.InstallParams, error) {
	names := strings.Fields(strings.ReplaceAll(text, ",", " "))
	if len(names) == 0 {
		return jobs.InstallParams{}, errors.New("escreva o nome do pacote")
	}
	p := jobs.InstallParams{Name: strings.Join(names, " ")}
	switch source {
	case "apt":
		p.Apt = names
	case "dnf":
		p.Dnf = names
	case "snap", "flatpak":
		if len(names) != 1 {
			return p, errors.New("na loja, um programa por vez")
		}
		if source == "snap" {
			p.Snap = names[0]
		} else {
			p.Flatpak = names[0]
		}
	default:
		return p, errors.New("escolha de onde o programa vem")
	}
	return p, p.Validate()
}

// installSources: de onde o programa pode vir, para a auditoria e a lista.
func installSources(l jobs.LinuxPackages) string {
	var out []string
	for _, x := range []struct{ name, what string }{{"apt", strings.Join(l.Apt, " ")}, {"dnf", strings.Join(l.Dnf, " ")}, {"Snap", l.Snap}, {"Flatpak", l.Flatpak}} {
		if x.what != "" {
			out = append(out, x.name+": "+strings.ReplaceAll(x.what, "|", " ou "))
		}
	}
	return strings.Join(out, "; ")
}

// judgeInstall confere pelo inventário, que o agente manda logo depois de instalar.
func (a *api) judgeInstall(r *http.Request, job store.JobRow, res protocol.JobResult) (string, string) {
	p, ok := jobInstall(job)
	if !ok {
		return jobs.StateFailed, "o servidor não conseguiu ler o job"
	}
	inv, found, err := a.store.LatestInventory(r.Context(), job.MachineID)
	if err != nil {
		return judgeAgain, "ler o inventário novo: " + err.Error()
	}
	if _, main := installedLinux(p, inv.Software); !found || !p.Complete(inv.Software) && (p.App == "" || !main) {
		return jobs.StateFailed, fmt.Sprintf("o inventário de %s UTC ainda não mostra %s; agente: %s", inv.CollectedAt.UTC().Format("2006-01-02 15:04:05"), p.Name, strings.TrimSpace(res.Detail))
	}
	return jobs.StateDone, strings.TrimSpace(res.Detail)
}

// linuxPreview: quantos computadores de cada etapa receberiam o programa agora.
func (a *api) linuxPreview(ctx context.Context, rule thirdparty.App, groups map[int][]string) (map[int]string, error) {
	out := map[int]string{}
	for idx, ids := range groups {
		count, order := map[string]int{}, []string{}
		for _, id := range ids {
			inv, found, err := a.store.LatestInventory(ctx, id)
			if err != nil {
				return nil, err
			}
			why := "não é Linux"
			if found && inv.OS.Family == "linux" {
				caps, err := a.store.MachineCapabilities(ctx, id)
				if err != nil {
					return nil, err
				}
				if _, why = tpinstall.LinuxDecision(rule, inv, caps); why == "" {
					why = "recebem o programa"
				}
			}
			if count[why]++; count[why] == 1 {
				order = append(order, why)
			}
		}
		slices.SortFunc(order, func(x, y string) int {
			return cmp.Or(cmp.Compare(btoi(y == "recebem o programa"), btoi(x == "recebem o programa")), cmp.Compare(count[y], count[x]))
		})
		var parts []string
		for _, why := range order {
			parts = append(parts, fmt.Sprintf("%d %s", count[why], why))
		}
		out[idx] = strings.Join(parts, " · ")
	}
	return out, nil
}
