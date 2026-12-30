package api

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/thirdparty"
)

// O que a pessoa vê: o que mudou, uma vez só, e se foi a TI, ela ou outra pessoa. O que é assunto da equipe não vai.
func TestOQueMudouNoComputador(t *testing.T) {
	agora := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	inv := func(sw ...string) (r protocol.InventoryReport) {
		r.OS = protocol.OSInfo{Name: "Windows 11 Pro", Version: "24H2"}
		for _, n := range sw {
			nome, versao, _ := strings.Cut(n, "=")
			r.Software = append(r.Software, protocol.Software{Name: nome, Version: versao})
		}
		return r
	}
	velho := inv("Google Chrome=131", "Mozilla Firefox (x64 pt-BR)=142.0", "Edge=1", "Java 8 Update 401=8.0.401", "Antigo=1", "Sozinho=1")
	velho.OS.Version = "23H2"
	mem := store.NewMemory()
	h := historicoFalso{Store: mem, at: agora, rep: map[string][]any{"inventario": { // um por dia, do mais novo para o mais velho
		inv("Google Chrome=132", "Mozilla Firefox (x64 pt-BR)=143.0", "Edge=2", "7-Zip 24.08 (x64)=24.08", "Barra=1", "Outra=2"),
		inv("Google Chrome=132", "Mozilla Firefox (x64 pt-BR)=143.0", "Edge=2", "Java 8 Update 401=8.0.401", "Antigo=1"),
		velho,
	}}}
	if _, err := mem.SaveInventory(t.Context(), "m", protocol.InventoryReport{SchemaVersion: 1, Hash: "x"}); err != nil {
		t.Fatal(err)
	}
	faz := func(tipo, por, estado string, ha time.Duration, params any) {
		t.Helper()
		id, _ := mem.NextJobID(t.Context())
		p, _ := json.Marshal(params)
		env, _ := json.Marshal(jobs.Job{ID: id, Type: tipo, Params: p})
		if err := mem.CreateJob(t.Context(), store.NewJob{ID: id, MachineID: "m", Type: tipo, Signed: protocol.SignedJob{Payload: string(env), Signature: "s"}, CreatedBy: por, NotAfter: agora.Add(time.Hour)}); err != nil {
			t.Fatal(err)
		}
		if ok, err := mem.FinishJob(t.Context(), id, estado, "detalhe interno", agora.Add(-ha)); !ok || err != nil {
			t.Fatal(ok, err)
		}
	}
	programa := func(app, versao string) jobs.ThirdPartyParams {
		return jobs.ThirdPartyParams{App: app, Version: versao, SHA256: strings.Repeat("a", 64), Size: 1, Installer: "msi"}
	}
	const ana, bia = `autoatendimento: EXEMPLO\ana`, `autoatendimento: EXEMPLO\bia`
	faz(jobs.TypeThirdParty, "thyago", jobs.StateDone, 25*time.Hour, programa("google-chrome", "132"))
	faz(jobs.TypeThirdParty, ana, jobs.StateDone, 26*time.Hour, programa("mozilla-firefox", "143.0"))
	faz(jobs.TypeThirdParty, ana, jobs.StateDone, 2*time.Hour, programa("7zip", "24.08"))
	faz(jobs.TypeThirdParty, bia, jobs.StateDone, time.Hour, programa("libreoffice", "25.8")) // o inventário ainda não mostrou
	faz(jobs.TypeThirdParty, "thyago", jobs.StateFailed, time.Hour, programa("audacity", "1"))
	faz(jobs.TypeUninstall, "thyago", jobs.StateDone, 3*time.Hour, jobs.UninstallParams{ReplaceEntry: jobs.ReplaceEntry{Name: "Java 8 Update 401", Version: "8.0.401", Key: `HKLM\SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall\{26A24AE4-039D-4CA4-87B4-2F64180401F0}`, Method: "msi", ProductCode: "{26A24AE4-039D-4CA4-87B4-2F64180401F0}"}})
	faz(jobs.TypeQuickFix, bia, jobs.StateDone, 4*time.Hour, jobs.QuickFixParams{Fix: jobs.QuickFixPrint})
	faz(jobs.TypeReboot, "thyago", jobs.StateDone, 5*time.Hour, struct{}{})
	for _, tipo := range []string{jobs.TypeCommand, jobs.TypeDiagnose, jobs.TypeQuery, jobs.TypeIsolate, jobs.TypeLocalAdmin, jobs.TypeLocalAdminOn, jobs.TypeRescan, jobs.TypeMessage} {
		faz(tipo, "thyago", jobs.StateDone, time.Hour, struct{}{})
	}
	faz(jobs.TypeReboot, "thyago", jobs.StateDone, 31*24*time.Hour, struct{}{})

	regras, err := thirdparty.Default()
	if err != nil {
		t.Fatal(err)
	}
	a := &api{now: func() time.Time { return agora }, store: h, logger: slog.New(slog.DiscardHandler), tpManifest: thirdparty.NewLive(regras)}
	ela := protocol.SelfServiceUser{Account: `exemplo\ANA`, SID: "S-1-5-21-1-2-3-1001"}
	l, desde, err := a.myChanges(t.Context(), "m", ela)
	if err != nil {
		t.Fatal(err)
	}
	if !desde.Equal(agora.AddDate(0, 0, -2)) { // o primeiro inventário
		t.Errorf("desde %v", desde)
	}
	var tela []string
	for _, c := range l {
		tela = append(tela, strings.TrimSpace(fmt.Sprintf("%s %s [%s] %s", c.At.Format("02 15h"), c.Title, c.By, c.Detail)))
	}
	quer := `22 12h Antigo removido []
22 12h Programas instalados [] Barra 1; Outra 2
22 11h LibreOffice 25.8 instalado [outra]
22 10h 7-Zip 24.08 instalado [voce]
22 09h Java 8 removido [ti]
22 08h Correção feita: Destravar a impressão [outra]
22 07h Computador reiniciado [ti]
21 12h Edge (1 → 2) atualizado []
21 12h Sistema atualizado [] Windows 11 Pro 23H2 → Windows 11 Pro 24H2
21 12h Sozinho removido []
21 11h Google Chrome (131 → 132) atualizado [ti]
21 10h Mozilla Firefox (142.0 → 143.0) atualizado [voce]`
	if g := strings.Join(tela, "\n"); g != quer {
		t.Errorf("tem:\n%s\n\nquero:\n%s", g, quer)
	}
	for _, c := range l {
		if s := c.Title + c.Detail + c.By; strings.Contains(s, "thyago") || strings.Contains(s, "bia") || strings.Contains(s, "interno") {
			t.Errorf("isto é da equipe: %+v", c)
		}
	}

	// A rota: só com a aba ligada no servidor.
	pede := func(modo string) (int, string) {
		a.params = paramsFalsos{v: map[string]string{MyComputerKey: modo}}
		w := httptest.NewRecorder()
		r := httptest.NewRequest("POST", protocol.SelfServiceChangesPath, strings.NewReader(`{"account":"EXEMPLO\\ana"}`))
		r.Header.Set("Content-Type", "application/json")
		a.selfServiceChanges(w, r, "m")
		return w.Code, w.Body.String()
	}
	if c, _ := pede(""); c != http.StatusNotFound {
		t.Errorf("desligada: %d", c)
	}
	if c, b := pede(protocol.MyComputerOn); c != http.StatusOK || strings.Count(b, `"title"`) != 12 || strings.Contains(b, `"more"`) || !strings.Contains(b, `"since":"2026-12-20T12:00:00Z"`) {
		t.Errorf("%d %s", c, b)
	}

	// Os programas que outra conta instalou só para ela não são assunto de quem pergunta.
	mem2 := store.NewMemory()
	meu, dela := protocol.Software{Name: "Zoom", Version: "6", User: ela.SID, InstallDate: "2026-12-22"}, protocol.Software{Name: "Jogo", Version: "1", User: "S-1-5-21-1-2-3-1002", InstallDate: "2026-12-22"}
	a.store = historicoFalso{Store: mem2, at: agora, rep: map[string][]any{"inventario": {protocol.InventoryReport{Software: []protocol.Software{meu, dela}}, protocol.InventoryReport{Software: []protocol.Software{}}}}}
	if l, _, err := a.myChanges(t.Context(), "m", ela); err != nil || len(l) != 1 || l[0].Title != "Zoom 6 instalado" {
		t.Errorf("os programas de cada conta: %+v %v", l, err)
	}
	// Conhecido há mais de 30 dias: vale o período inteiro. Sem inventário: desde agora.
	a.store = historicoFalso{Store: mem2, at: agora.AddDate(0, 0, -31), rep: map[string][]any{"inventario": {protocol.InventoryReport{Software: []protocol.Software{}}}}}
	if l, desde, err := a.myChanges(t.Context(), "m", ela); err != nil || len(l) != 0 || !desde.IsZero() {
		t.Errorf("conhecido há tempo: %v %v %v", l, desde, err)
	}
	a.store = historicoFalso{Store: mem2}
	if l, desde, err := a.myChanges(t.Context(), "m", ela); err != nil || len(l) != 0 || !desde.Equal(agora) {
		t.Errorf("sem inventário: %v %v %v", l, desde, err)
	}
}

