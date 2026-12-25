// Descartável: a instalação automática como está no main (769f965), contra um WinRM de verdade.
package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"time"
)

func main() {
	exe, err := os.ReadFile(os.Args[1])
	if err != nil {
		panic(err)
	}
	sum := sha256.Sum256(exe)
	ctx, fim := context.WithTimeout(context.Background(), 3*time.Minute)
	defer fim()
	t := time.Now()
	err = InstallWindows(ctx, WindowsInstall{IP: os.Getenv("PATCHD_TEST_WINRM"), Username: os.Getenv("PATCHD_TEST_WINRM_USUARIO"), Password: os.Getenv("PATCHD_TEST_WINRM_SENHA"),
		Server: "https://patchd.exemplo.local:8443", Token: "patchd_enr_x", SHA256: hex.EncodeToString(sum[:]), Binary: exe})
	fmt.Printf("FATO o jeito do main, com um agente de %d bytes: %v em %.0fs (limite: %v)\n", len(exe), err, time.Since(t).Seconds(), ctx.Err())
}
