package wakereq

import (
	"crypto/ed25519"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
)

// Do computador que nunca falou ao pedido gravado, com cada motivo de não sair pelo caminho.
func TestPedidoDeLigar(t *testing.T) {
	ctx, st, agora := t.Context(), store.NewMemory(), time.Now().UTC()
	_, chave, _ := ed25519.GenerateKey(nil)
	poe := func(id, ip, mac string, repete bool) {
		t.Helper()
		if _, err := st.SaveInventory(ctx, id, protocol.InventoryReport{SchemaVersion: 1, Hash: id, OS: protocol.OSInfo{Hostname: strings.ToUpper(id)}}); err != nil {
			t.Fatal(err)
		}
		s := protocol.MachineState{CollectedAt: agora, WakeRelay: repete, Interfaces: []protocol.NetInterface{{Name: "eth0", Up: true, MAC: mac}}}
		if ip != "" {
			s.Interfaces[0].IPv4 = []string{ip}
		}
		if err := st.SaveHostState(ctx, id, &s, ""); err != nil {
			t.Fatal(err)
		}
	}
	pede := func(id string, at time.Time) Result {
		t.Helper()
		r, err := Request(ctx, st, chave, id, at, agora, "ana")
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	if _, err := Request(ctx, st, chave, "ninguem", time.Time{}, agora, "ana"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("sem estado: %v", err)
	}
	poe("alvo", "192.0.2.10/24", "00:1b:21:aa:bb:01", false)
	poe("outra-rede", "198.51.100.7/24", "00:1b:21:aa:bb:02", true)
	if r := pede("alvo", time.Time{}); ProblemText(r.Problem) != "nenhum repetidor ligado na sub-rede 192.0.2.0/24" {
		t.Errorf("só há repetidor em outra rede: %q", r.Problem)
	}
	poe("sem-placa", "192.0.2.12/24", "", false)
	if r := pede("sem-placa", time.Time{}); r.Problem != "ligar-erro=mac" || ProblemText(r.Problem) == "" {
		t.Errorf("sem placa: %q", r.Problem)
	}
	poe("vizinho", "192.0.2.11/24", "00:1b:21:aa:bb:03", true)
	marcado := agora.Add(3 * time.Hour)
	r := pede("alvo", marcado)
	if r.Problem != "" || r.ID == 0 || strings.Join(r.RelayNames, ",") != "VIZINHO" || r.Request.Network != "192.0.2.0/24" || !r.Request.RequestedAt.Equal(marcado) || len(r.Request.JobIDs) != 1 {
		t.Fatalf("pedido: %+v", r)
	}
	l, _ := st.Jobs(ctx, "vizinho", 10)
	if len(l) != 1 || l[0].NotBefore == nil || !l[0].NotBefore.Equal(marcado) || l[0].NotAfter.Sub(marcado) != ScheduledTTL {
		t.Errorf("o pacote sai na hora marcada, e vale meia hora: %+v", l)
	}
	if r := pede("alvo", time.Time{}); ProblemText(r.Problem) != "já havia um pedido de ligar em andamento" {
		t.Errorf("dois pedidos: %q", r.Problem)
	}
	if ProblemText("") != "" || ProblemText("ligar-erro=rede") == "" || ProblemText("outro=1") != "" {
		t.Error("textos")
	}
}

func TestPedidoEmAndamento(t *testing.T) {
	agora := time.Now()
	antes := func(d time.Duration) *time.Time { x := agora.Add(-d); return &x }
	for nome, c := range map[string]struct {
		r    store.WakeRequest
		quer bool
	}{
		"sem pacote, dentro do prazo": {store.WakeRequest{RequestedAt: agora.Add(-time.Hour)}, true},
		"sem pacote, vencido":         {store.WakeRequest{RequestedAt: agora.Add(-TTL)}, false},
		"pacote há pouco":             {store.WakeRequest{RequestedAt: agora.Add(-time.Hour), SentAt: antes(time.Minute)}, true},
		"pacote sem resposta":         {store.WakeRequest{RequestedAt: agora.Add(-time.Hour), SentAt: antes(Retry)}, false},
		"respondeu":                   {store.WakeRequest{RequestedAt: agora, SentAt: antes(0), AnsweredAt: antes(0)}, false},
	} {
		if got := Pending([]store.WakeRequest{c.r, {RequestedAt: agora}}, agora) != nil; got != c.quer {
			t.Errorf("%s: %v", nome, got)
		}
	}
	if Pending(nil, agora) != nil {
		t.Error("nenhum pedido")
	}
}
