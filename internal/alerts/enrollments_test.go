package alerts

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/identity"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
)

// Quem não consegue se registrar vira um aviso por token, com quem é novo, no máximo um por dia; o que se resolveu em minutos, ou já foi renovado,
// não vira.
func TestAvisoDosRegistrosRecusados(t *testing.T) {
	ctx := context.Background()
	st := store.NewMemory()
	agora := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)
	st.SetClock(func() time.Time { return agora })
	cx := &caixa{}
	w := &Watcher{Store: st, Mail: cx, Kinds: []string{KindEnroll}, PublicURL: "https://patchd.exemplo.local:8443", Now: func() time.Time { return agora }}
	passo := func(quer int) []string {
		t.Helper()
		cx.msgs = nil
		if n, err := w.Step(ctx); err != nil || n != quer {
			t.Fatalf("%d aviso(s), %v: %q", n, err, cx.msgs)
		}
		return cx.msgs
	}
	cria := func(nota string, vence time.Time, usos int) int64 {
		t.Helper()
		_, hash := identity.NewSecret(identity.EnrollmentPrefix)
		id, err := st.CreateEnrollmentToken(ctx, hash, nota, vence, usos)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	recusa := func(n int, tok int64, motivo string) {
		t.Helper()
		if err := st.NoteRefusedEnrollment(ctx, identity.RefusedEnrollment{Computer: fmt.Sprintf("hw:%d-%d", tok, n), TokenID: tok, Reason: motivo, Hostname: fmt.Sprintf("LAB-%02d", n),
			OSFamily: "windows", Address: "192.0.2.10", LastAt: agora}); err != nil {
			t.Fatal(err)
		}
	}
	gpo := cria("GPO", agora.Add(-time.Hour), 50)
	passo(0)

	// Uma recusa de agora ainda não é aviso: quem está na frente do computador pode já estar resolvendo.
	recusa(1, gpo, identity.RefusedExpired)
	passo(0)
	agora = agora.Add(11 * time.Minute)
	recusa(1, gpo, identity.RefusedExpired)
	recusa(2, gpo, identity.RefusedExpired) // este acabou de aparecer: fica para o próximo
	m := passo(1)[0]
	for _, tr := range []string{"1 computador não consegue se registrar\nO token 1 (GPO) venceu em 28/12 11:00 UTC, e 1 computador tenta se registrar com ele:\n\n- LAB-01 · Windows · 192.0.2.10\n\nRenove o token",
		"https://patchd.exemplo.local:8443/painel/configuracao?aba=agente#recusados"} {
		if !strings.Contains(m, tr) {
			t.Errorf("faltou %q em\n%s", tr, m)
		}
	}
	// No mesmo dia, mais nada, mesmo com gente nova.
	agora = agora.Add(6 * time.Hour)
	for i := 1; i <= 25; i++ {
		recusa(i, gpo, identity.RefusedExpired)
	}
	agora = agora.Add(15 * time.Minute)
	passo(0)
	// No dia seguinte, os novos, com quantos esperam ao todo.
	agora = agora.Add(17 * time.Hour)
	m = passo(1)[0]
	if !strings.HasPrefix(m, "25 computadores não conseguem se registrar\n") || !strings.Contains(m, "25 computadores tentam se registrar com ele (24 desde o último aviso):") ||
		!strings.Contains(m, "… e mais 4.") || strings.Contains(m, "LAB-01 ") {
		t.Errorf("o segundo dia:\n%s", m)
	}
	// Um dia depois, os mesmos: não é novidade.
	agora = agora.Add(24 * time.Hour)
	for i := 1; i <= 25; i++ {
		recusa(i, gpo, identity.RefusedExpired)
	}
	passo(0)

	// Renovado antes do aviso, não avisa; revogado e desconhecido dizem o que fazer, e a linha diz quem veio pelo relé.
	outro := cria("", agora.Add(-time.Hour), 1)
	recusa(1, outro, identity.RefusedExpired)
	rev := cria("piloto", agora.Add(time.Hour), 9)
	recusa(1, rev, identity.RefusedRevoked)
	if _, err := st.RevokeEnrollmentToken(ctx, rev); err != nil {
		t.Fatal(err)
	}
	recusa(1, 0, identity.RefusedUnknown)
	comum := cria("", agora.Add(-time.Hour), 9)
	if err := st.NoteRefusedEnrollment(ctx, identity.RefusedEnrollment{Computer: "hw:rele", TokenID: comum, Reason: identity.RefusedExpired, Hostname: "NOTE-01", OSFamily: "linux", ViaRelay: true, LastAt: agora}); err != nil {
		t.Fatal(err)
	}
	if ok, err := st.RenewEnrollmentToken(ctx, outro, agora.Add(time.Hour), 1); err != nil || !ok {
		t.Fatal(ok, err)
	}
	agora = agora.Add(12 * time.Minute)
	todos := strings.Join(passo(3), "\n---\n")
	for _, tr := range []string{"O token 3 (piloto) foi revogado em ", "Este token não volta.", "O token de um instalador não é deste servidor, e 1 computador", "crie um token, baixe o instalador",
		"O token 4 venceu em ", "- NOTE-01 · Linux · pelo relé"} {
		if !strings.Contains(todos, tr) {
			t.Errorf("faltou %q em\n%s", tr, todos)
		}
	}
	// Quem parou de tentar há mais de um dia não volta à conversa.
	agora = agora.Add(25 * time.Hour)
	passo(0)
}

