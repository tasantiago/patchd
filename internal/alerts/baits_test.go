package alerts

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
)

func TestAvisoDaIsca(t *testing.T) {
	ctx := context.Background()
	st := store.NewMemory()
	agora := time.Now().UTC()
	cx := &caixaUrgente{}
	w := &Watcher{Store: st, Mail: cx, Kinds: []string{KindCampaigns}, PublicURL: "https://patchd.exemplo.local:8443", Now: func() time.Time { return agora }}
	salva := func(id string, h protocol.BaitHit) {
		_, _ = st.SaveInventory(ctx, id, protocol.InventoryReport{SchemaVersion: 1, Hash: id, OS: protocol.OSInfo{Hostname: strings.ToUpper(id)}})
		_, _ = st.SaveBaitHits(ctx, id, []protocol.BaitHit{h}, agora)
	}
	salva("note-0001", protocol.BaitHit{At: agora, Folder: `C:\Users\ana\0-patchd-nao-apagar`, What: []string{"fotos.jpg: conteúdo trocado"},
		Writers: []protocol.BaitWriter{{Name: "cifra.exe", PID: 7, Bytes: 50 << 20}}})
	for range 2 {
		if _, err := w.Step(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if len(cx.msgs) != 1 || cx.urgentes != 1 {
		t.Fatalf("%d mensagens, %d urgentes", len(cx.msgs), cx.urgentes)
	}
	for _, quer := range []string{"🚨 Possível sequestro de arquivos: NOTE-0001", "cifra.exe (PID 7", "continua na rede: isole agora", "/painel/maquinas/note-0001?aba=seguranca"} {
		if !strings.Contains(cx.msgs[0], quer) {
			t.Errorf("sem %q: %q", quer, cx.msgs[0])
		}
	}
	salva("note-0002", protocol.BaitHit{At: agora, Folder: "a", What: []string{"x"}, Isolated: true})
	salva("note-0003", protocol.BaitHit{At: agora, Folder: "b", What: []string{"y"}, Error: "sem firewall"})
	_, _ = w.Step(ctx)
	if m := cx.msgs[len(cx.msgs)-1]; len(cx.msgs) != 2 || !strings.Contains(m, "2 computadores") || !strings.Contains(m, "ataque em andamento") || !strings.Contains(m, "NÃO conseguiu isolar") {
		t.Errorf("dois: %q", m)
	}
}

func TestCampainhaNaoEspera(t *testing.T) {
	b := NewBell(2)
	b.Ring()
	b.Ring() // ninguém leu ainda: não trava
	for i, c := range b {
		select {
		case <-c:
		default:
			t.Errorf("a campainha %d não tocou", i)
		}
	}
	Bell(nil).Ring()
}
