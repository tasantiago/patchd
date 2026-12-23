// Sonda temporária: um pedido pelo executor do agente, com o rótulo dado.
package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"

	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/macinstall"
)

func main() {
	script, err := os.ReadFile(os.Args[1])
	if err != nil {
		panic(err)
	}
	soma := sha256.Sum256(script)
	dir, _ := os.MkdirTemp("", "inst")
	e := &macinstall.Executor{Dir: dir, LogDir: dir + "/logs", Shell: "/bin/zsh", Download: func(_ context.Context, _ string, w io.Writer, _ int64) (int64, error) {
		return io.Copy(w, bytes.NewReader(script))
	}}
	det, err := e.Install(context.Background(), 1, jobs.ThirdPartyParams{App: "x", Version: "1.0", SHA256: hex.EncodeToString(soma[:]), Size: int64(len(script)),
		Installer: jobs.InstallerInstallomator, Args: []string{os.Args[2]}})
	fmt.Println(det, "| erro:", err)
	log, _ := os.ReadFile(dir + "/logs/installomator-job-1.log")
	for l := range bytes.Lines(log) {
		if bytes.Contains(l, []byte("lang=")) && bytes.Contains(l, []byte("Downloading")) || bytes.Contains(l, []byte("Installed ")) {
			fmt.Print("  ", string(l))
		}
	}
}
