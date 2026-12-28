package provision

import (
	"slices"
	"time"
)

// Pace é quanto tempo os computadores levaram em cada parte do caminho, pela mediana: um que ficou esquecido na bancada não estraga a conta.
type Pace struct {
	Delivered int           // quantos foram entregues no período
	Approve   time.Duration // da ficha aberta à autorização
	Install   time.Duration // da autorização à volta
	Deliver   time.Duration // da volta à entrega
	Total     time.Duration
}

// PaceOf mede as fichas entregues a partir de since. Cada parte só conta as fichas que passaram por ela.
func PaceOf(orders []Order, since time.Time) (p Pace) {
	var approve, install, deliver, total []time.Duration
	for _, o := range orders {
		if o.State != Delivered || o.ClosedAt == nil || o.ClosedAt.Before(since) {
			continue
		}
		p.Delivered++
		total = append(total, o.ClosedAt.Sub(o.CreatedAt))
		if o.AuthorizedAt != nil {
			approve = append(approve, o.AuthorizedAt.Sub(o.CreatedAt))
			if o.InstalledAt != nil && o.InstalledAt.After(*o.AuthorizedAt) {
				install = append(install, o.InstalledAt.Sub(*o.AuthorizedAt))
			}
		}
		if o.InstalledAt != nil {
			deliver = append(deliver, o.ClosedAt.Sub(*o.InstalledAt))
		}
	}
	p.Approve, p.Install, p.Deliver, p.Total = median(approve), median(install), median(deliver), median(total)
	return p
}

func median(l []time.Duration) time.Duration {
	if len(l) == 0 {
		return 0
	}
	slices.Sort(l)
	if n := len(l) / 2; len(l)%2 == 0 {
		return (l[n-1] + l[n]) / 2
	} else {
		return l[n]
	}
}
