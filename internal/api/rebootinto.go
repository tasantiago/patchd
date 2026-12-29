package api

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/protocol"
)

// Reiniciar e parar na tela da BIOS, sem ninguém procurar a tecla (docs/bios-config.md, seção 11). É para quem está na frente do computador: até alguém sair da tela, ele fica fora da rede.

// intoTTL: quem pediu está na frente do computador; um pedido esquecido não pode pará-lo horas depois.
const intoTTL = 20 * time.Minute

// intoDelays: o aviso, em minutos. Começa no menor que o job aceita.
var intoDelays = []int{2, 5, 15, 30}

var intoScreens = map[string]string{jobs.RebootIntoBIOS: "para na tela da BIOS"}

// intoCard é o cartão da aba BIOS.
type intoCard struct {
	Missing   string // por que não dá, quando o sistema daria
	Windows   bool
	Active    int // sessões ativas: o pedido confirma que a pessoa sabe
	Delays    []int
	BitLocker bool
}

// rebootInto diz se esta máquina sabe parar na BIOS. nil: nada a mostrar (Mac, modo antigo, inventário por chegar).
func (a *api) rebootInto(ctx context.Context, id string) (*intoCard, error) {
	inv, found, err := a.store.LatestInventory(ctx, id)
	if err != nil || !found {
		return nil, err
	}
	// Em modo antigo, a placa não recebe recado.
	uefi := inv.Hardware != nil && inv.Hardware.Firmware != nil && inv.Hardware.Firmware.Mode == protocol.FirmwareUEFI
	if !uefi || inv.OS.Family != "windows" && inv.OS.Family != "linux" {
		return nil, nil
	}
	c := &intoCard{Delays: intoDelays, Windows: inv.OS.Family == "windows"}
	caps, err := a.store.MachineCapabilities(ctx, id)
	if err != nil {
		return nil, err
	}
	if !slices.Contains(caps, protocol.CapabilityRestartInto) {
		c.Missing = "o agente desta máquina ainda não sabe fazer isso: atualize-o"
		if inv.OS.Family == "linux" {
			c.Missing = "o agente é antigo, ou a placa desta máquina não aceita o pedido"
		}
	}
	h, found, err := a.store.HostState(ctx, id)
	if err != nil {
		return nil, err
	}
	if found && h.State != nil {
		c.Active = activeSessions(h.State.Users)
	}
	if c.BitLocker, err = a.fileVaultOn(ctx, id); err != nil {
		return nil, err
	}
	return c, nil
}

func (a *api) rebootIntoAction(w http.ResponseWriter, r *http.Request, s panel.Session) {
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
	fail := func(q string) { http.Redirect(w, r, biosConfigBack(id, "erro="+q), http.StatusSeeOther) }
	delay, err := strconv.Atoi(r.PostFormValue("aviso"))
	screen := r.PostFormValue("tela")
	target, next := jobs.BootTarget(screen)
	label := intoScreens[screen]
	if err != nil || !slices.Contains(intoDelays, delay) || label == "" && !next {
		fail("parar-form")
		return
	}
	if a.jobKey == nil {
		fail("sem-chave")
		return
	}
	missing, active, done := false, 0, screen
	if next { // iniciar, só desta vez, por outra entrada (docs/bios-inicializacao.md)
		c, err := a.bootView(r.Context(), id, true)
		if err != nil {
			a.internalError(w, r, "ler a ordem de inicialização", err)
			return
		}
		i := -1
		if c != nil {
			i, active = slices.IndexFunc(c.Next, func(e bootRow) bool { return e.Ref == target || e.Kind == target }), c.Active
		}
		if missing = i < 0 || !c.Able; !missing {
			label, done = "inicia uma vez por "+c.Next[i].Name+" ("+c.Next[i].KindLabel+")", "partida"
		}
	} else {
		c, err := a.rebootInto(r.Context(), id)
		if err != nil {
			a.internalError(w, r, "ler o que a máquina sabe fazer", err)
			return
		}
		if missing = c == nil || c.Missing != ""; !missing {
			active = c.Active
		}
	}
	switch {
	case missing:
		fail("parar-nao-da")
		return
	case r.PostFormValue("ciente") != "1":
		fail("parar-ciente")
		return
	}
	open, err := a.openJob(r.Context(), id, jobs.TypeReboot)
	if err != nil {
		a.internalError(w, r, "procurar job em aberto", err)
		return
	}
	if open > 0 {
		fail(fmt.Sprintf("reinicio-aberto&job=%d", open))
		return
	}
	params, err := jobs.RebootIntoParamsJSON(time.Duration(delay)*time.Minute, screen)
	if err != nil {
		a.internalError(w, r, "montar o reinício", err)
		return
	}
	rec, err := jobs.Issue(r.Context(), a.store, a.jobKey, jobs.Request{MachineID: id, Type: jobs.TypeReboot, TTL: intoTTL, By: s.Username, Params: params}, a.now())
	if err != nil {
		a.internalError(w, r, "criar job", err)
		return
	}
	a.audit(r, s, "job.criar", id, fmt.Sprintf("job %d · %s e %s · aviso %d min · sessões ativas %d", rec.ID, typeLabel(rec.Type), label, delay, active))
	http.Redirect(w, r, biosConfigBack(id, fmt.Sprintf("parar=%s&job=%d", done, rec.ID)), http.StatusSeeOther)
}
