package store

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/protocol"
)

type contratoConversa interface {
	SaveInventory(ctx context.Context, machineID string, r protocol.InventoryReport) (bool, error)
	RetireMachine(ctx context.Context, id, reason, by string) (bool, error)
	OpenTalk(ctx context.Context, t Talk, text string) (int64, bool, error)
	Talks(ctx context.Context, f TalkFilter) ([]Talk, error)
	Talk(ctx context.Context, id int64) (Talk, []protocol.TalkLine, bool, error)
	SayTalk(ctx context.Context, id int64, l protocol.TalkLine) (bool, error)
	MeetTalk(ctx context.Context, id int64, machineID, account, name string, shown, busy bool, now time.Time) (bool, error)
	NoticeTalk(ctx context.Context, id int64, now time.Time) error
	NudgeTalk(ctx context.Context, id int64, now time.Time) (bool, error)
	CloseTalk(ctx context.Context, id int64, by, outcome string, now time.Time) (bool, error)
	CloseIdleTalks(ctx context.Context, now time.Time) error
	TalkAccessed(ctx context.Context, id int64, now time.Time) error
	CountTalks(ctx context.Context, since time.Time) (TalkCounts, error)
}

const (
	conversaA = "60ef97e4-0011"
	conversaB = "60ef97e4-0012"
	conversaC = "60ef97e4-0013"
)

