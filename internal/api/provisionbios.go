package api

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/tasantiago/patchd/internal/biosconfig"
	"github.com/tasantiago/patchd/internal/biosstd"
	"github.com/tasantiago/patchd/internal/biosver"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/provision"
	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/texto"
)

// A BIOS na ficha (docs/provisionamento.md, "A BIOS"). O padrão da casa bloqueia o boot por pen drive; a formatação precisa dele. Antes, a ficha avisa e libera; depois,
// a entrega confere se voltou a ser bloqueado, e aplica o padrão com um clique.

// orderBIOS é o quadro da ficha, antes de formatar: o computador de agora não inicia por pen drive.
type orderBIOS struct {
	Text    string
	CanOpen bool   // o botão
	Href    string // a aba BIOS do computador
}

// biosDone: as alterações do último job de BIOS da máquina, se ele deu certo e o inventário pode ainda não as mostrar.
func (a *api) biosDone(ctx context.Context, id string) (done map[string]string, open bool, err error) {
	list, err := a.store.Jobs(ctx, id, 100)
	if err != nil {
		return nil, false, err
	}
	for _, j := range list { // do mais novo para o mais antigo
		if j.Type != jobs.TypeBIOSSettings {
			continue
		}
		if !jobs.Final(j.State) {
			return nil, true, nil
		}
		if j.State != jobs.StateDone || j.FinishedAt == nil || a.now().Sub(*j.FinishedAt) >= stdRebootWindow {
			return nil, false, nil
		}
		full, ok, err := a.store.JobForMachine(ctx, id, j.ID) // a lista não traz o que foi pedido
		if err != nil || !ok {
			return nil, false, err
		}
		p, err := jobPayloadBIOSSettings(full.Payload)
		if err != nil {
			return nil, false, nil
		}
		done = map[string]string{}
		for _, c := range p.Changes {
			done[c.Name] = c.Value
		}
		return done, false, nil
	}
	return nil, false, nil
}

// orderBIOSView: nil quando não há o que dizer: a BIOS não se deixa ler, ou já inicia por pen drive.
func (a *api) orderBIOSView(ctx context.Context, id string, admin bool) (*orderBIOS, error) {
	facts, err := a.biosFacts(ctx, id)
	if err != nil || facts.Outside != "" || facts.Firmware == nil || facts.Firmware.Settings == nil {
		return nil, err
	}
	changes, locked := biosstd.OpenUSBBoot(facts.Firmware.Settings)
	if !locked {
		return nil, nil
	}
	v := &orderBIOS{Href: machinePath(id) + "?aba=bios"}
	done, open, err := a.biosDone(ctx, id)
	if err != nil {
		return nil, err
	}
	blocker, _, err := a.biosConfigBlocker(ctx, id, facts)
	if err != nil {
		return nil, err
	}
	switch {
	case open:
		v.Text = "O pedido para liberar o pen drive está a caminho deste computador."
	case len(changes) > 0 && madeOf(done, changes):
		v.Text = "O pen drive já foi liberado, e passa a valer quando este computador reiniciar."
	case len(changes) == 0:
		v.Text = "A BIOS deste computador não inicia por pen drive, e o patchd não consegue mudar isso nela: libere na tela da BIOS."
	case blocker != "":
		v.Text = "A BIOS deste computador não inicia por pen drive. Não dá para liberar daqui: " + blocker + "."
	case !admin:
		v.Text = "A BIOS deste computador não inicia por pen drive. Peça ao administrador que libere nesta página, ou libere na tela da BIOS."
	default:
		v.Text, v.CanOpen = "A BIOS deste computador não inicia por pen drive. Libere antes de ir até ele: vale a partir do próximo reinício, e a entrega bloqueia de novo.", true
	}
	return v, nil
}

func madeOf(done map[string]string, changes []biosconfig.Change) bool {
	for _, c := range changes {
		if done[c.Name] != c.Value {
			return false
		}
	}
	return true
}

