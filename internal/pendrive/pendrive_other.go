//go:build !linux && !windows

package pendrive

import (
	"context"

	"github.com/tasantiago/patchd/internal/usbstore"
)

// read: aqui só se sabe quais estão ligados, e não onde.
func read(ctx context.Context) (s State) {
	l, err := usbstore.Attached(ctx)
	if err != nil {
		return s
	}
	s.Read = true
	for _, d := range l {
		s.Drives = append(s.Drives, Drive{Name: d.Name})
	}
	return s
}
