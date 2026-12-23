// Sonda temporária: o nome do processo de cada programa da lista contra o que o Installomator procura antes de trocar.
package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/installomator"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/macinstall"
)

func main() {
	script, _ := os.ReadFile(os.Args[1])
	soma := sha256.Sum256(script)
	dir, _ := os.MkdirTemp("", "inst")
	e := &macinstall.Executor{Dir: dir, LogDir: dir + "/logs", Shell: "/bin/zsh", Timeout: 8 * time.Minute, Download: func(_ context.Context, _ string, w io.Writer, _ int64) (int64, error) {
		return io.Copy(w, bytes.NewReader(script))
	}}
	apps := map[string]string{}
	for _, l := range installomator.Labels(script) {
		apps[l.ID] = l.App
	}
	for i, label := range os.Args[2:] {
		det, err := e.Install(context.Background(), int64(i+1), jobs.ThirdPartyParams{App: label, Version: "1.0", SHA256: hex.EncodeToString(soma[:]), Size: int64(len(script)),
			Installer: jobs.InstallerInstallomator, Args: []string{label}})
		b := "/Applications/" + apps[label] + ".app"
		out, _ := exec.Command("/usr/bin/plutil", "-extract", "CFBundleExecutable", "raw", "-o", "-", b+"/Contents/Info.plist").Output()
		exe := strings.TrimSpace(string(out))
		bloco := regexp.MustCompile(`(?m)^(?:[a-z0-9_|\\-]+\n)*` + regexp.QuoteMeta(label) + `(?:\)|\|[\s\S]*?\))\n([\s\S]*?)\n\s*;;`).FindSubmatch(script)
		nomes := []string{apps[label]}
		if bloco != nil {
			if m := regexp.MustCompile(`(?s)\n\s*blockingProcesses=\((.*?)\)`).FindSubmatch(bloco[1]); m != nil {
				nomes = nil
				for _, x := range regexp.MustCompile(`"[^"]*"|\S+`).FindAllString(string(m[1]), -1) {
					nomes = append(nomes, strings.Trim(x, `"`))
				}
			}
		}
		res := "certo"
		if !slices.Contains(nomes, exe) {
			res = "DIFERENTE"
		}
		fmt.Printf("%-22s %-10s processo=%q procura=%q | %s erro=%v\n", label, res, exe, nomes, det, err)
	}
}
