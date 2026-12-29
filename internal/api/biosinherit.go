package api

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"

	"github.com/tasantiago/patchd/internal/biospw"
	"github.com/tasantiago/patchd/internal/identity"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/store"
)

// A senha da BIOS de um computador formatado (docs/bios-senha.md, seção 13). A placa continua com a senha; o que muda é o registro no patchd, e a guarda é por
// registro. Trazer a senha do registro de antes é um ato do administrador, com trilha: o que um computador diz de si, ao se registrar, não basta para isso.

// biosLegacyRecord é a senha em uso, na guarda do registro de antes do mesmo computador.
type biosLegacyRecord struct {
	From, Name string
	Guard      store.BIOSPassword
}

// biosBefore procura a senha em uso num registro anterior do mesmo equipamento: o que foi mesclado a este, ou o da ficha de provisionamento dele. A série tem de
// ser a mesma nos dois. nil: este registro já tem a dele, ou não há outra.
func (a *api) biosBefore(ctx context.Context, id string) (*biosLegacyRecord, error) {
	if a.escrow == nil {
		return nil, nil
	}
	own, err := a.store.BIOSPasswords(ctx, id)
	if err != nil {
		return nil, err
	}
	if slices.ContainsFunc(own, func(b store.BIOSPassword) bool { return biosLive(b.State) }) {
		return nil, nil
	}
	members, err := a.store.MachineMergeMembers(ctx, id)
	if err != nil {
		return nil, err
	}
	var from []string
	for _, m := range members {
		if m.TargetID == id && m.SourceID != id {
			from = append(from, m.SourceID)
		}
	}
	orders, err := a.store.ProvisionOrders(ctx, store.ProvisionFilter{MachineID: id, Limit: 20})
	if err != nil {
		return nil, err
	}
	for _, o := range orders {
		if o.NewMachineID == id && o.MachineID != "" && o.MachineID != id && !slices.Contains(from, o.MachineID) {
			from = append(from, o.MachineID)
		}
	}
	if len(from) == 0 {
		return nil, nil
	}
	serial := func(id string) (string, string, error) {
		inv, ok, err := a.store.LatestInventory(ctx, id)
		if err != nil || !ok || inv.Hardware == nil {
			return "", inv.OS.Hostname, err
		}
		s, valid := identity.NormalizeSerial(inv.Hardware.SerialNumber)
		if !valid {
			s = ""
		}
		return s, inv.OS.Hostname, nil
	}
	mine, _, err := serial(id)
	if err != nil || mine == "" {
		return nil, err
	}
	// A BIOS está sem senha: a do registro de antes não abre mais nada, e trazê-la faria a guarda dizer que vale.
	if inv, ok, err := a.store.LatestInventory(ctx, id); err != nil || ok && inv.Hardware != nil && inv.Hardware.Firmware != nil && inv.Hardware.Firmware.AdminPassword != nil && !*inv.Hardware.Firmware.AdminPassword {
		return nil, err
	}
	var best *biosLegacyRecord
	for _, old := range from {
		s, name, err := serial(old)
		if err != nil {
			return nil, err
		}
		if s != mine {
			continue
		}
		list, err := a.store.BIOSPasswords(ctx, old)
		if err != nil {
			return nil, err
		}
		for _, b := range list {
			// Uma incerta no registro de antes: ninguém sabe qual vale. Quem decide é a pessoa, lá.
			if b.State == store.BIOSUncertain {
				return nil, nil
			}
			if b.State == store.BIOSActive && b.EscrowKeyID == a.escrow.id && (best == nil || b.UpdatedAt.After(best.Guard.UpdatedAt)) {
				best = &biosLegacyRecord{From: old, Name: cmp.Or(name, short(old)), Guard: b}
			}
		}
	}
	return best, nil
}

func biosLive(state string) bool {
	return state == store.BIOSActive || state == store.BIOSPending || state == store.BIOSUncertain
}

var errBIOSNothing = errors.New("não há senha da BIOS num registro anterior deste computador")

// inheritBIOS copia a senha em uso do registro de antes para este, fechada de novo para ele. O registro antigo fica como está: é a história.
func (a *api) inheritBIOS(r *http.Request, s panel.Session, id string) error {
	ctx := r.Context()
	old, err := a.biosBefore(ctx, id)
	if err != nil {
		return err
	}
	if old == nil {
		return errBIOSNothing
	}
	pw, err := biospw.Open(a.escrow.priv, old.From, old.Guard.Escrow)
	if err != nil {
		return errBIOSEnvelope
	}
	sealed, err := biospw.Seal(a.escrow.pub, id, pw)
	if err != nil {
		return err
	}
	now := a.now()
	b, ok, err := a.store.InheritBIOSPassword(ctx, store.BIOSPassword{MachineID: id, Escrow: sealed, EscrowKeyID: a.escrow.id, CreatedAt: now, CreatedBy: s.Username,
		Result: fmt.Sprintf("veio do registro de antes (%s), guarda #%d", short(old.From), old.Guard.ID)})
	if err != nil {
		return err
	}
	if !ok {
		return errBIOSNothing
	}
	a.logger.Warn("senha da BIOS trazida do registro anterior", "machine_id", id, "de", old.From, "guarda", b.ID, "username", s.Username, "request_id", RequestID(ctx))
	a.audit(r, s, "bios.senha.herdar", id, fmt.Sprintf("guarda #%d, trazida do registro %s (guarda #%d), da mesma série", b.ID, old.From, old.Guard.ID))
	return nil
}

// inheritBIOSAction: POST /painel/maquinas/{id}/bios/herdar.
func (a *api) inheritBIOSAction(w http.ResponseWriter, r *http.Request, s panel.Session) {
	id := r.PathValue("id")
	if !machineIDPattern.MatchString(id) {
		http.NotFound(w, r)
		return
	}
	q := "bios-config=herdada"
	switch err := a.inheritBIOS(r, s, id); {
	case errors.Is(err, errBIOSNothing):
		q = "bios-config-erro=herdar"
	case errors.Is(err, errBIOSEnvelope):
		q = "bios-config-erro=envelope"
	case errors.Is(err, store.ErrNoMachine):
		http.NotFound(w, r)
		return
	case err != nil:
		a.internalError(w, r, "trazer a senha da BIOS", err)
		return
	}
	http.Redirect(w, r, biosConfigBack(id, q), http.StatusSeeOther)
}
