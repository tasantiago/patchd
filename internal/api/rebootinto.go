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

// Reiniciar e parar numa tela (docs/bios-config.md, seção 11): a da BIOS, sem ninguém procurar a tecla, ou as opções de inicialização do Windows, onde
// se escolhe o pen drive ou a rede. É para quem está na frente do computador: até alguém sair da tela, ele fica fora da rede.

// intoTTL: quem pediu está na frente do computador; um pedido esquecido não pode pará-lo horas depois.
const intoTTL = 20 * time.Minute

// intoDelays: o aviso, em minutos. Começa no menor que o job aceita.
var intoDelays = []int{2, 5, 15, 30}

var intoScreens = map[string]string{jobs.RebootIntoBIOS: "para na tela da BIOS", jobs.RebootIntoOptions: "para nas opções de inicialização"}

// intoCard é o cartão da aba BIOS.
type intoCard struct {
	BIOS, Options bool
	Missing       string // por que não dá, quando o sistema daria
	Active        int    // sessões ativas: o pedido confirma que a pessoa sabe
	Asleep        bool   // sem contato agora
	Delays        []int
	BitLocker     bool
}

// rebootInto diz o que esta máquina sabe fazer. nil: nada a mostrar (Mac, inventário por chegar).
func (a *api) rebootInto(ctx context.Context, id string) (*intoCard, error) {
	inv, found, err := a.store.LatestInventory(ctx, id)
	if err != nil || !found {
		return nil, err
	}
	uefi := inv.Hardware != nil && inv.Hardware.Firmware != nil && inv.Hardware.Firmware.Mode == protocol.FirmwareUEFI
	c := &intoCard{Delays: intoDelays}
	switch inv.OS.Family {
	case "windows":
		c.BIOS, c.Options = uefi, true
	case "linux":
		if !uefi {
			return nil, nil
		}
		c.BIOS = true
	default:
		return nil, nil
	}
	caps, err := a.store.MachineCapabilities(ctx, id)
	if err != nil {
		return nil, err
	}
	if !slices.Contains(caps, protocol.CapabilityRestartInto) {
		c.BIOS, c.Options = false, false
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
	case c == nil || (screen == jobs.RebootIntoBIOS && !c.BIOS) || (screen == jobs.RebootIntoOptions && !c.Options):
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
