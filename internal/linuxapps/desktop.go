package linuxapps

import (
	"bufio"
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// DesktopDir: os programas do menu que vieram de pacote.
const DesktopDir = "/usr/share/applications"

const (
	maxDesktop      = 256 << 10
	maxDesktopFiles = 2000
)

// Titles diz com que nome cada pacote aparece no menu: pacote → nome. Só os que aparecem: o resto dos dois mil pacotes de um Linux são
// peças. run pergunta ao banco de pacotes de quem é cada arquivo; manager é dpkg, rpm ou zypper.
func Titles(ctx context.Context, run Runner, manager, dir string) map[string]string {
	names := map[string]string{} // arquivo → nome no menu
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	for _, e := range entries {
		if len(names) == maxDesktopFiles {
			break
		}
		if e.IsDir() || filepath.Ext(e.Name()) != ".desktop" {
			continue
		}
		path := filepath.Join(dir, e.Name())
		if n := fileMenuName(path); n != "" {
			names[path] = n
		}
	}
	if len(names) == 0 {
		return nil
	}
	var owners map[string]string // arquivo → pacote
	switch manager {
	case "dpkg":
		// O próprio dpkg-query entende o asterisco. Um arquivo sem dono não é erro de todos.
		out, _ := run.Run(ctx, "/usr/bin/dpkg-query", "-S", dir+"/*.desktop")
		owners = parseDpkgOwners(out)
	case "rpm", "zypper":
		args := []string{"-qf", "--queryformat", `[%{=NAME}\t%{FILENAMES}\n]`}
		for p := range names {
			args = append(args, p)
		}
		slices.Sort(args[3:])
		out, _ := run.Run(ctx, "/usr/bin/rpm", args...)
		owners = parseRPMOwners(out)
	}
	return pickTitles(names, owners)
}

// fileMenuName lê o nome no menu de um arquivo .desktop do sistema (as pastas são do root).
func fileMenuName(path string) string {
	f, err := os.Open(filepath.Clean(path))
	if err != nil {
		return ""
	}
	defer f.Close()
	return readMenuName(f)
}

func readMenuName(f *os.File) string {
	if fi, err := f.Stat(); err != nil || !fi.Mode().IsRegular() {
		return ""
	}
	data, err := io.ReadAll(io.LimitReader(f, maxDesktop))
	if err != nil {
		return ""
	}
	return menuName(data)
}

// pickTitles escolhe um nome por pacote: o do arquivo com o nome do pacote (o gimp tem gimp.desktop), ou o primeiro.
func pickTitles(names, owners map[string]string) map[string]string {
	files := make([]string, 0, len(names))
	for p := range names {
		files = append(files, p)
	}
	slices.Sort(files)
	out := map[string]string{}
	exact := map[string]bool{}
	for _, p := range files {
		pkg := owners[p]
		if pkg == "" || exact[pkg] {
			continue
		}
		base := strings.ToLower(strings.TrimSuffix(filepath.Base(p), ".desktop"))
		if base[strings.LastIndex(base, ".")+1:] == strings.ToLower(pkg) || base == strings.ToLower(pkg) { // org.gimp.GIMP também é o gimp
			out[pkg], exact[pkg] = names[p], true
		} else if out[pkg] == "" {
			out[pkg] = names[p]
		}
	}
	return out
}

// menuName lê o nome do programa num arquivo .desktop, em português quando há; vazio: ele não aparece no menu.
func menuName(data []byte) string {
	var name, pt, br, typ, domain string
	sc := bufio.NewScanner(bytes.NewReader(data))
	sc.Buffer(nil, maxDesktop)
	in := false
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if strings.HasPrefix(line, "[") {
			if in {
				break // as ações do programa (Nova janela) vêm depois, cada uma com o seu nome
			}
			in = line == "[Desktop Entry]"
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !in || !ok {
			continue
		}
		v = strings.TrimSpace(v)
		switch strings.TrimSpace(k) {
		case "Name":
			name = v
		case "Name[pt]":
			pt = v
		case "Name[pt_BR]":
			br = v
		case "Type":
			typ = v
		case "X-Ubuntu-Gettext-Domain":
			domain = v
		case "NoDisplay", "Hidden":
			if strings.EqualFold(v, "true") {
				return ""
			}
		}
	}
	if typ != "Application" {
		return ""
	}
	if br == "" && domain != "" {
		br = translate(domain, name)
	}
	for _, n := range []string{br, pt, name} {
		if n != "" {
			return strings.Join(strings.Fields(n), " ")
		}
	}
	return ""
}

// parseDpkgOwners lê "gimp: /usr/share/applications/gimp.desktop". Um arquivo de dois pacotes vem com os dois, separados por vírgula.
func parseDpkgOwners(out []byte) map[string]string {
	m := map[string]string{}
	for _, line := range strings.Split(string(out), "\n") {
		pkgs, path, ok := strings.Cut(line, ": ")
		if !ok || strings.HasPrefix(line, "diversion by ") || !filepath.IsAbs(path) {
			continue
		}
		pkg, _, _ := strings.Cut(pkgs, ",")
		pkg, _, _ = strings.Cut(strings.TrimSpace(pkg), ":") // gcr:amd64
		m[strings.TrimSpace(path)] = pkg
	}
	return m
}

func parseRPMOwners(out []byte) map[string]string {
	m := map[string]string{}
	for _, line := range strings.Split(string(out), "\n") {
		if pkg, path, ok := strings.Cut(line, "\t"); ok && strings.HasSuffix(path, ".desktop") {
			m[path] = pkg
		}
	}
	return m
}
