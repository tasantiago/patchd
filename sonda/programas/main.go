// Comando da sonda: instala programas de verdade pelas funções do agente.
package main

import (
	"context"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/inventory"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/patch"
	"github.com/tasantiago/patchd/internal/platform"
	"github.com/tasantiago/patchd/internal/thirdparty"
)

func main() {
	ctx := context.Background()
	run := platform.ExecRunner{Timeout: 20 * time.Minute}
	m, err := thirdparty.Default()
	if err != nil {
		panic(err)
	}
	apps := m.LinuxApps()
	for i, a := range os.Args[1:] {
		var p jobs.InstallParams
		tipo, nome, livre := strings.Cut(a, "=")
		if livre { // apt=x, dnf=x, snap=x, flatpak=x
			p.Name = nome
			switch tipo {
			case "apt":
				p.Apt = strings.Split(nome, ",")
			case "dnf":
				p.Dnf = strings.Split(nome, ",")
			case "snap":
				p.Snap = nome
			case "classico":
				p.Snap, p.Classic = nome, true
			case "flatpak":
				p.Flatpak = nome
			}
		} else {
			j := slices.IndexFunc(apps, func(x thirdparty.App) bool { return x.ID == a })
			if j < 0 {
				fmt.Println("fora da lista:", a)
				continue
			}
			p = jobs.InstallParams{App: a, Name: apps[j].Name, LinuxPackages: *apps[j].Install.Linux}
		}
		t := time.Now()
		d, err := patch.NewProgramAdder(run).Add(ctx, time.Now().Unix()*10+int64(i), p)
		sw, ierr := inventory.New(run).Software(ctx)
		fmt.Printf("%-22s %6s  %q erro=%v | no inventário: %v (origens %+v) %v\n", a, time.Since(t).Round(time.Second), d, err, p.Complete(sw), jobs.SourcesOf(sw), ierr)
	}
}
