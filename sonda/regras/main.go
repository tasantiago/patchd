// Sonda temporária: cada regra de Mac do manifesto, do instalar ao reconhecer. Instala pelo
// Installomator do jeito do agente, lê o inventário do jeito do agente e avalia com a versão do
// Homebrew: o programa tem de ser reconhecido pela regra e sair "em dia".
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
	"strconv"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/inventory"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/macinstall"
	"github.com/tasantiago/patchd/internal/platform"
	"github.com/tasantiago/patchd/internal/thirdparty"
)

func main() {
	script, err := os.ReadFile(os.Args[1])
	if err != nil {
		panic(err)
	}
	parte, _ := strconv.Atoi(os.Args[2]) // 1..3
	so := map[string]bool{}
	if len(os.Args) > 3 {
		for _, id := range strings.Split(os.Args[3], ",") {
			so[id] = true
		}
	}
	soma := sha256.Sum256(script)
	sha := hex.EncodeToString(soma[:])
	dir, _ := os.MkdirTemp("", "inst")
	e := &macinstall.Executor{Dir: dir, LogDir: dir + "/logs", Shell: "/bin/zsh", Timeout: 9 * time.Minute,
		Download: func(_ context.Context, _ string, w io.Writer, _ int64) (int64, error) {
			return io.Copy(w, bytes.NewReader(script))
		}}
	m, err := thirdparty.Default()
	if err != nil {
		panic(err)
	}
	ctx := context.Background()
	cli := thirdparty.NewClient("patchd-sonda")
	col := inventory.New(platform.ExecRunner{})
	n, ok, ruim := 0, 0, 0
	for _, a := range m.For("macos") {
		if a.Install == nil || a.Install.Installomator == "" {
			continue
		}
		n++
		if len(so) > 0 && !so[a.ID] || len(so) == 0 && n%3 != parte%3 {
			continue
		}
		ref, err := cli.Latest(ctx, *a.Source)
		if err != nil {
			fmt.Printf("RUIM %s: a versão de referência: %v\n", a.ID, err)
			ruim++
			continue
		}
		t0 := time.Now()
		p := jobs.ThirdPartyParams{App: a.ID, Version: ref, SHA256: sha, Size: int64(len(script)), Installer: jobs.InstallerInstallomator, Args: []string{a.Install.Installomator}}
		det, err := e.Install(ctx, int64(n), p)
		seg := time.Since(t0).Seconds()
		sw, errInv := col.Software(ctx)
		res := thirdparty.Evaluate("macos", sw, thirdparty.Manifest{Version: m.Version, Apps: []thirdparty.App{a}},
			[]thirdparty.Ref{{App: a.ID, OS: "macos", Version: ref, Source: a.Source.String(), Fetched: time.Now()}})
		estado := "NÃO RECONHECIDO"
		for _, f := range res.Findings {
			estado = fmt.Sprintf("%s · %q %s (o Mac diz %q)", f.State, f.Software.Name, f.Installed, f.Software.Version)
			if b := f.Software.MacBundle(); b != f.Software.Name {
				estado += fmt.Sprintf(" ARQUIVO %q", b)
			}
			if f.State == thirdparty.StateCurrent && err == nil {
				ok++
				estado = "OK " + estado
			}
		}
		if !strings.HasPrefix(estado, "OK ") {
			ruim++
			estado = "RUIM " + estado
		}
		fmt.Printf("%s: %s | referência %s | %.0fs | %s | erro=%v inv=%v\n", a.ID, estado, ref, seg, det, err, errInv)
		if !strings.HasPrefix(estado, "OK ") {
			b, _ := os.ReadFile(fmt.Sprintf("%s/logs/installomator-job-%d.log", dir, n))
			ls := strings.Split(strings.TrimSpace(string(b)), "\n")
			for _, x := range ls[max(0, len(ls)-6):] {
				fmt.Println("     .", x[:min(len(x), 220)])
			}
		}
	}
	fmt.Printf("TOTAL parte %d: %d em dia, %d com problema\n", parte, ok, ruim)
	out, _ := exec.Command("/bin/df", "-h", "/").Output()
	fmt.Println(string(out))
}
