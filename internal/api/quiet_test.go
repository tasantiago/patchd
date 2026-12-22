package api_test

import (
	"context"
	"errors"
	"testing"

	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/protocol"
)

type capacidades struct {
	l   []string
	err error
}

func (c capacidades) MachineCapabilities(context.Context, string) ([]string, error) {
	return c.l, c.err
}

func TestQuietFor(t *testing.T) {
	sabe := capacidades{l: []string{protocol.CapabilityTryOpen, protocol.CapabilityQuiet}}
	for _, c := range []struct {
		valor string
		caps  capacidades
		quer  bool
	}{{"1", sabe, true}, {"0", sabe, false}, {"", sabe, false}, {"1", capacidades{l: []string{protocol.CapabilityTryOpen}}, false}, {"1", capacidades{}, false}} {
		if g, err := api.QuietFor(context.Background(), c.valor, c.caps, "m"); err != nil || g != c.quer {
			t.Errorf("%q %v: %v %v", c.valor, c.caps.l, g, err)
		}
	}
	if _, err := api.QuietFor(context.Background(), "1", capacidades{err: errors.New("banco")}, "m"); err == nil {
		t.Error("a falha do banco não vira não")
	}
}
