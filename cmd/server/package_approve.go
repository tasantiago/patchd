package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/thirdparty"
	"github.com/tasantiago/patchd/internal/tpinstall"
)

// approveStore: o que approve e revoke usam.
type approveStore interface {
	ThirdPartyPackages(ctx context.Context) ([]store.ThirdPartyPackage, error)
	ApproveThirdParty(ctx context.Context, a store.ThirdPartyApproval) (bool, error)
	RevokeThirdParty(ctx context.Context, app, version string) (bool, error)
}

const maxApprovalNote = 500

// packageApprove aprova um programa numa versão (Aula 14.5). Só uma versão que o servidor
// já guardou e conferiu (package fetch): aprova-se o que se pode instalar.
func packageApprove(ctx context.Context, st approveStore, manifest thirdparty.Manifest, args []string, by string, stdout, stderr io.Writer) int {
	app, ver, note, deliver, ok := approvalFlags("package approve", args, true, stderr)
	if !ok {
		return exitConfig
	}
	base, _ := tpinstall.MacOnly(app) // "google-chrome/macos": só para os Macs, também do programa que tem regra no Windows
	mac := hasMacInstallRule(manifest, base)
	if !hasInstallRule(manifest, app) {
		if !mac {
			fmt.Fprintf(stderr, "patchd-server: a regra %q do Windows não existe ou não tem \"install\" (nem a do macOS, com o Installomator)\n", app)
			return exitConfig
		}
		// Só Mac: o Installomator baixa do fabricante; a versão aprovada é a mínima que o job
		// confere no inventário de depois. Não há instalador a guardar.
		if _, ok := thirdparty.Normalize(ver); !ok {
			fmt.Fprintf(stderr, "patchd-server: a versão %q não se compara\n", ver)
			return exitConfig
		}
		created, err := st.ApproveThirdParty(ctx, store.ThirdPartyApproval{AppID: app, Version: ver, ApprovedBy: by, Note: note, DeliverSince: deliver})
		switch {
		case err != nil:
			fmt.Fprintf(stderr, "patchd-server: %v\n", err)
			return exitRuntime
		case !created:
			fmt.Fprintf(stdout, "%s %s já estava aprovado; a aprovação original ficou%s\n", app, ver, deliverNote(false, deliver))
		default:
			fmt.Fprintf(stdout, "%s %s aprovado (%s) para os Macs: o Installomator instala a mais nova do fabricante, e o job confere pelo menos esta%s\n", app, ver, by, deliverNote(true, deliver))
		}
		return exitOK
	}
	pkgs, err := st.ThirdPartyPackages(ctx)
	if err != nil {
		fmt.Fprintf(stderr, "patchd-server: %v\n", err)
		return exitRuntime
	}
	var stored []string
	for _, p := range pkgs {
		if p.AppID == app && p.Version == ver {
			stored = append(stored, p.Type+" "+p.Architecture)
		}
	}
	if len(stored) == 0 {
		fmt.Fprintf(stderr, "patchd-server: nenhum instalador de %s %s guardado: baixe e confira antes (package fetch -app %s)\n", app, ver, app)
		return exitRuntime
	}
	created, err := st.ApproveThirdParty(ctx, store.ThirdPartyApproval{AppID: app, Version: ver, ApprovedBy: by, Note: note, DeliverSince: deliver})
	if err != nil {
		fmt.Fprintf(stderr, "patchd-server: %v\n", err)
		return exitRuntime
	}
	if !created {
		fmt.Fprintf(stdout, "%s %s já estava aprovado; a aprovação original ficou%s\n", app, ver, deliverNote(false, deliver))
		return exitOK
	}
	fmt.Fprintf(stdout, "%s %s aprovado (%s): vale para os instaladores guardados dessa versão: %s%s\n", app, ver, by, strings.Join(stored, ", "), deliverNote(true, deliver))
	return exitOK
}

// deliverNote: o que o -entregar fez.
func deliverNote(created bool, deliver *time.Time) string {
	switch {
	case deliver == nil:
		return ""
	case !created:
		return ", e a entrega dela não mudou: ligue na página do programa"
	}
	return "; vai sozinha a cada computador que precisa (Parâmetros › Atualizações diz quando)"
}

// packageRevoke revoga a aprovação. Jobs já criados seguem o prazo deles: quem quiser
// impedir cancela (job cancel) os que ainda não foram entregues.
func packageRevoke(ctx context.Context, st approveStore, args []string, stdout, stderr io.Writer) int {
	app, ver, _, _, ok := approvalFlags("package revoke", args, false, stderr)
	if !ok {
		return exitConfig
	}
	removed, err := st.RevokeThirdParty(ctx, app, ver)
	if err != nil {
		fmt.Fprintf(stderr, "patchd-server: %v\n", err)
		return exitRuntime
	}
	if !removed {
		fmt.Fprintf(stderr, "patchd-server: %s %s não estava aprovado\n", app, ver)
		return exitRuntime
	}
	fmt.Fprintf(stdout, "aprovação de %s %s revogada; jobs já criados seguem o prazo deles (job list, job cancel)\n", app, ver)
	return exitOK
}

// approvalFlags lê as opções. deliver: -entregar, a versão vai sozinha a cada computador que precisa (docs/entrega-automatica.md).
func approvalFlags(name string, args []string, withNote bool, stderr io.Writer) (app, ver, note string, deliver *time.Time, ok bool) {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() { fmt.Fprint(stderr, packageUsage) }
	fs.StringVar(&app, "app", "", "")
	fs.StringVar(&ver, "version", "", "")
	if withNote {
		fs.StringVar(&note, "note", "", "")
		fs.BoolFunc("entregar", "", func(string) error { now := time.Now().UTC(); deliver = &now; return nil })
	}
	if err := fs.Parse(args); err != nil || fs.NArg() > 0 {
		return "", "", "", nil, false
	}
	note = strings.TrimSpace(note)
	switch {
	case app == "" || ver == "":
		fmt.Fprintln(stderr, "patchd-server: informe -app e -version")
	case utf8.RuneCountInString(note) > maxApprovalNote:
		fmt.Fprintf(stderr, "patchd-server: -note tem no máximo %d caracteres\n", maxApprovalNote)
	default:
		return app, ver, note, deliver, true
	}
	return "", "", "", nil, false
}

func hasInstallRule(m thirdparty.Manifest, app string) bool {
	for _, a := range m.For("windows") {
		if a.ID == app && a.Install != nil {
			return true
		}
	}
	return false
}

// hasMacInstallRule: a regra do macOS do programa instala pelo Installomator.
func hasMacInstallRule(m thirdparty.Manifest, app string) bool {
	for _, a := range m.For("macos") {
		if a.ID == app && a.Install != nil && a.Install.Installomator != "" {
			return true
		}
	}
	return false
}

// approvalIndex: aprovações por programa e versão.
func approvalIndex(list []store.ThirdPartyApproval) map[string]store.ThirdPartyApproval {
	out := make(map[string]store.ThirdPartyApproval, len(list))
	for _, a := range list {
		out[store.TPApprovalKey(a.AppID, a.Version)] = a
	}
	return out
}