// O token do instalador em uso avisa antes de vencer, uma vez por prazo. O que ninguém usou, o de um computador só e o de prazo curto, não.
func TestAvisoDoTokenQueVaiVencer(t *testing.T) {
	ctx := context.Background()
	st := store.NewMemory()
	inicio := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	agora := inicio
	st.SetClock(func() time.Time { return agora })
	cx := &caixa{}
	w := &Watcher{Store: st, Mail: cx, Kinds: []string{KindEnroll}, Now: func() time.Time { return agora }}
	cria := func(nota string, dias, usos, entram int) int64 {
		t.Helper()
		_, hash := identity.NewSecret(identity.EnrollmentPrefix)
		vence := time.Time{}
		if dias > 0 {
			vence = agora.AddDate(0, 0, dias)
		}
		id, err := st.CreateEnrollmentToken(ctx, hash, nota, vence, usos)
		if err != nil {
			t.Fatal(err)
		}
		for range entram {
			_, cred := identity.NewSecret(identity.CredentialPrefix)
			if _, err := st.Enroll(ctx, hash, identity.NewMachine{ID: identity.NewMachineID(), CredentialHash: cred}); err != nil {
				t.Fatal(err)
			}
		}
		return id
	}
	gpo := cria("GPO", 30, 50, 3)
	cria("ninguém usou", 30, 50, 0)
	cria("um só", 30, 1, 1)
	cria("sem vencimento", 0, 0, 2)
	agora = inicio.AddDate(0, 0, 22)
	cria("de um dia", 1, 50, 2)
	passo := func(dias int, quer ...string) {
		t.Helper()
		agora = inicio.AddDate(0, 0, dias).Add(time.Hour)
		cx.msgs = nil
		if n, err := w.Step(ctx); err != nil || n != min(1, len(quer)) {
			t.Fatalf("dia %d: %d aviso(s), %v: %q", dias, n, err, cx.msgs)
		}
		for _, tr := range quer {
			if !strings.Contains(cx.msgs[0], tr) {
				t.Errorf("dia %d: faltou %q em\n%s", dias, tr, cx.msgs[0])
			}
		}
	}
	passo(22)
	passo(23, "O token 1 vence em 6 dias\n", "O token 1 (GPO) vence em 31/12 12:00 UTC. 3 computadores já se registraram com ele, o último em 01/12 12:00 UTC.", "ele continua o mesmo", "Se não está mais, deixe vencer.")
	passo(24)
	// Renovado por 7 dias, só volta a avisar no fim do prazo novo.
	if ok, err := st.RenewEnrollmentToken(ctx, gpo, agora.AddDate(0, 0, 7), 10); err != nil || !ok {
		t.Fatal(ok, err)
	}
	passo(25)
	passo(30, "O token 1 vence em 1 dia\n")
	passo(31)
	passo(32) // venceu, e ninguém tentou
}

