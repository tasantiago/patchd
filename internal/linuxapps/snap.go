// Package linuxapps lê o que o Linux tem de programa fora do gerenciador de pacotes, o Snap e o Flatpak, e o nome com que cada programa
// aparece no menu (docs/linux.md, "Programas"). Nada aqui muda o computador.
package linuxapps

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
	"time"
)

// SnapdSocket: por onde o snapd atende. A lista vem dele, e não do texto do comando snap, que muda de largura e de idioma.
const SnapdSocket = "/run/snapd.socket"

// maxSnapd: a resposta do snapd (uma lista de dezenas de programas).
const maxSnapd = 16 << 20

// Snap é um programa do Snap instalado, numa revisão.
type Snap struct {
	Name      string    `json:"name"`
	Title     string    `json:"title"`
	Version   string    `json:"version"`
	Revision  string    `json:"revision"`
	Type      string    `json:"type"`   // app, base, snapd, kernel, gadget
	Status    string    `json:"status"` // active (em uso), installed (guardada para voltar atrás)
	Size      int64     `json:"installed-size"`
	Installed time.Time `json:"install-date"`
	Publisher struct {
		Name     string `json:"display-name"`
		Username string `json:"username"`
	} `json:"publisher"`
	Apps []SnapApp `json:"apps"`
}

// SnapApp é um comando do programa.
type SnapApp struct {
	Name    string `json:"name"`
	Daemon  string `json:"daemon"`       // o serviço que ele deixa rodando
	Desktop string `json:"desktop-file"` // o que põe no menu
}

// Program: é um programa para alguém, e não uma peça dos outros. As peças (core24, gnome-46-2404, snapd) não têm comando nenhum, ou só um
// serviço (mesa-2404).
func (s Snap) Program() bool {
	return s.Type == "app" && slices.ContainsFunc(s.Apps, func(a SnapApp) bool { return a.Daemon == "" })
}

// Menu: o nome dele no menu, em português quando há; sem entrada no menu, o título da loja.
func (s Snap) Menu() string {
	for _, a := range s.Apps {
		if a.Desktop != "" {
			if n := fileMenuName(a.Desktop); n != "" {
				return n
			}
		}
	}
	return s.Title
}

// Active: é a revisão em uso.
func (s Snap) Active() bool { return s.Status == "active" }

// Snapd fala com o serviço do Snap.
type Snapd struct{ Socket string }

// Present: o computador tem o Snap.
func (d Snapd) Present() bool {
	fi, err := os.Stat(d.Socket)
	return err == nil && fi.Mode()&os.ModeSocket != 0
}

// List lista os programas do Snap; all: também as revisões guardadas.
func (d Snapd) List(ctx context.Context, all bool) ([]Snap, error) {
	path := "/v2/snaps"
	if all {
		path += "?select=all"
	}
	list, err := d.get(ctx, path)
	if err != nil {
		return nil, err
	}
	slices.SortFunc(list, func(a, b Snap) int { return strings.Compare(a.Name+"\x00"+a.Status, b.Name+"\x00"+b.Status) })
	return list, nil
}

// Outdated: os que têm versão nova na loja. Pergunta à loja: precisa de rede.
func (d Snapd) Outdated(ctx context.Context) ([]Snap, error) {
	return d.get(ctx, "/v2/find?"+url.Values{"select": {"refresh"}}.Encode())
}

func (d Snapd) get(ctx context.Context, path string) ([]Snap, error) {
	c := http.Client{Transport: &http.Transport{DisableKeepAlives: true, DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		var dialer net.Dialer
		return dialer.DialContext(ctx, "unix", d.Socket)
	}}}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://localhost"+path, nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.Do(req)
	if err != nil {
		return nil, fmt.Errorf("snapd: %w", err)
	}
	defer resp.Body.Close()
	return parseSnapd(io.LimitReader(resp.Body, maxSnapd))
}

// parseSnapd lê a resposta: o resultado é a lista, ou o erro que o snapd deu.
func parseSnapd(r io.Reader) ([]Snap, error) {
	var v struct {
		Type   string          `json:"type"`
		Result json.RawMessage `json:"result"`
	}
	if err := json.NewDecoder(r).Decode(&v); err != nil {
		return nil, fmt.Errorf("snapd: resposta ilegível: %w", err)
	}
	if v.Type == "error" {
		var e struct {
			Message string `json:"message"`
			Kind    string `json:"kind"`
		}
		_ = json.Unmarshal(v.Result, &e)
		if e.Kind == "snap-not-found" || strings.Contains(e.Message, "no snaps installed") {
			return nil, nil
		}
		return nil, errors.New("snapd: " + e.Message)
	}
	var out []Snap
	if err := json.Unmarshal(v.Result, &out); err != nil {
		return nil, fmt.Errorf("snapd: lista ilegível: %w", err)
	}
	return out, nil
}
