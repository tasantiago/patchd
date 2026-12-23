package macinstall

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/hoststate"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/macsession"
	"github.com/tasantiago/patchd/internal/platform"
)

// O programa de teste: fecha quando pedem, ou não (PRESO), como o que tem algo por salvar.
const programaDeTeste = `#import <Cocoa/Cocoa.h>
@interface D : NSObject <NSApplicationDelegate> @end
@implementation D
- (NSApplicationTerminateReply)applicationShouldTerminate:(NSApplication *)a { return PRESO ? NSTerminateCancel : NSTerminateNow; }
@end
int main(void) { @autoreleasepool { NSApplication *a = [NSApplication sharedApplication]; static D *d; d = [D new]; a.delegate = d; [a run]; } return 0; }`

// Num Mac de verdade: um programa aberto na sessão de uma pessoa, com o executável de outro nome, e um roteiro no lugar do Installomator.
func TestFechaComAvisoDeVerdade(t *testing.T) {
	if os.Geteuid() != 0 || os.Getenv("PATCHD_TEST_CORRECOES") != "1" {
		t.Skip("precisa de root e de um Mac descartável (PATCHD_TEST_CORRECOES=1)")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Minute)
	defer cancel()
	sh := func(name string, args ...string) {
		t.Helper()
		if out, err := exec.CommandContext(ctx, name, args...).CombinedOutput(); err != nil {
			t.Fatalf("%s %q: %v\n%s", name, args, err, out)
		}
	}
	mac := macsession.Mac{Run: platform.ExecRunner{Timeout: time.Minute}, Users: hoststate.LoggedUsers}
	pessoas, err := mac.Sessions(ctx)
	if err != nil || len(pessoas) == 0 {
		t.Fatalf("sem uma sessão gráfica para o teste: %+v %v", pessoas, err)
	}

	const app, exe = "/Applications/Aviso do patchd.app", "/Applications/Aviso do patchd.app/Contents/MacOS/principal"
	mata := func() { _ = exec.Command("/usr/bin/pkill", "-KILL", "-f", exe).Run() }
	t.Cleanup(func() { mata(); _ = os.RemoveAll(app) })
	abre := func(preso string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(exe), 0o755); err != nil {
			t.Fatal(err)
		}
		fonte := filepath.Join(t.TempDir(), "main.m")
		for f, b := range map[string]string{fonte: programaDeTeste, app + "/Contents/Info.plist": `<?xml version="1.0" encoding="UTF-8"?><plist version="1.0"><dict><key>CFBundleIdentifier</key><string>com.exemplo.aviso-patchd</string><key>CFBundleShortVersionString</key><string>1.2</string><key>CFBundleExecutable</key><string>principal</string><key>CFBundlePackageType</key><string>APPL</string></dict></plist>`} {
			if err := os.WriteFile(f, []byte(b), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		sh("/usr/bin/clang", "-fobjc-arc", "-framework", "Cocoa", "-DPRESO="+preso, "-o", exe, fonte)
		sh("/usr/bin/codesign", "--force", "--deep", "-s", "-", app)
		sh("/bin/launchctl", "asuser", pessoas[0].UID, "/usr/bin/sudo", "-u", "#"+pessoas[0].UID, "/usr/bin/open", app)
		for range 30 {
			if l, err := mac.Inside(ctx, pessoas[0], app); err == nil && len(l) > 0 {
				return
			}
			time.Sleep(time.Second)
		}
		t.Fatal("o programa de teste não abriu")
	}

	// O roteiro anota se o programa ainda estava aberto na hora da troca.
	marca := filepath.Join(t.TempDir(), "instalou")
	roteiro := []byte("#!/bin/zsh\nlabel=$1\ncase $label in\navisodopatchd)\n    name=\"Aviso do patchd\"\n    type=\"dmg\"\n    ;;\n*)\n    exit 1\n    ;;\nesac\n" +
		"if /usr/bin/pgrep -qf \"" + exe + "\"; then echo aberto; else echo fechado; fi > \"" + marca + "\"\necho \"All done!\"\n")
	soma := sha256.Sum256(roteiro)
	aviso := ""
	e := &Executor{Dir: t.TempDir(), Shell: "/bin/zsh", Root: "/",
		Download: func(_ context.Context, _ string, w io.Writer, _ int64) (int64, error) {
			return io.Copy(w, bytes.NewReader(roteiro))
		},
		Closer: &Closer{Mac: mac, Tell: func(_ context.Context, _, texto string) (string, error) { aviso = texto; return "", nil },
			Sleep: func(ctx context.Context, d time.Duration) bool {
				time.Sleep(min(d, time.Second))
				return ctx.Err() == nil
			}}}
	pede := func(fecha bool) (detalhe, instalou string, err error) {
		t.Helper()
		p := jobs.ThirdPartyParams{App: "aviso", Version: "2.0", SHA256: hex.EncodeToString(soma[:]), Size: int64(len(roteiro)), Installer: jobs.InstallerInstallomator, Args: []string{"avisodopatchd"}}
		if fecha {
			p.Close = &jobs.CloseApps{NoticeMinutes: 5}
		}
		_ = os.Remove(marca)
		detalhe, err = e.Install(ctx, 1, p)
		b, _ := os.ReadFile(marca)
		t.Logf("%q %v; na hora da troca: %q", detalhe, err, b)
		return detalhe, strings.TrimSpace(string(b)), err
	}
	esperaAberto := func() bool {
		for range 20 {
			if open, err := Open(ctx, []string{exe}, nil); open && err == nil {
				return true
			}
			time.Sleep(time.Second)
		}
		return false
	}

	abre("0")
	_, instalou, err := pede(false)
	var aberto *jobs.OpenError
	if !errors.Is(err, jobs.ErrRetry) || !errors.As(err, &aberto) || !slices.Equal(aberto.Names, []string{exe}) || !strings.Contains(err.Error(), "programa aberto (Aviso do patchd)") || instalou != "" {
		t.Fatalf("aberto, e a campanha não pede para fechar: %v", err)
	}
	if open, err := Open(ctx, aberto.Names, nil); !open || err != nil {
		t.Errorf("a vigia não vê o programa aberto: %t %v", open, err)
	}
	detalhe, instalou, err := pede(true)
	if err != nil || instalou != "fechado" || !strings.HasPrefix(detalhe, "Aviso do patchd estava aberto e fechou, com aviso de 5 min; ") || !strings.Contains(aviso, "Aviso do patchd fecha sozinho às ") {
		t.Errorf("fechar com aviso: %q %v; na hora da troca: %q; aviso: %q", detalhe, err, instalou, aviso)
	}
	if !esperaAberto() {
		t.Error("o programa que o agente fechou não abriu de novo")
	}
	if l, err := mac.Inside(ctx, pessoas[0], app); err != nil || len(l) == 0 {
		t.Errorf("abriu fora da sessão da pessoa: %+v %v", l, err)
	}

	mata()
	time.Sleep(2 * time.Second)
	if open, err := Open(ctx, aberto.Names, nil); open || err != nil {
		t.Errorf("a vigia ainda vê o programa que fechou: %t %v", open, err)
	}
	abre("1")
	if _, instalou, err = pede(true); !errors.Is(err, jobs.ErrRetry) || !strings.Contains(err.Error(), "pode haver algo por salvar") || instalou != "" {
		t.Errorf("com algo por salvar: %v; na hora da troca: %q", err, instalou)
	}
	if open, err := Open(ctx, aberto.Names, nil); !open || err != nil {
		t.Errorf("o que tem algo por salvar foi fechado: %t %v", open, err)
	}
}
