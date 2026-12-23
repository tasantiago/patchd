package sysproxy

import (
	"context"
	"net/url"
	"time"

	"github.com/tasantiago/patchd/internal/platform"
)

// For: o proxy para este endereço, como o macOS o guarda. nil: direto.
func For(ctx context.Context, u *url.URL) (*url.URL, error) {
	out, err := platform.ExecRunner{Timeout: 5 * time.Second}.Run(ctx, "/usr/sbin/scutil", "--proxy")
	if err != nil {
		return nil, nil // sem saber, o caminho direto é o mais comum
	}
	return scutil(string(out), u)
}
