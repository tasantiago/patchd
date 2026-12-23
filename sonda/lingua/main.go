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
	"strconv"
	"time"

	"github.com/tasantiago/patchd/internal/askscreen"
	"github.com/tasantiago/patchd/internal/hoststate"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/macinstall"
	"github.com/tasantiago/patchd/internal/macrestart"
	"github.com/tasantiago/patchd/internal/macsession"
	"github.com/tasantiago/patchd/internal/platform"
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
	p := jobs.ThirdPartyParams{App: "x", Version: "1.0", SHA256: hex.EncodeToString(soma[:]), Size: int64(len(script)),
		Installer: jobs.InstallerInstallomator, Args: []string{os.Args[2]}}
	if n, _ := strconv.Atoi(os.Getenv("FECHAR")); n > 0 {
		tela := askscreen.New()
		tela.Run = platform.ExecRunner{Timeout: askscreen.TellFor + time.Minute}
		e.Closer = &macinstall.Closer{Mac: macsession.Mac{Run: platform.ExecRunner{Timeout: time.Minute}, Users: hoststate.LoggedUsers}, Tell: tela.Tell, Sleep: macrestart.Sleep}
		p.Close = &jobs.CloseApps{NoticeMinutes: n}
	}
	det, err := e.Install(context.Background(), 1, p)
	fmt.Println(det, "| erro:", err)
	log, _ := os.ReadFile(dir + "/logs/installomator-job-1.log")
	for l := range bytes.Lines(log) {
		if bytes.Contains(l, []byte("lang=")) && bytes.Contains(l, []byte("Downloading")) || bytes.Contains(l, []byte("Installed ")) {
			fmt.Print("  ", string(l))
		}
	}
}
