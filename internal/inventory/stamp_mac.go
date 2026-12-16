package inventory

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

// O carimbo dos aplicativos do Mac (a sentinela, docs/monitoramento.md): o equivalente do
// PackageDBStamp do Linux. A lista do Mac é o system_profiler, caro; o carimbo é um stat do
// Info.plist de cada aplicativo das pastas do sistema (o instalador e a atualização dentro do
// próprio pacote reescrevem esse arquivo), do histórico de instalações e da pasta de recibos
// do pkgutil. As pastas dos usuários (~/Applications) não entram: o carimbo muda também a
// cada macStampEvery, e a lista é refeita pelo menos nesse intervalo.

var (
	macAppRoots   = []string{"/Applications", "/Applications/Utilities", "/System/Cryptexes/App/System/Applications"}
	macStampFiles = []string{"/Library/Receipts/InstallHistory.plist", "/var/db/receipts"}
)

// macStampEvery: a lista do Mac é refeita pelo menos neste intervalo, mesmo sem mudança vista.
const macStampEvery = 6 * time.Hour

// MacAppsStamp: o carimbo dos aplicativos do Mac ("" sem nenhuma das pastas: outro sistema).
func MacAppsStamp() string {
	return macAppsStamp(macAppRoots, macStampFiles, os.ReadDir, os.Stat, time.Now())
}

func macAppsStamp(roots, files []string, readDir func(string) ([]os.DirEntry, error), stat func(string) (os.FileInfo, error), now time.Time) string {
	var parts []string
	seen := false
	add := func(p string) {
		if fi, err := stat(p); err == nil {
			parts = append(parts, p+":"+strconv.FormatInt(fi.ModTime().UnixNano(), 10)+":"+strconv.FormatInt(fi.Size(), 10))
		}
	}
	for _, root := range roots {
		entries, err := readDir(root)
		if err != nil {
			continue
		}
		seen = true
		add(root) // aplicativo novo ou removido muda a pasta
		for _, e := range entries {
			if strings.HasSuffix(e.Name(), ".app") {
				add(filepath.Join(root, e.Name(), "Contents", "Info.plist"))
			}
		}
	}
	for _, f := range files {
		add(f)
	}
	if !seen {
		return ""
	}
	slices.Sort(parts)
	parts = append(parts, "janela:"+strconv.FormatInt(now.Unix()/int64(macStampEvery/time.Second), 10))
	return strings.Join(parts, ";")
}