// No Linux: o que a TI instalou e tirou, por qualquer das formas, e as atualizações do sistema, sem a lista dos pacotes.
func TestOQueMudouNoLinux(t *testing.T) {
	agora := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	p := func(nome, titulo, versao, origem string) protocol.Software {
		return protocol.Software{Name: nome, Title: titulo, Version: versao, Source: origem}
	}
	inv := func(sw ...protocol.Software) protocol.InventoryReport {
		return protocol.InventoryReport{OS: protocol.OSInfo{Family: "linux", Name: "Ubuntu", Version: "24.04"}, Software: sw}
	}
	const dpkg = protocol.SourceDpkg
	gimp, notas := p("gimp", "Editor de Imagens GIMP", "2.10", dpkg), p("Notes", "Notas", "1.1", "flatpak:org.exemplo.Notas")
	mem := store.NewMemory()
	h := historicoFalso{Store: mem, at: agora, rep: map[string][]any{"inventario": {
		inv(p("vlc", "Reprodutor de mídias VLC", "3.0.20", dpkg), p("org.x", "Meld", "3.22", "flatpak:org.gnome.meld"), p("libc6", "", "3", dpkg)),
		inv(gimp, notas, p("libc6", "", "2", dpkg)),
		inv(gimp, notas, p("libc6", "", "1", dpkg)),
	}}}
	if _, err := mem.SaveInventory(t.Context(), "m", protocol.InventoryReport{SchemaVersion: 1, Hash: "x"}); err != nil {
		t.Fatal(err)
	}
	faz := func(tipo, por string, ha time.Duration, params any) {
		t.Helper()
		id, _ := mem.NextJobID(t.Context())
		raw, _ := json.Marshal(params)
		env, _ := json.Marshal(jobs.Job{ID: id, Type: tipo, Params: raw})
		if err := mem.CreateJob(t.Context(), store.NewJob{ID: id, MachineID: "m", Type: tipo, Signed: protocol.SignedJob{Payload: string(env), Signature: "s"}, CreatedBy: por, NotAfter: agora.Add(time.Hour)}); err != nil {
			t.Fatal(err)
		}
		if ok, err := mem.FinishJob(t.Context(), id, jobs.StateDone, "detalhe interno", agora.Add(-ha)); !ok || err != nil {
			t.Fatal(ok, err)
		}
	}
	faz(jobs.TypeInstall, "thyago", time.Hour, jobs.InstallParams{App: "vlc", Name: "VLC", LinuxPackages: jobs.LinuxPackages{Apt: []string{"vlc"}, Flatpak: "org.videolan.VLC"}})
	faz(jobs.TypeInstall, "autoatendimento: ana", 2*time.Hour, jobs.InstallParams{App: "meld", Name: "Meld", LinuxPackages: jobs.LinuxPackages{Apt: []string{"meld"}, Flatpak: "org.gnome.meld"}})
	faz(jobs.TypeInstall, "thyago", 3*time.Hour, jobs.InstallParams{Name: "zbar-tools", LinuxPackages: jobs.LinuxPackages{Apt: []string{"zbar-tools"}}}) // não aparece no menu
	faz(jobs.TypeUninstall, "thyago", 4*time.Hour, jobs.UninstallParams{ReplaceEntry: jobs.ReplaceEntry{Name: "Notes", Version: "1.1", Key: "flatpak:org.exemplo.Notas", Method: protocol.UninstallFlatpak}})
	faz(jobs.TypeUninstall, "thyago", 5*time.Hour, jobs.UninstallParams{ReplaceEntry: jobs.ReplaceEntry{Name: "gimp", Version: "2.10", Key: dpkg, Method: protocol.UninstallPackage}})
	a := &api{now: func() time.Time { return agora }, store: h, logger: slog.New(slog.DiscardHandler)}
	tela := func() string {
		t.Helper()
		l, _, err := a.myChanges(t.Context(), "m", protocol.SelfServiceUser{Account: "ana"})
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, c := range l {
			out = append(out, strings.TrimSpace(fmt.Sprintf("%s %s [%s] %s", c.At.Format("02 15h"), c.Title, c.By, c.Detail)))
		}
		return strings.Join(out, "\n")
	}
	quer := `22 12h Atualizações do sistema instaladas []
22 11h Reprodutor de mídias VLC 3.0.20 instalado [ti]
22 10h Meld 3.22 instalado [voce]
22 09h zbar-tools instalado [ti]
22 08h Notas removido [ti]
22 07h Editor de Imagens GIMP removido [ti]
21 12h Atualizações do sistema instaladas []`
	if g := tela(); g != quer {
		t.Errorf("tem:\n%s\n\nquero:\n%s", g, quer)
	}
	// A que o patchd instalou aparece uma vez só, como da TI.
	faz(jobs.TypeUpdate, "thyago", 30*time.Hour, struct{}{})
	if g := tela(); strings.Count(g, "Atualizações do sistema instaladas") != 1 || !strings.Contains(g, "21 06h Atualizações do sistema instaladas [ti]") {
		t.Errorf("com o job:\n%s", g)
	}
}
