package thirdparty

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"

	"github.com/tasantiago/patchd/internal/version"
)

// Programas de Mac incluídos pelo painel (Macs › Programas › Incluir outro programa): o Installomator sabe instalar, o Homebrew sabe
// qual é a versão mais nova, e um Mac da instituição já tem o programa. É por esse Mac que se sabe o nome com que ele aparece no
// inventário e quantas partes da versão ele mostra: ninguém escreve expressão nenhuma.

// Cask é um programa no Homebrew.
type Cask struct {
	Token, Name, Version string
	Apps                 []string // os aplicativos que ele põe no Mac ("Figma.app"); vazio quando instala um pacote
	Retired              bool     // o Homebrew parou de acompanhar o programa
}

// ErrNoCask: não há programa com esse nome no Homebrew.
var ErrNoCask = errors.New("não há programa com esse nome no Homebrew")

// caskToken: o nome de um cask (visual-studio-code, logi-options+, firefox@esr).
var caskToken = regexp.MustCompile(`^[a-z0-9][a-z0-9@+._-]{0,79}$`)

// ValidCask confere o nome de um cask.
func ValidCask(token string) bool { return caskToken.MatchString(token) }

// Cask lê um programa do Homebrew.
func (c *Client) Cask(ctx context.Context, token string) (Cask, error) {
	if !ValidCask(token) {
		return Cask{}, fmt.Errorf("o nome %q não é de um cask do Homebrew (ex.: visual-studio-code)", token)
	}
	var v struct {
		Token      string           `json:"token"`
		Names      []string         `json:"name"`
		Version    string           `json:"version"`
		Artifacts  []map[string]any `json:"artifacts"`
		Deprecated bool             `json:"deprecated"`
		Disabled   bool             `json:"disabled"`
	}
	err := c.getJSON(ctx, fmt.Sprintf("%s/api/cask/%s.json", c.HomebrewURL, url.PathEscape(token)), &v)
	var none notThere
	if errors.As(err, &none) {
		return Cask{}, ErrNoCask
	}
	if err != nil {
		return Cask{}, err
	}
	out := Cask{Token: cmp.Or(v.Token, token), Version: v.Version, Retired: v.Deprecated || v.Disabled}
	if len(v.Names) > 0 {
		out.Name = v.Names[0]
	}
	for _, a := range v.Artifacts {
		list, _ := a["app"].([]any)
		for _, x := range list {
			if s, ok := x.(string); ok {
				out.Apps = append(out.Apps, s)
			}
		}
	}
	return out, nil
}

// Installs: o cask põe este aplicativo no Mac.
func (c Cask) Installs(app string) bool {
	return slices.ContainsFunc(c.Apps, func(x string) bool { return strings.EqualFold(strings.TrimSuffix(x, ".app"), app) })
}

// CaskTokens: os nomes prováveis de um aplicativo no Homebrew, o mais provável primeiro. O Homebrew os forma do nome do aplicativo
// ("GitHub Desktop" → github-desktop), às vezes com -app no fim quando já existe uma ferramenta com aquele nome.
func CaskTokens(app, label string) []string {
	var name strings.Builder
	for _, r := range strings.ToLower(app) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '+', r == '@':
			name.WriteRune(r)
		case r == ' ', r == '-', r == '_':
			name.WriteByte('-')
		}
	}
	token := strings.Trim(strings.Join(strings.FieldsFunc(name.String(), func(r rune) bool { return r == '-' }), "-"), "-")
	var out []string
	for _, t := range []string{token, label, token + "-app", strings.ReplaceAll(token, "-", "")} {
		if ValidCask(t) && !slices.Contains(out, t) {
			out = append(out, t)
		}
	}
	return out
}

// MacParts diz quantas partes da versão do Homebrew comparar com a que os Macs mostram (0: todas), e a versão que fica valendo.
// installed são as versões vistas nos Macs. O erro diz por que as duas não se comparam: incluído mesmo assim, o programa apareceria
// desatualizado para sempre, ou nunca.
func MacParts(installed []string, latest string) (parts int, ref string, err error) {
	latest, _, _ = strings.Cut(latest, ",") // "versão,build": vale a versão
	shown, newest := 0, ""
	for _, v := range installed {
		n, ok := Normalize(v)
		if !ok {
			continue
		}
		shown = max(shown, strings.Count(n, ".")+1)
		if newest == "" || version.CompareDigits(n, newest) > 0 {
			newest = n
		}
	}
	if shown == 0 {
		return 0, "", fmt.Errorf("a versão que os Macs mostram (%s) não é um número que se compare", strings.Join(installed, ", "))
	}
	whole, readable := Normalize(latest)
	if !readable || strings.Count(whole, ".")+1 > shown {
		if parts = min(shown, 4); shown > 4 {
			return 0, "", fmt.Errorf("a versão do Homebrew (%s) não é um número que se compare", latest)
		}
	}
	ref, ok := Normalize(Source{Type: SourceHomebrew, Parts: parts}.cut(latest))
	if !ok {
		return 0, "", fmt.Errorf("a versão do Homebrew (%s) não é um número que se compare", latest)
	}
	// O Brave mostra 159.1.101.68, e o Homebrew publica 1.101.68: o começo diferente para mais não é um Mac adiantado, é outra conta.
	mac, _, _ := strings.Cut(newest, ".")
	brew, _, _ := strings.Cut(ref, ".")
	if version.CompareDigits(mac, brew) > 0 {
		return 0, "", fmt.Errorf("os Macs mostram %s, e o Homebrew publica %s: as duas numerações são diferentes", newest, ref)
	}
	return parts, ref, nil
}

// MacInput é o programa de Mac a incluir.
type MacInput struct {
	Name  string // o nome no painel e na Central
	App   string // como aparece no inventário dos Macs
	Label string // o rótulo do Installomator
	Cask  string // o nome no Homebrew, de onde vem a versão
	Parts int    // MacParts
}

// BuildMac monta e confere a regra (a mesma conferência das do manifesto).
func BuildMac(in MacInput) (App, error) {
	if err := cmp.Or(oneLine("o nome", in.Name, 80, true), oneLine("o nome no Mac", in.App, 160, true)); err != nil {
		return App{}, err
	}
	if !ValidCask(in.Cask) {
		return App{}, fmt.Errorf("o nome %q não é de um cask do Homebrew (ex.: visual-studio-code)", in.Cask)
	}
	id := CustomID(in.Name)
	if !customIDPattern.MatchString(id) {
		return App{}, errors.New("o nome não dá um identificador válido: use letras e números")
	}
	m, err := ParseCustom([]App{{ID: id, OS: "macos", Name: in.Name, Category: CategoryFeed, Match: "^" + regexp.QuoteMeta(in.App) + "$",
		Source: &Source{Type: SourceHomebrew, ID: in.Cask, Parts: in.Parts}, Install: &Install{Installomator: in.Label}}})
	if err != nil {
		return App{}, err
	}
	return m.Apps[0], nil
}

// ForMac: a regra de um programa de Mac, instalado pelo Installomator.
func (a App) ForMac() bool {
	return a.OS == "macos" && a.Install != nil && a.Install.Installomator != ""
}
