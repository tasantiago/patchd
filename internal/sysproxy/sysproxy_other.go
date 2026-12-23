//go:build !windows && !darwin

package sysproxy

import (
	"context"
	"net/http"
	"net/url"
)

// For: o proxy das variáveis de ambiente da sessão (http_proxy, https_proxy, no_proxy). nil: direto.
func For(_ context.Context, u *url.URL) (*url.URL, error) {
	p, err := http.ProxyFromEnvironment(&http.Request{URL: u})
	if err != nil || p == nil {
		return nil, nil
	}
	return parse(p.String()), nil
}
