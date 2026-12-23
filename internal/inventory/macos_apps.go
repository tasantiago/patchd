package inventory

import (
	"context"
	"debug/macho"
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/tasantiago/patchd/internal/platform"
	"github.com/tasantiago/patchd/internal/protocol"
)

// O system_profiler tira a lista de aplicativos do índice do Spotlight, que se atrasa depois de instalar e de remover, e num
// Mac pode estar desligado ou quebrado. Um programa recém-instalado que não aparece vira instalação que "falhou", e um que já
// saiu, CVE que não existe. Aqui a lista é conferida com o disco.

// macDisk é o disco do Mac: a raiz é "/"; os testes usam uma pasta.
type macDisk string

func (d macDisk) at(p string) string { return filepath.Join(string(d), filepath.FromSlash(p)) }

// reconcileApps tira da lista o que não existe mais e acrescenta o que está na pasta Aplicativos e ela não mostra.
func reconcileApps(ctx context.Context, run platform.Runner, disk macDisk, apps []Software) []Software {
	var seen []os.FileInfo
	list := slices.DeleteFunc(slices.Clone(apps), func(s Software) bool {
		st, err := os.Lstat(disk.at(s.Source))
		if err == nil {
			seen = append(seen, st)
		}
		return errors.Is(err, fs.ErrNotExist) // sem permissão para ver não é não existir
	})
	for _, app := range disk.applications() {
		st, err := os.Lstat(disk.at(app))
		// Compara o arquivo, e não o texto do caminho: o macOS escreve o mesmo acento de dois jeitos.
		if err != nil || !st.IsDir() || slices.ContainsFunc(seen, func(o os.FileInfo) bool { return os.SameFile(st, o) }) || ctx.Err() != nil {
			continue
		}
		if s, ok := readMacApp(ctx, run, disk, app); ok {
			list = append(list, s)
		}
	}
	return list
}

// applications: os programas da pasta Aplicativos e das pastas de fabricante dentro dela.
func (d macDisk) applications() (out []string) {
	const root = "/Applications"
	list := func(dir string) (names []string) {
		entries, _ := os.ReadDir(d.at(dir))
		for _, e := range entries {
			names = append(names, path.Join(dir, e.Name()))
		}
		return names
	}
	for _, p := range list(root) {
		if protocol.MacApp(p) {
			out = append(out, p)
			continue
		}
		if st, err := os.Lstat(d.at(p)); err == nil && st.IsDir() {
			out = append(out, slices.DeleteFunc(list(p), func(q string) bool { return !protocol.MacApp(q) })...)
		}
	}
	return out
}

// readMacApp lê do próprio aplicativo o que o system_profiler diria dele. ok falso: não é um programa de Mac.
func readMacApp(ctx context.Context, run platform.Runner, disk macDisk, app string) (Software, bool) {
	out, err := run.Run(ctx, plutilPath, "-convert", "xml1", "-o", "-", app+"/Contents/Info.plist")
	if err != nil {
		return Software{}, false
	}
	d, err := parsePlistDict(out)
	if err != nil || d["CFBundleIdentifier"] == "" {
		return Software{}, false
	}
	s := Software{Name: strings.TrimSuffix(path.Base(app), ".app"), Version: strings.TrimSpace(d["CFBundleShortVersionString"]), Scope: "machine", Source: app,
		Publisher: macSigner(ctx, run, app)}
	if exe := d["CFBundleExecutable"]; exe != "" && path.Base(exe) == exe {
		s.Arch = machoArch(disk.at(app + "/Contents/MacOS/" + exe))
	}
	if s.Publisher != "Apple" {
		s.Uninstall = protocol.UninstallApp
	}
	return s, true
}

// macSigner: o fabricante, pela assinatura. O codesign escreve na saída de erro; o caminho vai como argumento do sh, e não
// dentro do comando.
func macSigner(ctx context.Context, run platform.Runner, app string) string {
	out, _ := run.Run(ctx, "/bin/sh", "-c", `exec /usr/bin/codesign -d --verbose=2 -- "$1" 2>&1`, "sh", app)
	for line := range strings.Lines(string(out)) {
		if leaf, ok := strings.CutPrefix(strings.TrimSpace(line), "Authority="); ok {
			if leaf == "Software Signing" {
				return "Apple"
			}
			return publisherFromSigning("", []string{leaf})
		}
	}
	return ""
}

// machoArch: a arquitetura do executável, com os nomes do system_profiler; "" se não dá para ler.
func machoArch(file string) string {
	name := map[macho.Cpu]string{macho.CpuAmd64: "x86_64", macho.CpuArm64: "arm64"}
	if f, err := macho.OpenFat(file); err == nil {
		defer f.Close()
		var has []string
		for _, a := range f.Arches {
			if n := name[a.Cpu]; n != "" && !slices.Contains(has, n) {
				has = append(has, n)
			}
		}
		if len(has) > 1 {
			return "universal"
		}
		return strings.Join(has, "")
	}
	f, err := macho.Open(file)
	if err != nil {
		return ""
	}
	defer f.Close()
	return name[f.Cpu]
}
