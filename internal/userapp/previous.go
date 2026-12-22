package userapp

import (
	"slices"

	"github.com/tasantiago/patchd/internal/protocol"
)

// previousView: "Do seu computador anterior", na loja (docs/computador-novo.md).
type previousView struct {
	Computer, Last string
	Items          []Item
}

// previousView escolhe, entre o que a loja já oferece instalar, o que a pessoa tinha no outro. nil:
// nada a mostrar.
func (a *App) previousView(c *protocol.SelfServiceCatalog, install []Item) *previousView {
	if c == nil || c.Previous == nil {
		return nil
	}
	v := &previousView{Computer: c.Previous.Computer, Last: c.Previous.Last.Format("02/01/2006")} // um dia, sem fuso
	for _, it := range install {
		if slices.Contains(c.Previous.Apps, it.App) {
			v.Items = append(v.Items, it)
		}
	}
	if len(v.Items) == 0 {
		return nil
	}
	return v
}
