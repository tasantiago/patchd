// Sonda temporária: o inventário, a busca, a avaliação do servidor, o job que sai dela e a avaliação depois.
package main

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/compliance"
	"github.com/tasantiago/patchd/internal/inventory"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/patch"
	"github.com/tasantiago/patchd/internal/platform"
	"github.com/tasantiago/patchd/internal/version"
)

func main() {
	ctx := context.Background()
	run := platform.ExecRunner{Timeout: 20 * time.Minute}
	avalia := func() []compliance.Finding {
		sw, _ := inventory.New(run).Software(ctx)
		r := patch.New(run).Scan(ctx, patch.Options{})[0]
		scheme := version.Dpkg
		if r.Source == "dnf" {
			scheme = version.RPM
		}
		conf := "nunca"
		if r.CatalogCheckedAt != nil {
			conf = time.Since(*r.CatalogCheckedAt).Round(time.Minute).String()
		}
		seg := 0
		for _, m := range r.Missing {
			if m.Classification == "security" {
				seg++
			}
		}
		res := compliance.EvaluateOwnSearch(scheme, sw, "", r.Missing, nil)
		fmt.Printf("busca %s: %d (%d de segurança), erro=%q, %d ms, listas de há %s; avaliação: %d fontes, %d itens\n", r.Source, len(r.Missing), seg, r.Error, r.DurationMS, conf, res.Sources, len(res.Findings))
		return res.Findings
	}
	itens := avalia()
	var p jobs.UpdateParams
	for i, f := range itens {
		cves := 0
		for _, a := range f.Advisories {
			cves += len(a.CVEs)
		}
		if i < 12 || strings.Contains(f.Source, "bsdutils") {
			fmt.Printf("  %-22s %s -> %s  %v  %d aviso(s) %s, %d CVEs\n", f.Source, f.Installed, f.Target, f.Binaries, len(f.Advisories), f.Advisories[0].Severity, cves)
		}
		for _, b := range f.Binaries {
			if len(p.Packages) < 100 {
				p.Packages = append(p.Packages, jobs.Package{Name: b, MinVersion: f.Target})
			}
		}
	}
	if len(p.Packages) == 0 {
		return
	}
	fmt.Printf("job com %d pacotes, válido=%v\n", len(p.Packages), p.Validate())
	det, err := patch.NewInstaller(run).Install(ctx, 78, p.Packages)
	if len(det) > 300 {
		det = "…" + det[len(det)-300:]
	}
	fmt.Printf("instalou: %q erro=%v\n", det, err)
	depois := avalia()
	for _, f := range depois {
		fmt.Printf("  sobrou %s %s -> %s %v\n", f.Source, f.Installed, f.Target, f.Binaries)
	}
}
