package alerts

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
)

func TestAvisosDaRecuperacao(t *testing.T) {
	agora := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
	marcados := map[string]bool{}
	enviado := func(k []string) (map[string]bool, error) {
		out := map[string]bool{}
		for _, x := range k {
			out[x] = marcados[x]
		}
		return out, nil
	}
	r := func(id int, problema string, ha time.Duration, voltou bool) store.Recovery {
		x := store.Recovery{MachineID: fmt.Sprintf("m%d", id), Hostname: fmt.Sprintf("LAB-%02d", id), ReportedAt: agora, LastSeenAt: agora.Add(-ha - time.Minute),
			RecoveryIncident: protocol.RecoveryIncident{Since: agora.Add(-ha), Problem: problema, Tries: 2}}
		if voltou {
			f := x.Since.Add(6 * time.Minute)
			x.FixedAt, x.Ours, x.LastSeenAt = &f, true, agora
		}
		return x
	}
	avisa := func(quer int, l ...store.Recovery) string {
		t.Helper()
		n, err := RecoveryNotices(l, agora.Format("2006-01-02"), enviado, agora)
		if err != nil || len(n) != quer {
			t.Fatalf("%d avisos, %v: %+v", len(n), err, n)
		}
		var b strings.Builder
		for _, x := range n {
			for _, k := range x.Keys {
				marcados[k] = true
			}
			fmt.Fprintf(&b, "%s\n%s\n%s\n---\n", x.Subject, x.Body, x.Path)
		}
		return b.String()
	}
	tem := func(b string, trechos ...string) {
		t.Helper()
		for _, tr := range trechos {
			if !strings.Contains(b, tr) {
				t.Errorf("faltou %q em\n%s", tr, b)
			}
		}
	}

	// O que voltou sozinho, o que ainda está nas primeiras tentativas e o que já voltou a falar não são aviso.
	falou := r(3, protocol.RecoveryStopped, 2*time.Hour, false)
	falou.LastSeenAt = agora.Add(time.Minute)
	avisa(0, r(1, protocol.RecoveryStopped, time.Hour, true), r(2, protocol.RecoveryStopped, 10*time.Minute, false), falou, r(4, protocol.RecoveryNoProgram, time.Hour, true))

	preso := r(5, protocol.RecoveryNoProgram, time.Hour, false)
	preso.Why, preso.Failure = "o arquivo não está lá", "acesso negado\nde novo"
	b := avisa(1, preso)
	tem(b, "O agente não consegue voltar em 1 computador\n", "- LAB-05 · 29/12 11:00 UTC · o programa sumiu do computador (acesso negado de novo)", "ver=recuperacao")
	avisa(0, preso, r(6, protocol.RecoveryStopped, time.Hour, false)) // um por dia
	agora = agora.Add(24 * time.Hour)
	preso.ReportedAt = agora
	b = avisa(1, preso, r(6, protocol.RecoveryStopped, time.Hour, false))
	if tem(b, "em 2 computadores (1 desde o último aviso)", "LAB-06"); strings.Contains(b, "LAB-05") {
		t.Errorf("repetiu:\n%s", b)
	}
	agora = agora.Add(24 * time.Hour)

	// Vários sem o programa, mesmo os que voltaram: a causa é uma só.
	b = avisa(1, r(10, protocol.RecoveryNoProgram, time.Hour, true), r(11, protocol.RecoveryNoProgram, time.Hour, true), r(12, protocol.RecoveryNoProgram, time.Hour, true), r(12, protocol.RecoveryNoProgram, 2*time.Hour, true))
	tem(b, "O programa do agente sumiu de 3 computadores\n", "alarme falso", "peça a exceção")

	b = avisa(1, r(20, protocol.RecoveryUpdate, time.Hour, true))
	tem(b, "não ficou de pé em 1 computador\n", "Não a publique")

	// O mesmo, a toda hora; no dia seguinte, com mais uma, não repete.
	sempre := func() []store.Recovery {
		return []store.Recovery{r(30, protocol.RecoveryStopped, time.Hour, true), r(30, protocol.RecoveryDisabled, 20*time.Hour, true), r(30, protocol.RecoveryStopped, 50*time.Hour, true), r(30, protocol.RecoveryStopped, 60*time.Hour, true)}
	}
	b = avisa(1, sempre()...)
	if tem(b, "para a toda hora em 1 computador\n", "service pause"); strings.Count(b, "LAB-30") != 1 {
		t.Errorf("uma linha por computador:\n%s", b)
	}
	agora = agora.Add(24 * time.Hour)
	avisa(0, sempre()...)
	avisa(0, r(31, protocol.RecoveryStopped, time.Hour, true), r(31, protocol.RecoveryStopped, 2*time.Hour, true), r(31, protocol.RecoveryStopped, 8*24*time.Hour, true))
}

// Pelo caminho inteiro: do que o computador contou ao e-mail, uma vez.
func TestAvisoDaRecuperacaoPorEmail(t *testing.T) {
	ctx, st := context.Background(), store.NewMemory()
	agora := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
	st.SetClock(func() time.Time { return agora })
	if _, err := st.SaveInventory(ctx, "m1", protocol.InventoryReport{Hash: "h", OS: protocol.OSInfo{Hostname: "LAB-01"}}); err != nil {
		t.Fatal(err)
	}
	cx := &caixa{}
	w := &Watcher{Store: st, Mail: cx, Kinds: []string{KindEnroll}, PublicURL: "https://patchd.exemplo.local:8443", Now: func() time.Time { return agora }}
	agora = agora.Add(time.Hour)
	if err := st.SaveRecoveries(ctx, "m1", []protocol.RecoveryIncident{{Since: agora.Add(-50 * time.Minute), Problem: protocol.RecoveryBlocked}}, agora); err != nil {
		t.Fatal(err)
	}
	for _, quer := range []int{1, 0} {
		if n, err := w.Step(ctx); err != nil || n != quer {
			t.Fatalf("%d, %v: %q", n, err, cx.msgs)
		}
	}
	if m := strings.Join(cx.msgs, ""); !strings.Contains(m, "LAB-01") || !strings.Contains(m, "bloqueado de propósito") || !strings.Contains(m, "https://patchd.exemplo.local:8443/painel/inventario/sem-agente?ver=recuperacao#recuperacao") {
		t.Error(m)
	}
}
