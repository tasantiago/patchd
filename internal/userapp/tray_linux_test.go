package userapp

import (
	"bufio"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"
	"github.com/godbus/dbus/v5/prop"
)

// testBus sobe um dbus-daemon só para o teste e devolve o endereço.
func testBus(t *testing.T) string {
	t.Helper()
	daemon, err := exec.LookPath("dbus-daemon")
	if err != nil {
		t.Skip("sem dbus-daemon")
	}
	dir := t.TempDir()
	sock := filepath.Join(dir, "bus")
	conf := filepath.Join(dir, "bus.conf")
	if err := os.WriteFile(conf, []byte(`<!DOCTYPE busconfig PUBLIC "-//freedesktop//DTD D-Bus Bus Configuration 1.0//EN" "http://www.freedesktop.org/standards/dbus/1.0/busconfig.dtd">
<busconfig><type>session</type><listen>unix:path=`+sock+`</listen><auth>EXTERNAL</auth>
<policy context="default"><allow send_destination="*" eavesdrop="true"/><allow eavesdrop="true"/><allow own="*"/></policy></busconfig>`), 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(daemon, "--config-file="+conf, "--nofork", "--print-address")
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Skip("dbus-daemon não subiu:", err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	line, err := bufio.NewReader(out).ReadString('\n')
	if err != nil {
		t.Skip("dbus-daemon sem endereço:", err)
	}
	return strings.TrimSpace(line)
}

// watcherFalso: o org.kde.StatusNotifierWatcher de um painel.
type watcherFalso struct {
	mu    sync.Mutex
	items []string
}

func (w *watcherFalso) RegisterStatusNotifierItem(service string) *dbus.Error {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.items = append(w.items, service)
	return nil
}

func (w *watcherFalso) registered() []string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return append([]string(nil), w.items...)
}

// notificacoesFalsas: o org.freedesktop.Notifications.
type notificacoesFalsas struct {
	mu   sync.Mutex
	avis [][]string
}

func (n *notificacoesFalsas) Notify(app string, replaces uint32, icon, summary, body string, actions []string, hints map[string]dbus.Variant, timeout int32) (uint32, *dbus.Error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.avis = append(n.avis, []string{app, icon, summary, body, strings.Join(actions, ",")})
	return 7, nil
}

func esperar(t *testing.T, what string, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatalf("esperando: %s", what)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// O ícone no barramento de verdade: sem painel, ErrNoTray; com ele, registra, abre no clique,
// mostra o menu, troca o texto do Shield, avisa pelo servidor de notificações (o clique no
// aviso abre a aba) e fecha pelo menu.
func TestIconeDaBandejaNoLinux(t *testing.T) {
	addr := testBus(t)
	old := sessionBus
	t.Cleanup(func() { sessionBus = old })
	sessionBus = func() (*dbus.Conn, error) { return dbus.Connect(addr) }

	// Sem painel: ErrNoTray (a Central segue sem ícone).
	if err := runTray(context.Background(), TrayOptions{}); err != ErrNoTray {
		t.Fatalf("sem painel: %v", err)
	}

	painel, err := dbus.Connect(addr)
	if err != nil {
		t.Fatal(err)
	}
	defer painel.Close()
	w := &watcherFalso{}
	if _, err := painel.RequestName(sniWatcher, dbus.NameFlagDoNotQueue); err != nil {
		t.Fatal(err)
	}
	if err := painel.Export(w, sniWatcherPath, sniWatcher); err != nil {
		t.Fatal(err)
	}
	if _, err := prop.Export(painel, sniWatcherPath, prop.Map{sniWatcher: {"IsStatusNotifierHostRegistered": {Value: true}}}); err != nil {
		t.Fatal(err)
	}
	nf := &notificacoesFalsas{}
	if _, err := painel.RequestName(notifyName, dbus.NameFlagDoNotQueue); err != nil {
		t.Fatal(err)
	}
	if err := painel.Export(nf, notifyPath, notifyName); err != nil {
		t.Fatal(err)
	}

	var mu sync.Mutex
	var abertas []string
	notices := make(chan Notice, 2)
	done := make(chan error, 1)
	go func() {
		done <- runTray(context.Background(), TrayOptions{Tooltip: "Central de Software", Notices: notices, Open: func(tab string) {
			mu.Lock()
			defer mu.Unlock()
			abertas = append(abertas, tab)
		}})
	}()
	esperar(t, "o registro no painel", func() bool { return len(w.registered()) == 1 })
	nome := w.registered()[0]
	if !strings.HasPrefix(nome, "org.kde.StatusNotifierItem-") {
		t.Fatalf("nome: %s", nome)
	}
	item := painel.Object(nome, sniPath)
	if v, err := item.GetProperty(sniIface + ".Title"); err != nil || v.Value() != "Central de Software" {
		t.Fatalf("título: %v %v", v, err)
	}
	if v, err := item.GetProperty(sniIface + ".Menu"); err != nil || v.Value() != menuPath {
		t.Fatalf("menu: %v %v", v, err)
	}
	var icons []pixmap
	if v, err := item.GetProperty(sniIface + ".IconPixmap"); err != nil || v.Store(&icons) != nil || len(icons) != 4 || len(icons[0].Data) != 4*16*16 {
		t.Fatalf("ícones: %v %d", err, len(icons))
	}
	var intro string
	if err := item.Call("org.freedesktop.DBus.Introspectable.Introspect", 0).Store(&intro); err != nil || !strings.Contains(intro, sniIface) {
		t.Fatalf("introspecção: %v", err)
	}

	// O clique abre a página.
	if err := item.Call(sniIface+".Activate", 0, int32(10), int32(10)).Err; err != nil {
		t.Fatal(err)
	}
	esperar(t, "abrir", func() bool { mu.Lock(); defer mu.Unlock(); return len(abertas) == 1 && abertas[0] == "" })

	// O menu.
	menu := painel.Object(nome, menuPath)
	var rev uint32
	var layout menuLayout
	if err := menu.Call(menuIface+".GetLayout", 0, int32(0), int32(-1), []string{}).Store(&rev, &layout); err != nil {
		t.Fatal(err)
	}
	if len(layout.Children) != 3 {
		t.Fatalf("menu: %+v", layout)
	}
	var first menuLayout
	if err := dbus.Store([]any{layout.Children[0].Value()}, &first); err != nil || first.Props["label"].Value() != "Abrir "+Title {
		t.Fatalf("primeiro item: %+v %v", first, err)
	}

	// O Shield no texto e o aviso pelo servidor de notificações.
	notices <- Notice{Updates: []string{"Firefox <beta>"}, Tip: "Minha Proteção: 80%"}
	esperar(t, "o aviso", func() bool { nf.mu.Lock(); defer nf.mu.Unlock(); return len(nf.avis) == 1 })
	nf.mu.Lock()
	aviso := nf.avis[0]
	nf.mu.Unlock()
	if aviso[1] != trayIconName || !strings.Contains(aviso[3], "Firefox &lt;beta&gt;") || aviso[4] != "default,Abrir" {
		t.Fatalf("aviso: %q", aviso)
	}
	var tip toolTip
	esperar(t, "o texto do Shield", func() bool {
		v, err := item.GetProperty(sniIface + ".ToolTip")
		return err == nil && v.Store(&tip) == nil && tip.Text == "Minha Proteção: 80%"
	})
	// O clique no aviso abre a aba dele.
	if err := painel.Emit(notifyPath, notifyName+".ActionInvoked", uint32(7), "default"); err != nil {
		t.Fatal(err)
	}
	quer := Notice{Updates: []string{"Firefox <beta>"}}.Tab()
	esperar(t, "abrir a aba do aviso", func() bool { mu.Lock(); defer mu.Unlock(); return len(abertas) == 2 && abertas[1] == quer })

	// "Fechar este ícone".
	if err := menu.Call(menuIface+".Event", 0, menuQuit, "clicked", dbus.MakeVariant(""), uint32(0)).Err; err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("o ícone não fechou pelo menu")
	}
}
