// Sonda temporária: a busca e a instalação do agente, pela mesma função do serviço.
package main

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/patch"
	"github.com/tasantiago/patchd/internal/platform"
)

func main() {
	ctx := context.Background()
	run := platform.ExecRunner{Timeout: 15 * time.Minute}
	conta := func() map[string]string {
		alvo := map[string]string{}
		for _, r := range patch.New(run).Scan(ctx, patch.Options{}) {
			fmt.Printf("busca %s: %d pendentes, erro=%q, %d ms\n", r.Source, len(r.Missing), r.Error, r.DurationMS)
			for i, u := range r.Missing {
				if i < 2 {
					fmt.Printf("   %s %s %s -> %s %s %s\n", u.ID, u.Severity, u.Package, u.FixedVersion, u.Classification, u.ReleasedAt)
				}
				alvo[u.Package] = u.FixedVersion
			}
		}
		return alvo
	}
	alvo := conta()
	if len(os.Args) < 2 {
		return
	}
	var pkgs []jobs.Package
	for _, n := range os.Args[1:] {
		if v := alvo[n]; v != "" {
			pkgs = append(pkgs, jobs.Package{Name: n, MinVersion: v})
		}
	}
	fmt.Println("instalar", pkgs)
	det, err := patch.NewInstaller(run).Install(ctx, 77, pkgs)
	fmt.Printf("instalou: %q erro=%v\n", det, err)
	depois := conta()
	for _, p := range pkgs {
		fmt.Println("  ", p.Name, "ainda pendente:", depois[p.Name] != "")
	}
}
