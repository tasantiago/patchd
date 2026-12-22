//go:build !windows

package sensor

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
)

func readLinuxAutostart(context.Context) ([]AutoEntry, string, error) {
	list, err := profiles()
	if err != nil {
		return nil, "", err
	}
	return linuxAutostart("/", list), "", nil
}

// macAutostart lê os LaunchDaemons e LaunchAgents instalados (os do macOS ficam em /System e não
// entram). O plutil, do próprio sistema, traduz o plist, que pode ser binário.
func macAutostart(run macRun, library string, profiles func() ([]Profile, error)) func(ctx context.Context) ([]AutoEntry, string, error) {
	return func(ctx context.Context) ([]AutoEntry, string, error) {
		list, err := profiles()
		if err != nil {
			return nil, "", err
		}
		type place struct {
			user, home, source, base string
			rel                      []string
		}
		places := []place{{"", "", autoDaemon, library, []string{"LaunchDaemons"}}, {"", "", autoAgent, library, []string{"LaunchAgents"}}}
		for _, p := range list {
			places = append(places, place{p.User, p.Home, autoAgent, p.Home, []string{"Library", "LaunchAgents"}})
		}
		var out []AutoEntry
		unread := 0
		for _, p := range places {
			files := autoFiles(p.base, p.rel...)
			names := make([]string, 0, len(files))
			for n := range files {
				if strings.HasSuffix(n, ".plist") {
					names = append(names, n)
				}
			}
			slices.Sort(names)
			for _, n := range names {
				path := filepath.Join(append([]string{p.base}, append(p.rel, n)...)...)
				b, code, err := run(ctx, "/usr/bin/plutil", "-convert", "json", "-r", "-o", "-", "--", path)
				if err != nil && ctx.Err() != nil {
					return nil, "", errors.New("prazo esgotado ao ler os itens de início")
				}
				var pl launchPlist
				if err != nil || code != 0 || json.Unmarshal(b, &pl) != nil {
					unread++
					out = append(out, AutoEntry{Name: strings.TrimSuffix(n, ".plist"), User: p.user, Home: p.home, Source: p.source})
					continue
				}
				out = append(out, pl.entry(strings.TrimSuffix(n, ".plist"), p.user, p.home, p.source))
			}
		}
		extra := "os itens de Início de Sessão dos Ajustes não entram"
		if unread > 0 {
			extra = fmt.Sprintf("%d arquivo(s) sem leitura; ", unread) + extra
		}
		return out, extra, nil
	}
}
