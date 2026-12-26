package linuxapps

import (
	"cmp"
	"context"
	"encoding/xml"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/tasantiago/patchd/internal/platform"
)

// FlatpakPath: o comando do Flatpak.
const FlatpakPath = "/usr/bin/flatpak"

// Flatpak é um programa do Flatpak instalado.
type Flatpak struct {
	ID      string // org.gnome.Calculator
	Name    string // Calculator
	Title   string // no menu, em português quando há: Calculadora
	Version string // vazia: o programa não informa
	Branch  string // stable
	Arch    string
	Origin  string // o repositório de onde veio: flathub
	User    string // de quem é a instalação; vazio: do computador inteiro
}

// flatpakID: o nome de um programa do Flatpak (três partes ou mais, com pontos).
var flatpakID = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_-]*(\.[A-Za-z0-9_-]+){2,}$`)

// ValidFlatpakID confere o nome de um programa do Flatpak.
func ValidFlatpakID(id string) bool { return len(id) <= 255 && flatpakID.MatchString(id) }

// Runner é o do agente (platform.Runner).
type Runner interface {
	Run(ctx context.Context, name string, args ...string) ([]byte, error)
}

var flatpakColumns = []string{"application", "name", "version", "branch", "arch", "origin"}

// FlatpakMenu: os programas do Flatpak que estão no menu de todos.
const FlatpakMenu = "/var/lib/flatpak/exports/share/applications"

// parseFlatpaks lê as colunas separadas por tabulação. O Flatpak antigo escreve o cabeçalho; o novo, só num terminal.
func parseFlatpaks(s string) []Flatpak {
	var list []Flatpak
	for _, line := range strings.Split(s, "\n") {
		f := strings.Split(line, "\t")
		if len(f) != len(flatpakColumns) || !ValidFlatpakID(strings.TrimSpace(f[0])) {
			continue
		}
		for i := range f {
			f[i] = strings.TrimSpace(f[i])
		}
		a := Flatpak{ID: f[0], Name: f[1], Version: f[2], Branch: f[3], Arch: f[4], Origin: f[5]}
		if a.Name == "" {
			a.Name = a.ID
		}
		list = append(list, a)
	}
	return list
}

// userFlatpaks: onde ficam os programas que a própria pessoa instalou, na pasta dela.
const userFlatpaks = ".local/share/flatpak/app"

// maxMetainfo: o que se lê da ficha de um programa. maxMetainfos: das de todos os de uma pessoa, que pode ter posto lá o que quisesse.
const maxMetainfo, maxMetainfos = 4 << 20, 64 << 20

// UserFlatpaks lê os programas do Flatpak da pasta de uma pessoa. Pelos arquivos, sem rodar nada: o comando, como root, criaria pastas do
// root na casa dela.
func UserFlatpaks(home, user string) []Flatpak {
	root, err := os.OpenRoot(home) // a pessoa manda na pasta: um atalho não leva a leitura para fora dela
	if err != nil {
		return nil
	}
	defer root.Close()
	dir, err := platform.OpenDirIn(root, userFlatpaks)
	if err != nil {
		return nil
	}
	defer dir.Close()
	names, err := dir.Readdirnames(500)
	if err != nil {
		return nil
	}
	slices.Sort(names)
	left := int64(maxMetainfos)
	var out []Flatpak
	for _, id := range names {
		if !ValidFlatpakID(id) {
			continue
		}
		a := Flatpak{ID: id, Name: id, User: user}
		base := filepath.Join(userFlatpaks, id, "current/active/files/share")
		found := false
		for _, p := range []string{"metainfo/" + id + ".metainfo.xml", "metainfo/" + id + ".appdata.xml", "appdata/" + id + ".appdata.xml", "appdata/" + id + ".metainfo.xml"} {
			f, err := platform.OpenPlainIn(root, filepath.Join(base, p)) // um cano no lugar da ficha não prende o agente
			if err != nil {
				continue
			}
			in := &io.LimitedReader{R: f, N: min(maxMetainfo, left)}
			before := in.N
			name, version := parseMetainfo(in)
			left -= before - in.N
			_ = f.Close()
			if name != "" {
				a.Name = name
			}
			a.Version, found = version, true
			break
		}
		if _, err := root.Lstat(filepath.Join(userFlatpaks, id, "current")); err != nil && !found {
			continue // a pasta que sobrou de um programa removido
		}
		a.Title = a.Name
		if f, err := platform.OpenPlainIn(root, filepath.Join(userFlatpaks, id, "current/active/export/share/applications", id+".desktop")); err == nil {
			a.Title = cmp.Or(readMenuName(f), a.Name)
			_ = f.Close()
		}
		out = append(out, a)
	}
	return out
}

// parseMetainfo lê o nome (sem idioma) e a versão mais nova da ficha do programa.
func parseMetainfo(r io.Reader) (name, version string) {
	dec := xml.NewDecoder(r)
	depth := 0
	for {
		tok, err := dec.Token()
		if err != nil {
			return name, version
		}
		switch t := tok.(type) {
		case xml.StartElement:
			depth++
			switch {
			case depth == 2 && t.Name.Local == "name" && name == "" && !hasAttr(t, "lang"):
				var s string
				if dec.DecodeElement(&s, &t) == nil {
					name = strings.TrimSpace(s)
				}
				depth--
			case depth == 3 && t.Name.Local == "release" && version == "":
				for _, a := range t.Attr {
					if a.Name.Local == "version" {
						version = strings.TrimSpace(a.Value)
					}
				}
			}
		case xml.EndElement:
			depth--
		}
	}
}

func hasAttr(t xml.StartElement, name string) bool {
	return slices.ContainsFunc(t.Attr, func(a xml.Attr) bool { return a.Name.Local == name })
}