// biosItems são as linhas da BIOS na entrega: uma só para o padrão, e a da versão quando ela está abaixo da mínima. A casa que não usa a guarda não é cobrada da senha.
func (a *api) biosItems(ctx context.Context, id string, inv protocol.InventoryReport, add func(string, string, string)) error {
	if inv.Hardware == nil || inv.Hardware.Firmware == nil {
		return nil
	}
	if facts, err := a.biosFacts(ctx, id); err != nil || facts.Outside != "" { // fora do controle da BIOS: a entrega não cobra
		return err
	}
	const label = "BIOS"
	fw := inv.Hardware.Firmware
	var miss, good []string
	if fw.AdminPassword != nil && a.escrow != nil {
		list, err := a.store.BIOSPasswords(ctx, id)
		if err != nil {
			return err
		}
		active := false
		for _, b := range list {
			active = active || b.State == store.BIOSActive
		}
		old, err := a.biosBefore(ctx, id)
		if err != nil {
			return err
		}
		switch {
		case !*fw.AdminPassword:
			miss = append(miss, "sem senha de administrador")
		case active && list[0].State == store.BIOSFailed && !strings.HasPrefix(list[0].Result, biosCheckedBy):
			miss = append(miss, "recusou a troca da senha: a que está nela não é a da guarda")
		case active:
			good = append(good, "senha guardada")
		case old != nil:
			miss = append(miss, "a senha está na guarda do registro de antes")
		default:
			miss = append(miss, "tem uma senha que o patchd não conhece")
		}
	}
	if fw.Settings != nil {
		done, open, err := a.biosDone(ctx, id)
		if err != nil {
			return err
		}
		for _, g := range []struct{ goal, ok, bad string }{{biosstd.GoalUSBBoot, "pen drive bloqueado", "inicia por pen drive"}, {biosstd.GoalWake, "liga pela rede", "não liga pela rede"},
			{biosstd.GoalPower, "volta a ligar depois de faltar luz", "não volta a ligar depois de faltar luz"}} {
			switch f := biosstd.Evaluate(g.goal, fw.Settings); f.State {
			case biosstd.StateOK:
				good = append(good, g.ok)
			case biosstd.StateFix:
				if madeOf(done, f.Changes) {
					good = append(good, g.ok+" a partir do próximo reinício")
				} else {
					miss = append(miss, g.bad+map[bool]string{true: " (o ajuste está a caminho)"}[open])
				}
			}
		}
	}
	switch {
	case len(miss) > 0:
		add(label, provision.Pending, "fora do padrão: "+strings.Join(miss, "; "))
	case len(good) > 0:
		add(label, provision.Pass, strings.Join(good, "; "))
	}
	mins, err := a.store.BIOSMinimums(ctx)
	if err != nil || len(mins) == 0 {
		return err
	}
	key, _, ok := biosver.Model(inv.Hardware.Manufacturer, inv.Hardware.Model)
	for _, m := range mins {
		if !ok || m.Model != key {
			continue
		}
		v := biosver.New(inv.Hardware.BIOSVersion, inv.Hardware.BIOSDate)
		if n, ok := biosver.Compare(v, biosver.Version{Text: m.Version, Date: m.Released}); !ok {
			add("Versão da BIOS", provision.NotSeen, cmp.Or(v.Text, "o inventário não diz")+"; a mínima deste modelo é "+m.Version)
		} else if n < 0 {
			add("Versão da BIOS", provision.Pending, v.Text+", abaixo da mínima deste modelo, "+m.Version)
		} else {
			add("Versão da BIOS", provision.Pass, v.Text)
		}
	}
	return nil
}