// O banco falhando não perde o aviso: volta na próxima passada.
func TestAvisoDosRegistrosComOBancoFalhando(t *testing.T) {
	st := &recusadosQuebrados{Memory: store.NewMemory(), err: errors.New("sem banco")}
	w := &Watcher{Store: st, Mail: &caixa{}, Kinds: []string{KindEnroll}, Now: time.Now}
	if _, err := w.Step(context.Background()); err == nil || !strings.Contains(err.Error(), "registros recusados: sem banco") {
		t.Error(err)
	}
}

type recusadosQuebrados struct {
	*store.Memory
	err error
}

func (r *recusadosQuebrados) RefusedEnrollments(context.Context) ([]identity.RefusedEnrollment, error) {
	return nil, r.err
}

// A Central que some de um computador ou dois fica na página; de três em diante, o canal avisa, uma vez por dia, com quem é novo.
func TestAvisoDaCentralQueSome(t *testing.T) {
	ctx := context.Background()
	st := store.NewMemory()
	agora := time.Date(2026, 12, 28, 14, 0, 0, 0, time.UTC)
	some := func(n int, desde time.Time) {
		t.Helper()
		st.SetClock(func() time.Time { return agora })
		id := fmt.Sprintf("60ef97e4-%04d", n)
		if _, err := st.SaveInventory(ctx, id, protocol.InventoryReport{SchemaVersion: 1, Hash: id, OS: protocol.OSInfo{Hostname: fmt.Sprintf("LAB-%02d", n)}}); err != nil {
			t.Fatal(err)
		}
		if _, err := st.CheckIn(ctx, id, "v0.91.0", id, true); err != nil {
			t.Fatal(err)
		}
		if err := st.SaveHostState(ctx, id, &protocol.MachineState{Central: &protocol.CentralGone{Since: desde}}, ""); err != nil {
			t.Fatal(err)
		}
	}
	ja := map[string]bool{}
	passo := func() []EnrollNotice {
		t.Helper()
		l, err := EnrollNotices(ctx, st, func([]string) (map[string]bool, error) { return ja, nil }, agora)
		if err != nil {
			t.Fatal(err)
		}
		for _, n := range l {
			for _, k := range n.Keys {
				ja[k] = true
			}
		}
		return l
	}
	some(1, agora.Add(-time.Hour))
	some(2, agora.Add(-2*time.Hour))
	some(9, agora.Add(-10*24*time.Hour)) // o de antes não é notícia
	if l := passo(); len(l) != 0 {
		t.Fatalf("dois computadores: %+v", l)
	}
	some(3, agora.Add(-30*time.Minute))
	l := passo()
	if len(l) != 1 || l[0].Subject != "A Central sumiu de 3 computadores" || l[0].Icon != "🛡" || l[0].TokenID != 0 || l[0].Path != "/painel/inventario/sem-agente?ver=sem-central" ||
		!strings.HasPrefix(l[0].Body, "O arquivo da Central sumiu de 3 computadores. Em geral é o antivírus, com um alarme falso:\n\n- LAB-03 · agente v0.91.0 · 28/12 13:30 UTC\n- LAB-01 · ") ||
		!strings.Contains(l[0].Body, "não a publique para mais gente") || strings.Contains(l[0].Body, "LAB-09") {
		t.Fatalf("%+v", l)
	}
	for i := 4; i < 30; i++ {
		some(i, agora)
	}
	if l := passo(); len(l) != 0 {
		t.Errorf("no mesmo dia, outro aviso: %+v", l)
	}
	agora = agora.Add(24 * time.Hour)
	if l := passo(); len(l) != 1 || l[0].Subject != "A Central sumiu de 29 computadores" || !strings.Contains(l[0].Body, "(26 desde o último aviso)") || !strings.Contains(l[0].Body, "… e mais 6.") || strings.Contains(l[0].Body, "LAB-01 ") {
		t.Errorf("no dia seguinte: %+v", l)
	}
	agora = agora.Add(24 * time.Hour)
	if l := passo(); len(l) != 0 {
		t.Errorf("ninguém novo: %+v", l)
	}
}