func testarConversas(t *testing.T, st contratoConversa) {
	ctx := context.Background()
	agora := time.Now().UTC().Truncate(time.Second)
	for id, nome := range map[string]string{conversaA: "LAB-01", conversaB: "LAB-02", conversaC: "LAB-03"} {
		if _, err := st.SaveInventory(ctx, id, protocol.InventoryReport{SchemaVersion: 1, Hash: "sha256:" + id, CollectedAt: agora, OS: protocol.OSInfo{Hostname: nome}}); err != nil {
			t.Fatal(err)
		}
	}
	if ok, err := st.RetireMachine(ctx, conversaC, "trocada", "ana"); err != nil || !ok {
		t.Fatal(ok, err)
	}
	abre := func(m, target string) int64 {
		t.Helper()
		id, ok, err := st.OpenTalk(ctx, Talk{MachineID: m, OpenedBy: "tecnico", OpenedAt: agora, Target: target}, "Bom dia\x00")
		if err != nil || !ok || id <= 0 {
			t.Fatal(id, ok, err)
		}
		return id
	}
	encontra := func(id int64, m, conta string, shown, busy bool, em time.Time) bool {
		t.Helper()
		ok, err := st.MeetTalk(ctx, id, m, conta, "", shown, busy, em)
		if err != nil {
			t.Fatal(err)
		}
		return ok
	}
	le := func(id int64) (Talk, []protocol.TalkLine) {
		t.Helper()
		c, l, ok, err := st.Talk(ctx, id)
		if err != nil || !ok {
			t.Fatal(ok, err)
		}
		return c, l
	}

	for _, m := range []string{conversaC, "nao-existe"} {
		if _, ok, err := st.OpenTalk(ctx, Talk{MachineID: m, OpenedBy: "tecnico", OpenedAt: agora}, "Oi"); ok || err != nil {
			t.Errorf("%s: %v %v", m, ok, err)
		}
	}
	if _, _, ok, err := st.Talk(ctx, 999); ok || err != nil {
		t.Error("conversa que não existe", ok, err)
	}
	id := abre(conversaA, "")
	if _, _, err := st.OpenTalk(ctx, Talk{MachineID: conversaA, OpenedBy: "outro", OpenedAt: agora}, "Oi"); !errors.Is(err, ErrTalkOpen) {
		t.Errorf("duas no mesmo computador: %v", err)
	}
	c, l := le(id)
	if c.Hostname != "LAB-01" || c.OpenedBy != "tecnico" || !c.Open() || c.SeenAt != nil || c.Account != "" || len(l) != 1 || l[0].From != protocol.TalkIT || l[0].By != "tecnico" ||
		!strings.HasPrefix(l[0].Text, "Bom dia") || strings.Contains(l[0].Text, "\x00") {
		t.Fatalf("%+v %+v", c, l)
	}

	// A primeira conta fica com ela, e só ela; outro computador não entra.
	if encontra(id, conversaB, `EXEMPLO\ana.souza`, true, false, agora) {
		t.Error("outro computador leu a conversa")
	}
	if !encontra(id, conversaA, `EXEMPLO\ana.souza`, false, true, agora.Add(time.Second)) {
		t.Fatal("quem recebeu não entrou")
	}
	if c, _ := le(id); c.SeenAt != nil || c.BusyAt == nil || c.Account != `EXEMPLO\ana.souza` {
		t.Errorf("com a apresentação: %+v", c)
	}
	if !encontra(id, conversaA, `exemplo\ANA.souza`, true, false, agora.Add(2*time.Second)) || encontra(id, conversaA, `EXEMPLO\bia`, true, false, agora) {
		t.Error("a conta errada, ou a certa recusada")
	}
	encontra(id, conversaA, `EXEMPLO\ana.souza`, true, false, agora.Add(5*time.Second))
	if c, _ := le(id); c.SeenAt == nil || !c.SeenAt.Equal(agora.Add(2*time.Second)) || c.PersonAt == nil || !c.PersonAt.Equal(agora.Add(5*time.Second)) || c.BusyAt != nil {
		t.Errorf("a página aberta: %+v", c)
	}

	// Percebeu, e o técnico chama a atenção, com o intervalo entre uma vez e outra.
	chama := func(em time.Time) bool {
		t.Helper()
		ok, err := st.NudgeTalk(ctx, id, em)
		if err != nil {
			t.Fatal(err)
		}
		return ok
	}
	if !chama(agora) || chama(agora.Add(TalkNudgeEvery-time.Second)) || !chama(agora.Add(TalkNudgeEvery)) {
		t.Error("o intervalo entre as chamadas")
	}
	if c, _ := le(id); c.NoticedAt != nil || c.Nudges != 2 || c.NudgedAt == nil || !c.NudgedAt.Equal(agora.Add(TalkNudgeEvery)) {
		t.Errorf("chamou a atenção: %+v", c)
	}
	percebe := agora.Add(20 * time.Second)
	if err := st.NoticeTalk(ctx, id, percebe); err != nil {
		t.Fatal(err)
	}
	if c, _ := le(id); c.NoticedAt == nil || !c.NoticedAt.Equal(percebe) {
		t.Errorf("percebeu: %+v", c)
	}

	for i, quem := range []string{protocol.TalkPerson, protocol.TalkIT, protocol.TalkNote} {
		if ok, err := st.SayTalk(ctx, id, protocol.TalkLine{At: agora.Add(time.Duration(i) * time.Minute), From: quem, By: "x", Text: "linha " + quem}); err != nil || !ok {
			t.Fatal(ok, err)
		}
	}
	c, l = le(id)
	if len(l) != 4 || l[1].Text != "linha pessoa" || l[3].From != protocol.TalkNote || l[3].ID <= l[2].ID || c.PersonLines != 1 || !c.LastAt.Equal(agora.Add(2*time.Minute)) {
		t.Fatalf("%+v %+v", c, l)
	}
	for range protocol.MaxTalkLines - 4 {
		if ok, err := st.SayTalk(ctx, id, protocol.TalkLine{At: agora, From: protocol.TalkIT, Text: "x"}); err != nil || !ok {
			t.Fatal(ok, err)
		}
	}
	if ok, err := st.SayTalk(ctx, id, protocol.TalkLine{At: agora, From: protocol.TalkIT, Text: "x"}); err != nil || ok {
		t.Error("passou do teto", ok, err)
	}

	if ok, err := st.CloseTalk(ctx, id, "tecnico", TalkSolved, agora.Add(time.Hour)); err != nil || !ok {
		t.Fatal(ok, err)
	}
	if ok, _ := st.CloseTalk(ctx, id, "outro", TalkClosed, agora); ok {
		t.Error("encerrou de novo")
	}
	if ok, _ := st.SayTalk(ctx, id, protocol.TalkLine{At: agora, From: protocol.TalkIT, Text: "x"}); ok {
		t.Error("escreveu na encerrada")
	}
	if err := st.NoticeTalk(ctx, id, agora.Add(2*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if c, _ := le(id); chama(agora.Add(2*time.Hour)) || !c.NoticedAt.Equal(percebe) {
		t.Error("a encerrada não muda")
	}
	// Quem participou vê o fim, sem mudar nada; outra conta, não.
	if !encontra(id, conversaA, `EXEMPLO\ana.souza`, true, false, agora.Add(2*time.Hour)) || encontra(id, conversaA, `EXEMPLO\bia`, true, false, agora) {
		t.Error("a encerrada")
	}
	if c, _ := le(id); c.Outcome != TalkSolved || c.ClosedBy != "tecnico" || c.ClosedAt == nil || !c.PersonAt.Equal(agora.Add(5*time.Second)) {
		t.Errorf("encerrada: %+v", c)
	}

	// Com a conta escolhida, só ela; e a parada acaba sozinha.
	id2 := abre(conversaA, `EXEMPLO\bia`)
	if encontra(id2, conversaA, `EXEMPLO\ana.souza`, true, false, agora) || !encontra(id2, conversaA, `exemplo\bia`, true, false, agora) {
		t.Error("a conta escolhida não foi respeitada")
	}
	id3 := abre(conversaB, "")
	if err := st.CloseIdleTalks(ctx, agora.Add(TalkIdle)); err != nil {
		t.Fatal(err)
	}
	if l, err := st.Talks(ctx, TalkFilter{Open: true}); err != nil || len(l) != 2 || l[0].ID != id3 {
		t.Errorf("abertas: %+v %v", l, err)
	}
	if err := st.CloseIdleTalks(ctx, agora.Add(TalkIdle+time.Second)); err != nil {
		t.Fatal(err)
	}
	if l, err := st.Talks(ctx, TalkFilter{Open: true}); err != nil || len(l) != 0 {
		t.Errorf("a parada continuou: %+v %v", l, err)
	}
	if encontra(id3, conversaB, `EXEMPLO\ana.souza`, true, false, agora) {
		t.Error("quem não participou leu a encerrada")
	}
	if l, err := st.Talks(ctx, TalkFilter{MachineID: conversaA}); err != nil || len(l) != 2 || l[0].ID != id2 || l[0].Outcome != TalkIdled || l[1].PersonLines != 1 {
		t.Errorf("as do computador: %+v %v", l, err)
	}
	if l, _ := st.Talks(ctx, TalkFilter{Limit: 1}); len(l) != 1 {
		t.Error("o limite", len(l))
	}
	if l, _ := st.Talks(ctx, TalkFilter{Since: agora.Add(time.Second)}); len(l) != 0 {
		t.Error("desde", len(l))
	}

	// O acesso autorizado muda o desfecho, com a conversa aberta ou já encerrada; o número é o primeiro.
	if n, err := st.CountTalks(ctx, agora); err != nil || n != (TalkCounts{Total: 3, Solved: 1, Silent: 2}) {
		t.Errorf("contagem: %+v %v", n, err)
	}
	id4 := abre(conversaB, "")
	for _, em := range []time.Time{agora, agora.Add(time.Minute)} {
		if err := st.TalkAccessed(ctx, id4, em); err != nil {
			t.Fatal(err)
		}
	}
	if c, _ := le(id4); c.AccessAt == nil || !c.AccessAt.Equal(agora) || !c.Open() || c.Outcome != "" {
		t.Errorf("com acesso: %+v", c)
	}
	if err := st.CloseIdleTalks(ctx, agora.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := st.TalkAccessed(ctx, id3, agora); err != nil {
		t.Fatal(err)
	}
	for _, id := range []int64{id3, id4} {
		if c, _ := le(id); c.Outcome != TalkToAccess {
			t.Errorf("desfecho: %+v", c)
		}
	}
	if n, err := st.CountTalks(ctx, agora); err != nil || n != (TalkCounts{Total: 4, Solved: 1, Accessed: 2, Silent: 1}) {
		t.Errorf("contagem com acesso: %+v %v", n, err)
	}
	if n, _ := st.CountTalks(ctx, agora.Add(time.Second)); n.Total != 0 {
		t.Errorf("fora do período: %+v", n)
	}
}

func TestConversasMemoria(t *testing.T) {
	m, ctx, agora := NewMemory(), context.Background(), time.Now().UTC()
	testarConversas(t, m)
	id, _, err := m.OpenTalk(ctx, Talk{MachineID: conversaA, OpenedBy: "tecnico", OpenedAt: agora}, "Oi")
	if err != nil {
		t.Fatal(err)
	}
	m.mergeTalks(conversaA, conversaB, agora)
	if c, _, _, _ := m.Talk(ctx, id); c.MachineID != conversaB || c.Open() || c.Outcome != TalkIdled {
		t.Errorf("na mescla: %+v", c)
	}
}

func TestConversasPostgres(t *testing.T) {
	ctx, pool := context.Background(), bancoDeTeste(t)
	if err := Migrate(ctx, pool, silencioso()); err != nil {
		t.Fatal(err)
	}
	st := NewPostgres(pool)
	testarConversas(t, st)

	// A conversa nova acorda o computador, como um job.
	lctx, cancel := context.WithCancel(ctx)
	ready, got, done := make(chan struct{}), make(chan string, 4), make(chan error, 1)
	go func() { done <- st.ListenJobs(lctx, func() { close(ready) }, func(id string) { got <- id }) }()
	defer func() { cancel(); <-done }()
	select {
	case <-ready:
	case <-time.After(10 * time.Second):
		t.Fatal("LISTEN não começou")
	}
	agora := time.Now().UTC().Truncate(time.Second)
	id, ok, err := st.OpenTalk(ctx, Talk{MachineID: conversaA, OpenedBy: "tecnico", OpenedAt: agora}, "Oi")
	if err != nil || !ok {
		t.Fatal(ok, err)
	}
	select {
	case m := <-got:
		if m != conversaA {
			t.Errorf("acordou %q", m)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("a conversa nova não avisou")
	}

	// Na mescla, com uma aberta dos dois lados.
	outra, _, err := st.OpenTalk(ctx, Talk{MachineID: conversaB, OpenedBy: "tecnico", OpenedAt: agora}, "Oi")
	if err != nil {
		t.Fatal(err)
	}
	if err := mergeTalks(ctx, pool, conversaA, conversaB, agora); err != nil {
		t.Fatal(err)
	}
	if c, _, _, err := st.Talk(ctx, id); err != nil || c.MachineID != conversaB || c.Open() || c.Outcome != TalkIdled {
		t.Errorf("a do que saiu: %+v %v", c, err)
	}
	if c, _, _, err := st.Talk(ctx, outra); err != nil || !c.Open() {
		t.Errorf("a do que ficou: %+v %v", c, err)
	}

	// Trinta dias depois, o texto sai.
	if _, err := st.Prune(ctx, Retention{}, agora.Add(TalkRetention-time.Hour), false); err != nil {
		t.Fatal(err)
	}
	if l, err := st.Talks(ctx, TalkFilter{}); err != nil || len(l) != 6 {
		t.Errorf("saiu antes da hora: %d %v", len(l), err)
	}
	if _, err := st.Prune(ctx, Retention{}, agora.Add(TalkRetention+time.Hour), false); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM talks) + (SELECT count(*) FROM talk_lines)`).Scan(&n); err != nil || n != 0 {
		t.Errorf("ficaram %d: %v", n, err)
	}
}