// provisionBIOSAction: POST /painel/provisionamento/{id}/bios (acao: liberar ou padrao). Só o administrador, como em toda mudança na BIOS.
func (a *api) provisionBIOSAction(w http.ResponseWriter, r *http.Request, s panel.Session) {
	o, ok := a.provisionOrder(w, r)
	if !ok || !parseProvisionForm(w, r) {
		return
	}
	ctx := r.Context()
	act := r.PostFormValue("acao")
	id, back := o.MachineID, provisionPath(o.ID)
	if act == "padrao" {
		id, back = o.NewMachineID, reportPath(o.ID)
	}
	refuse := func(why string) {
		http.Redirect(w, r, back+"?"+url.Values{"erro": {why}}.Encode(), http.StatusSeeOther)
	}
	switch {
	case act != "liberar" && act != "padrao":
		http.Error(w, "ação desconhecida", http.StatusBadRequest)
		return
	case act == "liberar" && o.State != provision.Authorized && o.State != provision.Installing, act == "padrao" && o.State != provision.Installed:
		refuse("a ficha não está nessa fase")
		return
	case id == "":
		refuse("este computador não tem o agente")
		return
	}
	facts, err := a.biosFacts(ctx, id)
	if err != nil {
		a.internalError(w, r, "ler a BIOS", err)
		return
	}
	if facts.Firmware == nil || facts.Firmware.Settings == nil {
		refuse("a BIOS deste computador não informa as configurações")
		return
	}
	// A senha que ficou no registro de antes vem junto: sem ela, a placa recusa.
	inherited := false
	if act == "padrao" {
		switch err := a.inheritBIOS(r, s, id); {
		case err == nil:
			inherited = true
		case errors.Is(err, errBIOSEnvelope):
			refuse("a senha da BIOS do registro de antes não abre com a chave de guarda")
			return
		case !errors.Is(err, errBIOSNothing):
			a.internalError(w, r, "trazer a senha da BIOS", err)
			return
		}
	}
	blocker, active, err := a.biosConfigBlocker(ctx, id, facts)
	if err != nil {
		a.internalError(w, r, "conferir a BIOS", err)
		return
	}
	if blocker != "" {
		refuse("não dá para mudar a BIOS agora: " + blocker)
		return
	}
	var changes []biosconfig.Change
	if act == "liberar" {
		changes, _ = biosstd.OpenUSBBoot(facts.Firmware.Settings)
	} else {
		for _, g := range biosstd.Goals {
			if f := biosstd.Evaluate(g, facts.Firmware.Settings); f.State == biosstd.StateFix {
				changes = append(changes, f.Changes...)
			}
		}
	}
	if len(changes) == 0 && inherited {
		http.Redirect(w, r, back+"?feito=bios-senha", http.StatusSeeOther)
		return
	}
	if len(changes) == 0 {
		refuse("não há o que mudar na BIOS deste computador; se falta a senha, use a aba Hardware dele")
		return
	}
	jobID, err := a.issueBIOSSettings(ctx, id, facts, active, changes, s.Username)
	switch {
	case errors.Is(err, errBIOSEnvelope):
		refuse("a senha guardada não abre com a chave de guarda")
		return
	case errors.Is(err, jobs.ErrMachineUnavailable):
		refuse("o computador saiu do parque")
		return
	case err != nil:
		a.internalError(w, r, "criar o job da BIOS", err)
		return
	}
	var what []string
	for _, c := range changes {
		what = append(what, c.Name+" → "+c.Value)
	}
	source := "BIOS sem senha"
	if active != nil {
		source = fmt.Sprintf("senha da guarda #%d", active.ID)
	}
	a.audit(r, s, "bios.config.job", id, texto.Clip(fmt.Sprintf("job %d, %s; ficha de provisionamento %d (%s); %s", jobID, source, o.ID, act, strings.Join(what, "; ")), 1000))
	http.Redirect(w, r, back+"?feito=bios", http.StatusSeeOther)
}

// biosFixable: a entrega oferece o botão: há configuração fora do padrão que o patchd sabe mudar, ou a senha ficou no registro de antes.
func (a *api) biosFixable(ctx context.Context, id string) (bool, error) {
	if a.jobKey == nil {
		return false, nil
	}
	facts, err := a.biosFacts(ctx, id)
	if err != nil || facts.Outside != "" || facts.Firmware == nil || facts.Firmware.Settings == nil {
		return false, err
	}
	old, err := a.biosBefore(ctx, id)
	if err != nil || old != nil {
		return old != nil, err
	}
	blocker, _, err := a.biosConfigBlocker(ctx, id, facts)
	if err != nil || blocker != "" {
		return false, err
	}
	done, _, err := a.biosDone(ctx, id)
	if err != nil {
		return false, err
	}
	for _, g := range biosstd.Goals {
		if f := biosstd.Evaluate(g, facts.Firmware.Settings); f.State == biosstd.StateFix && !madeOf(done, f.Changes) {
			return true, nil
		}
	}
	return false, nil
}
