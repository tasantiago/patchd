// Sonda temporária: cada programa pelo Installomator, do jeito que o agente o roda, e a versão que o inventário vê contra a do Homebrew.
package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/macinstall"
	"github.com/tasantiago/patchd/internal/thirdparty"
	"github.com/tasantiago/patchd/internal/version"
)

func plist(app, chave string) string {
	out, _ := exec.Command("/usr/bin/plutil", "-extract", chave, "raw", "-o", "-", app+"/Contents/Info.plist").Output()
	return strings.TrimSpace(string(out))
}

func cask(id string) (v string, apps []string, erro string) {
	c := http.Client{Timeout: 30 * time.Second}
	r, err := c.Get("https://formulae.brew.sh/api/cask/" + id + ".json")
	if err != nil {
		return "", nil, err.Error()
	}
	defer r.Body.Close()
	var d struct {
		Version   string
		Artifacts []map[string]any
	}
	if r.StatusCode != 200 {
		return "", nil, r.Status
	}
	if err := json.NewDecoder(r.Body).Decode(&d); err != nil {
		return "", nil, err.Error()
	}
	for _, a := range d.Artifacts {
		if l, ok := a["app"].([]any); ok {
			for _, x := range l {
				if s, ok := x.(string); ok {
					apps = append(apps, s)
				}
			}
		}
	}
	return d.Version, apps, ""
}

// na pasta Aplicativos: cada .app e quando a pasta dele mudou.
func pasta() map[string]string {
	out := map[string]string{}
	for _, g := range []string{"/Applications/*.app", "/Applications/*/*.app"} {
		fs, _ := filepath.Glob(g)
		for _, f := range fs {
			st, err := os.Stat(f + "/Contents/Info.plist")
			if err == nil {
				out[f] = fmt.Sprint(plist(f, "CFBundleVersion"), st.ModTime().UnixNano(), st.Size())
			}
		}
	}
	return out
}

func main() {
	script, err := os.ReadFile(os.Args[1])
	if err != nil {
		panic(err)
	}
	soma := sha256.Sum256(script)
	sha := hex.EncodeToString(soma[:])
	dir, _ := os.MkdirTemp("", "inst")
	e := &macinstall.Executor{Dir: dir, LogDir: dir + "/logs", Shell: "/bin/zsh", Timeout: 9 * time.Minute,
		Download: func(_ context.Context, _ string, w io.Writer, _ int64) (int64, error) {
			return io.Copy(w, bytes.NewReader(script))
		}}
	lista, _ := os.ReadFile(os.Args[2])
	n := int64(0)
	for l := range strings.Lines(string(lista)) {
		c := strings.Fields(l)
		if len(c) < 2 {
			continue
		}
		n++
		rotulo, id := c[0], c[1]
		bruta, apps, erro := cask(id)
		ref := ""
		if v, _, _ := strings.Cut(bruta, ","); v != "" {
			ref, _ = thirdparty.Normalize(v)
		}
		antes := pasta()
		t0 := time.Now()
		p := jobs.ThirdPartyParams{App: "x", Version: "1.0", SHA256: sha, Size: int64(len(script)), Installer: jobs.InstallerInstallomator, Args: []string{rotulo}}
		det, err := e.Install(context.Background(), n, p)
		fmt.Printf("\n## %s | cask %s = %q %v %s | %.0fs | %s | erro=%v\n", rotulo, id, bruta, apps, erro, time.Since(t0).Seconds(), det, err)
		depois := pasta()
		achou := false
		for f, m := range depois {
			if antes[f] == m && !slices.Contains(apps, filepath.Base(f)) {
				continue
			}
			achou = true
			curta, longa := plist(f, "CFBundleShortVersionString"), plist(f, "CFBundleVersion")
			assina, _ := exec.Command("/bin/sh", "-c", `/usr/bin/codesign -d --verbose=2 -- "$1" 2>&1 | grep -E "^(TeamIdentifier|Authority=Dev|Authority=Apple Mac)" | head -2 | tr "\n" " "`, "sh", f).Output()
			res := "?"
			if inst, ok := thirdparty.Normalize(curta); ok && ref != "" {
				if c, err := version.CompareDotted(inst, ref); err == nil {
					res = map[int]string{-1: "MENOR", 0: "IGUAL", 1: "MAIOR"}[c]
				}
				// Cortada no número de partes que o programa mostra.
				np := strings.Count(inst, ".") + 1
				if partes := strings.Split(ref, "."); len(partes) > np {
					c, _ := version.CompareDotted(inst, strings.Join(partes[:np], "."))
					res += fmt.Sprintf(" (com %d partes: %d)", np, c)
				}
			}
			fmt.Printf("   %+q | curta %q | longa %q | %s | id %s | %s\n", f, curta, longa, res, plist(f, "CFBundleIdentifier"), assina)
			if len(os.Args) > 3 && antes[f] == "" { // sobra espaço para o próximo
				_ = os.RemoveAll(f)
			}
		}
		if !achou || err != nil {
			b, _ := os.ReadFile(fmt.Sprintf("%s/logs/installomator-job-%d.log", dir, n))
			ls := strings.Split(strings.TrimSpace(string(b)), "\n")
			for _, x := range ls[max(0, len(ls)-6):] {
				fmt.Println("     .", x[:min(len(x), 220)])
			}
		}
	}
	out, _ := exec.Command("/bin/df", "-h", "/").Output()
	fmt.Println(string(out))
}
