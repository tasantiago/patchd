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
	if err != nil || !slices.Contains(intoDelays, delay) || intoScreens[screen] == "" {
		fail("parar-form")
		return
	}
	if a.jobKey == nil {
		fail("sem-chave")
		return
	}
	c, err := a.rebootInto(r.Context(), id)
	if err != nil {
		a.internalError(w, r, "ler o que a máquina sabe fazer", err)
		return
	}
	switch {
	case c == nil || c.Missing != "":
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
	a.audit(r, s, "job.criar", id, fmt.Sprintf("job %d · %s e %s · aviso %d min · sessões ativas %d", rec.ID, typeLabel(rec.Type), intoScreens[screen], delay, c.Active))
	http.Redirect(w, r, biosConfigBack(id, fmt.Sprintf("parar=%s&job=%d", screen, rec.ID)), http.StatusSeeOther)
}
