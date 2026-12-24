// Comando da sonda: usa as funções do agente sobre o Snap e o Flatpak de verdade.
package main

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/cleanup"
	"github.com/tasantiago/patchd/internal/inventory"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/patch"
	"github.com/tasantiago/patchd/internal/platform"
	"github.com/tasantiago/patchd/internal/quickfix"
)

func main() {
	ctx := context.Background()
	run := platform.ExecRunner{Timeout: 20 * time.Minute}
	switch os.Args[1] {
	case "inventario":
		t := time.Now()
		list, err := inventory.New(run).Software(ctx)
		fmt.Printf("%d entradas em %s, erro: %v, carimbo %q\n", len(list), time.Since(t).Round(time.Millisecond), err, inventory.PackageDBStamp())
		for _, s := range list {
			if store, _ := s.Store(); s.Title != "" || store != "" {
				fmt.Printf("  %-40q %-32s %-22s %-10s sai=%-8s peça=%-5v %s %s %s\n", s.Title, s.Name, s.Version, s.Scope+" "+s.User, s.Uninstall, s.SystemComponent, s.Publisher, s.InstallDate, s.Source)
			}
		}
	case "remover": // remover <nome> <chave>
		inv, _ := inventory.New(run).Software(ctx)
		for _, s := range inv {
			if s.Name == os.Args[2] && strings.HasPrefix(s.Source, os.Args[3]) {
				p, err := jobs.UninstallParamsFor(s)
				if err != nil {
					fmt.Println("não sai:", err)
					return
				}
				d, err := patch.NewPackageRemover(run).Remove(ctx, time.Now().Unix(), p)
				fmt.Printf("remover %s: %q %v\n", s.Name, d, err)
				return
			}
		}
		fmt.Println("não está no inventário:", os.Args[2])
	case "atualizar":
		d, err := quickfix.New().Fix(ctx, jobs.QuickFixParams{Fix: jobs.QuickFixStores})
		fmt.Printf("atualizar: %q %v\n", d, err)
	case "limpar":
		d, err := cleanup.New("/tmp", run).Clean(ctx, jobs.CleanupParams{Items: []string{jobs.CleanupComponents}})
		fmt.Printf("limpar: %s %v\n", d, err)
	}
}
