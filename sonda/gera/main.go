// Temporário: monta o .msi com um agente e dados de mentira, para os antivírus olharem.
package main

import (
	"log"
	"os"
	"time"

	"github.com/tasantiago/patchd/internal/winpkg"
)

func main() {
	agent, err := os.ReadFile(os.Args[1])
	if err != nil {
		log.Fatal(err)
	}
	f, err := os.Create(os.Args[3])
	if err != nil {
		log.Fatal(err)
	}
	if err := winpkg.Write(f, winpkg.Agent{Version: "v0.90.0", Arch: os.Args[2], Data: agent}, winpkg.Setup{Server: "https://patchd.exemplo.local:8443", Token: "patchd_enr_teste"}, time.Now()); err != nil {
		log.Fatal(err)
	}
	if err := f.Close(); err != nil {
		log.Fatal(err)
	}
}
