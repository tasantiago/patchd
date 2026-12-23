package macremove

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/hoststate"
	"github.com/tasantiago/patchd/internal/inventory"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/macsession"
	"github.com/tasantiago/patchd/internal/platform"
	"github.com/tasantiago/patchd/internal/protocol"
)

// O programa de teste: um aplicativo de Mac com ícone no Dock. PRESO: responde que não pode fechar, como quem tem algo por
// salvar.
const fonte = `#import <Cocoa/Cocoa.h>
@interface D : NSObject <NSApplicationDelegate> @end
@implementation D
- (NSApplicationTerminateReply)applicationShouldTerminate:(NSApplication *)a { return PRESO ? NSTerminateCancel : NSTerminateNow; }
@end
int main(void) { @autoreleasepool { NSApplication *a = [NSApplication sharedApplication]; static D *d; d = [D new]; a.delegate = d; [a run]; } return 0; }`

// Num Mac de verdade: instala um programa de teste com um pacote, com um serviço dele rodando e a janela aberta, e o remove.
func TestRemoverDeVerdade(t *testing.T) {
	if os.Geteuid() != 0 || os.Getenv("PATCHD_TEST_CORRECOES") != "1" {
		t.Skip("precisa de root e de um Mac descartável (PATCHD_TEST_CORRECOES=1)")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Minute)
	defer cancel()
	sh := func(name string, args ...string) string {
		t.Helper()
		out, err := exec.CommandContext(ctx, name, args...).CombinedOutput()
		if err != nil {
			t.Fatalf("%s %q: %v\n%s", name, args, err, out)
		}
		return string(out)
	}
	run := platform.ExecRunner{Timeout: time.Minute}
	mac := macsession.Mac{Run: run, Users: hoststate.LoggedUsers}
	people, err := mac.Sessions(ctx)
	if err != nil || len(people) == 0 {
		t.Fatalf("sem uma sessão gráfica para o teste: %+v %v", people, err)
	}
	ana := people[0]
	r := &Remover{Run: run, Mac: mac, Root: "/", Tell: func(_ context.Context, _, text string) (string, error) { t.Log("aviso:", text); return "", nil },
		Sleep: func(ctx context.Context, d time.Duration) bool {
			time.Sleep(min(d, 2*time.Second))
			return ctx.Err() == nil
		}}
	software := func() []inventory.Software {
		t.Helper()
		rep, err := inventory.New(platform.ExecRunner{Timeout: 3 * time.Minute}).Software(ctx)
		if err != nil && len(rep) == 0 {
			t.Fatal(err)
		}
		return rep
	}

	const app, id, label = "/Applications/Teste do patchd.app", "com.exemplo.teste-patchd", "com.exemplo.teste-patchd.servico"
	const plist = "/Library/LaunchDaemons/" + label + ".plist"
	t.Cleanup(func() {
		_ = exec.Command("/bin/launchctl", "bootout", "system/"+label).Run()
		_ = exec.Command("/usr/sbin/pkgutil", "--forget", id+".pkg").Run()
		_, _ = os.RemoveAll(app), os.Remove(plist)
	})
	// install põe o programa no lugar por um pacote (.pkg), liga o serviço dele e o abre.
	install := func(preso string) {
		t.Helper()
		dir := t.TempDir()
		built := filepath.Join(dir, "raiz", filepath.Base(app))
		for _, d := range []string{"MacOS", "Resources"} {
			if err := os.MkdirAll(built+"/Contents/"+d, 0o755); err != nil {
				t.Fatal(err)
			}
		}
		for f, b := range map[string]string{dir + "/main.m": fonte, built + "/Contents/Info.plist": `<?xml version="1.0" encoding="UTF-8"?><plist version="1.0"><dict><key>CFBundleIdentifier</key><string>` + id +
			`</string><key>CFBundleShortVersionString</key><string>1.2</string><key>CFBundleExecutable</key><string>principal</string><key>CFBundlePackageType</key><string>APPL</string><key>CFBundleName</key><string>Teste do patchd</string></dict></plist>`} {
			if err := os.WriteFile(f, []byte(b), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		sh("/usr/bin/clang", "-fobjc-arc", "-framework", "Cocoa", "-DPRESO="+preso, "-o", built+"/Contents/MacOS/principal", dir+"/main.m")
		if err := os.WriteFile(built+"/Contents/Resources/servico.sh", []byte("#!/bin/sh\nwhile true; do sleep 5; done\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		sh("/usr/bin/codesign", "--force", "--deep", "-s", "-", built)
		pkg := filepath.Join(dir, "teste.pkg")
		sh("/usr/bin/pkgbuild", "--root", filepath.Dir(built), "--install-location", "/Applications", "--identifier", id+".pkg", "--version", "1.2", pkg)
		if err := os.RemoveAll(filepath.Dir(built)); err != nil { // senão o instalador atualiza esta cópia, e não a de Aplicativos
			t.Fatal(err)
		}
		sh("/usr/sbin/installer", "-pkg", pkg, "-target", "/")
		if err := os.WriteFile(plist, []byte(`<?xml version="1.0" encoding="UTF-8"?><plist version="1.0"><dict><key>Label</key><string>`+label+`</string><key>ProgramArguments</key><array><string>`+app+
			`/Contents/Resources/servico.sh</string></array><key>RunAtLoad</key><true/><key>KeepAlive</key><true/></dict></plist>`), 0o644); err != nil {
			t.Fatal(err)
		}
		sh("/bin/launchctl", "bootstrap", "system", plist)
		sh("/bin/launchctl", "asuser", ana.UID, "/usr/bin/sudo", "-u", "#"+ana.UID, "/usr/bin/open", app)
		for range 30 {
			if l, err := mac.Inside(ctx, ana, app); err == nil && len(l) > 0 {
				t.Logf("aberto: %+v", l)
				return
			}
			time.Sleep(time.Second)
		}
		t.Fatal("o programa de teste não abriu")
	}

	install("0")
	antes := software()
	conferidos := 0
	for _, s := range antes {
		if s.Uninstall != protocol.UninstallApp {
			continue
		}
		p, err := jobs.UninstallParamsFor(s)
		if err != nil {
			t.Errorf("%s: %v", s.Source, err)
			continue
		}
		root, err := os.OpenRoot(appsDir)
		if err != nil {
			t.Fatal(err)
		}
		got, err := r.check(ctx, root, strings.TrimPrefix(p.Key, appsDir+"/"), p)
		_ = root.Close()
		t.Logf("%s %s: %s %v", s.Source, s.Version, got, err)
		if err == nil {
			conferidos++
		} else if !strings.Contains(err.Error(), "extensão de sistema") && !strings.Contains(err.Error(), "é da Apple") {
			t.Errorf("%s: o inventário diz que sai, e a remoção não reconhece: %v", s.Source, err)
		}
	}
	i := slices.IndexFunc(antes, func(s inventory.Software) bool { return s.Source == app })
	if i < 0 || conferidos == 0 {
		t.Fatalf("o inventário não mostra o programa de teste (conferidos: %d)", conferidos)
	}
	p, err := jobs.UninstallParamsFor(antes[i])
	if err != nil {
		t.Fatal(err)
	}
	got, err := r.Remove(ctx, 901, p)
	t.Logf("removeu: %q %v", got, err)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{app, plist, appsDir + "/" + leaving + "901"} {
		if _, err := os.Lstat(p); err == nil {
			t.Errorf("ficou: %s", p)
		}
	}
	if out, err := exec.CommandContext(ctx, "/bin/launchctl", "print", "system/"+label).CombinedOutput(); err == nil {
		t.Errorf("o serviço continua ligado:\n%s", out)
	}
	if l := r.running(ctx, app); len(l) > 0 {
		t.Errorf("processos que ficaram: %v", l)
	}
	if out := sh("/usr/sbin/pkgutil", "--pkgs"); strings.Contains(out, id) {
		t.Error("o recibo ficou")
	}
	for _, s := range software() {
		if s.Source == app || s.Name == id+".pkg" {
			t.Errorf("o inventário seguinte ainda mostra: %+v", s)
		}
	}

	// O que tem algo por salvar não fecha: nada muda, e o serviço dele continua ligado.
	install("1")
	got, err = r.Remove(ctx, 902, p)
	t.Logf("com algo por salvar: %q %v", got, err)
	if !errors.Is(err, jobs.ErrRetry) || !errors.Is(err, jobs.ErrNotStarted) {
		t.Errorf("devia voltar para outra hora: %v", err)
	}
	if _, err := os.Stat(app + "/Contents/Info.plist"); err != nil {
		t.Error("mexeu no programa que não fechou:", err)
	}
	sh("/bin/launchctl", "print", "system/"+label)
	for _, pid := range r.running(ctx, app) {
		_ = exec.Command("/bin/kill", "-KILL", pid).Run()
	}
}
