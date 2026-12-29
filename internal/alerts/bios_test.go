package alerts

import (
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/bioschange"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
)

// A proteção tirada por fora avisa uma vez, por computador. O que o patchd pediu, e o que não abre nada, não avisam.
func TestAvisoDaBIOS(t *testing.T) {
	ctx, st, agora := t.Context(), store.NewMemory(), time.Now().UTC()
	for _, id := range []string{"a", "b"} {
		if _, err := st.SaveInventory(ctx, id, protocol.InventoryReport{SchemaVersion: 1, Hash: id, OS: protocol.OSInfo{Family: "windows", Hostname: "pc-" + id}}); err != nil {
			t.Fatal(err)
		}
	}
	usb := bioschange.Change{Name: "USB Storage Boot", From: "Disable", To: "Enable", Weaker: true, Cause: bioschange.Outside}
	senha := bioschange.Change{Name: bioschange.Password, From: "com senha", To: "sem senha", Weaker: true, Cause: bioschange.ByVersion}
	nosso := usb
	nosso.Cause, nosso.Job = bioschange.ByPatchd, 3
	comum := bioschange.Change{Name: "Fast Boot", From: "Enable", To: "Disable", Cause: bioschange.Outside}
	poe := func(id string, at time.Time, l ...bioschange.Change) {
		t.Helper()
		if err := st.AddBIOSChanges(ctx, id, at, l); err != nil {
			t.Fatal(err)
		}
	}
	poe("a", agora.Add(-48*time.Hour), usb) // velho
	poe("a", agora, nosso, comum)
	w := &Watcher{Store: st, Kinds: []string{KindDevices}, Now: func() time.Time { return agora }}
	if l, err := w.Preview(ctx); err != nil || len(l) != 0 {
		t.Fatalf("nada a avisar: %+v %v", l, err)
	}
	poe("a", agora, usb)
	poe("b", agora, senha)
	mail := &caixa{}
	w.Mail = mail
	if n, err := w.Step(ctx); err != nil || n != 1 {
		t.Fatalf("%d %v", n, err)
	}
	corpo := mail.msgs[0]
	for _, quer := range []string{"2 computador(es)", "pc-a · Iniciar por pendrive ou HD externo: Desligado → Ligado", "pc-b · Senha de administrador: com senha → sem senha (junto com uma versão nova da BIOS)"} {
		if !strings.Contains(corpo, quer) {
			t.Errorf("faltou %q em %s", quer, corpo)
		}
	}
	if n, err := w.Step(ctx); err != nil || n != 0 {
		t.Errorf("repetiu: %d %v", n, err)
	}
}
