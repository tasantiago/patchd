package thirdparty

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/choco"
	"github.com/tasantiago/patchd/internal/version"
)

// Client busca a versão de referência de cada fonte. Os endereços são campos para os testes
// (e para um espelho interno); o padrão são as fontes públicas.
type Client struct {
	HTTP        *http.Client
	UserAgent   string
	ChromeURL   string // https://versionhistory.googleapis.com
	FirefoxURL  string // o JSON de versões do Firefox
	GitHubURL   string // https://api.github.com
	HomebrewURL string // https://formulae.brew.sh
	// EvergreenURL: a API do Evergreen (evergreen-api.stealthpuppy.com), que exige um
	// User-Agent próprio; EndoflifeURL: a do endoflife.date.
	EvergreenURL string
	EndoflifeURL string
	ChocoURL     string // o repositório da comunidade do Chocolatey (choco.BaseURL)
}

// NewClient devolve um cliente para as fontes públicas.
func NewClient(userAgent string) *Client {
	return &Client{
		HTTP:         &http.Client{Timeout: 60 * time.Second},
		UserAgent:    userAgent,
		ChromeURL:    "https://versionhistory.googleapis.com",
		FirefoxURL:   "https://product-details.mozilla.org/1.0/firefox_versions.json",
		GitHubURL:    "https://api.github.com",
		HomebrewURL:  "https://formulae.brew.sh",
		EvergreenURL: "https://evergreen-api.stealthpuppy.com",
		EndoflifeURL: "https://endoflife.date",
		ChocoURL:     choco.BaseURL,
	}
}

// chromeMinFraction: a fração mínima do canal estável para a versão do Chrome valer como
// referência (abaixo disso, é liberação antecipada ou gradual).
const chromeMinFraction = 0.5

// maxBody limita o tamanho das respostas (a maior, a lista de versões do Firefox no
// winget, tem poucas centenas de KB).
const maxBody = 8 << 20

// Latest devolve a versão de referência de uma fonte, já normalizada.
func (c *Client) Latest(ctx context.Context, s Source) (string, error) {
	var versions []string
	switch s.Type {
	case SourceChrome:
		// As liberações do canal estável que o Google serve agora (sem fim), com a fração do
		// parque que recebe cada uma. A lista de versões do canal (/versions) inclui as da
		// liberação antecipada (0,5%) e as que nunca saíram (0%): não servem de referência,
		// porque o instalador público ainda entrega a anterior. Vale a mais nova servida a ao
		// menos metade do parque, ou a que o Google marca como fixável (a estável de todos).
		var v struct {
			Releases []struct {
				Version  string  `json:"version"`
				Fraction float64 `json:"fraction"`
				Pinnable bool    `json:"pinnable"`
			} `json:"releases"`
		}
		u := fmt.Sprintf("%s/v1/chrome/platforms/%s/channels/stable/versions/all/releases?filter=endtime=none", c.ChromeURL, url.PathEscape(s.ID))
		if err := c.getJSON(ctx, u, &v); err != nil {
			return "", err
		}
		for _, x := range v.Releases {
			if x.Fraction >= chromeMinFraction || x.Pinnable {
				versions = append(versions, x.Version)
			}
		}
		if len(versions) == 0 {
			return "", fmt.Errorf("%s: nenhuma liberação servida à maior parte do canal estável", s)
		}
	case SourceFirefox:
		var v map[string]string
		if err := c.getJSON(ctx, c.FirefoxURL, &v); err != nil {
			return "", err
		}
		if v[s.ID] == "" {
			return "", fmt.Errorf("firefox: a chave %s não está no JSON de versões", s.ID)
		}
		versions = []string{v[s.ID]}
	case SourceWinget:
		// O caminho do pacote é o identificador com os pontos virando pastas, sob a inicial
		// do fabricante: 7zip.7zip → manifests/7/7zip/7zip. Cada pasta numerada é uma versão;
		// as outras são pacotes vizinhos (Beta, ESR, os idiomas do Firefox).
		parts := strings.Split(s.ID, ".")
		if parts[0] == "" {
			return "", fmt.Errorf("winget: identificador %q inválido", s.ID)
		}
		for i, p := range parts {
			parts[i] = url.PathEscape(p)
		}
		u := fmt.Sprintf("%s/repos/microsoft/winget-pkgs/contents/manifests/%s/%s",
			c.GitHubURL, strings.ToLower(parts[0][:1]), strings.Join(parts, "/"))
		var dirs []struct {
			Name string `json:"name"`
			Type string `json:"type"`
		}
		if err := c.getJSON(ctx, u, &dirs); err != nil {
			return "", err
		}
		for _, d := range dirs {
			if d.Type == "dir" && d.Name != "" && d.Name[0] >= '0' && d.Name[0] <= '9' {
				versions = append(versions, d.Name)
			}
		}
	case SourceHomebrew:
		var v struct {
			Version string `json:"version"`
		}
		if err := c.getJSON(ctx, fmt.Sprintf("%s/api/cask/%s.json", c.HomebrewURL, url.PathEscape(s.ID)), &v); err != nil {
			return "", err
		}
		// Alguns casks guardam "versão,build": vale a versão.
		ver, _, _ := strings.Cut(v.Version, ",")
		versions = []string{s.cut(ver)}
	case SourceEvergreen:
		var raw json.RawMessage
		if err := c.getJSON(ctx, fmt.Sprintf("%s/app/%s", c.EvergreenURL, url.PathEscape(s.ID)), &raw); err != nil {
			return "", err
		}
		rows, err := evergreenRows(raw)
		if err != nil {
			return "", err
		}
		versions = evergreenVersions(rows, s.Filter)
		if len(versions) == 0 {
			return "", fmt.Errorf("%s: nenhuma das %d linhas passa no filtro", s, len(rows))
		}
	case SourceChocolatey:
		// O pacote mais novo (só baixa o link: alguns KB); a versão sem a data da correção.
		p, err := choco.Fetch(ctx, c.HTTP, c.ChocoURL, s.ID, "", c.UserAgent)
		if err != nil {
			return "", err
		}
		versions = []string{choco.ProgramVersion(p.Version)}
	default:
		return "", fmt.Errorf("fonte %q desconhecida", s.Type)
	}
	return newest(s, versions)
}

// newest devolve a maior versão comparável da lista.
func newest(s Source, versions []string) (string, error) {
	best := ""
	for _, raw := range versions {
		v, ok := Normalize(raw)
		if !ok {
			continue
		}
		if best == "" {
			best = v
		} else if c, err := version.CompareDotted(v, best); err == nil && c > 0 {
			best = v
		}
	}
	if best == "" {
		return "", fmt.Errorf("%s: nenhuma versão comparável na resposta (%d itens)", s, len(versions))
	}
	return best, nil
}

// notThere: a fonte respondeu que aquilo não existe (HTTP 404).
type notThere string

func (e notThere) Error() string { return string(e) }

func (c *Client) getJSON(ctx context.Context, u string, v any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", c.UserAgent) // o GitHub recusa pedidos sem User-Agent
	req.Header.Set("Accept", "application/json")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		msg := fmt.Sprintf("%s: HTTP %d", u, resp.StatusCode)
		if resp.StatusCode == http.StatusForbidden && strings.Contains(u, "api.github.com") {
			msg += " (a API do GitHub aceita 60 pedidos por hora sem autenticação)"
		}
		if resp.StatusCode == http.StatusNotFound {
			return notThere(msg)
		}
		return fmt.Errorf("%s", msg)
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxBody)).Decode(v); err != nil {
		return fmt.Errorf("%s: resposta ilegível: %w", u, err)
	}
	return nil
}
