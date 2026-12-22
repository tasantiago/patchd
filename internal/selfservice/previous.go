package selfservice

import (
	"context"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
)

// O computador anterior (docs/computador-novo.md): quem recebe outro computador vê na loja os
// programas que tinha no de antes e ainda faltam neste. Nada se instala sozinho, e só aparece o que
// a loja já ofereceria.

const (
	previousShow    = 45 * 24 * time.Hour // quanto tempo o computador é "novo" para a pessoa
	previousMinDays = 5                   // dias de uso para o outro ter sido o computador dela
	previousGap     = 60 * 24 * time.Hour // e usado até pouco antes deste
)

// Previous escolhe o computador que a pessoa usava antes deste. ok=false: este já não é novo para
// ela, ou não houve outro que fosse dela. now e os dias em UTC.
func Previous(list []store.MachinePerson, machineID string, now time.Time) (store.MachinePerson, bool) {
	first := now // a primeira vez hoje: o check-in de hoje ainda não veio
	for _, m := range list {
		if m.MachineID == machineID {
			first = m.First
		}
	}
	if now.Sub(first) > previousShow {
		return store.MachinePerson{}, false
	}
	for _, m := range list { // do uso mais novo ao mais antigo
		// Era dela: usou por vários dias, e ninguém usou mais. E é de antes: ela já o tinha quando este
		// chegou, e o usou até pouco tempo.
		if m.MachineID != machineID && m.Days >= previousMinDays && m.Days == m.Top && m.First.Before(first) && first.Sub(m.Last) < previousGap {
			return m, true
		}
	}
	return store.MachinePerson{}, false
}

// FromPrevious monta a lista da loja, a partir do que ela já oferece aqui. nil: nada a mostrar.
func (s *Service) FromPrevious(ctx context.Context, machineID string, u protocol.SelfServiceUser, here []protocol.SelfServiceItem) (*protocol.SelfServicePrevious, error) {
	if !strings.Contains(u.Account, `\`) { // sem domínio, a mesma conta em dois computadores são duas pessoas
		return nil, nil
	}
	missing := map[string]bool{}
	for _, it := range here {
		if it.Action == protocol.SelfServiceInstall {
			missing[it.App] = true
		}
	}
	if len(missing) == 0 {
		return nil, nil
	}
	list, err := s.Store.MachinesOfAccount(ctx, u.Account)
	if err != nil {
		return nil, err
	}
	m, ok := Previous(list, machineID, s.Now().UTC())
	if !ok {
		return nil, nil
	}
	inv, found, err := s.Store.LatestInventory(ctx, m.MachineID)
	if err != nil || !found {
		return nil, err
	}
	items, err := s.items(ctx, m.MachineID, u)
	if err != nil {
		return nil, err
	}
	out := &protocol.SelfServicePrevious{Computer: inv.OS.Hostname, Last: m.Last}
	for _, it := range items {
		if it.Installed != "" && missing[it.AppID] {
			out.Apps = append(out.Apps, it.AppID)
		}
	}
	if len(out.Apps) == 0 {
		return nil, nil
	}
	return out, nil
}
