package api_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
)

// conversaNoAgente manda o que a pessoa fez, como o agente manda.
func conversaNoAgente(t *testing.T, h http.Handler, cred string, q protocol.TalkRequest) (protocol.TalkView, int) {
	t.Helper()
	b, _ := json.Marshal(q)
	r := envia(h, "POST", protocol.TalkPath, cred, b)
	var v protocol.TalkView
	if r.Code == http.StatusOK {
		if err := json.Unmarshal(r.Body.Bytes(), &v); err != nil {
			t.Fatal(err)
		}
	}
	return v, r.Code
}

// chamadaNoCheckin: a conversa que o check-in anuncia a este computador.
func chamadaNoCheckin(t *testing.T, h http.Handler, cred string, caps ...string) *protocol.TalkCall {
	t.Helper()
	b, _ := json.Marshal(protocol.CheckinRequest{AgentVersion: "v1", SentAt: time.Now(), Capabilities: caps})
	r := envia(h, "POST", "/api/v1/agent/checkin", cred, b)
	var c protocol.CheckinResponse
	if err := json.Unmarshal(r.Body.Bytes(), &c); r.Code != http.StatusOK || err != nil {
		t.Fatal(r.Code, err, r.Body)
	}
	return c.Talk
}

func TestConversaPeloAgente(t *testing.T) {
	ctx := context.Background()
	var passou atomic.Int64
	h, st, _ := ambientePaginas(t, api.WithClock(func() time.Time { return time.Now().Add(time.Duration(passou.Load())) }))
	cred, outra := credencialDe(t, st, maqWin), credencialDe(t, st, "aaaa0000-0004")
	abre := func(m, conta string) int64 {
		t.Helper()
		id, ok, err := st.OpenTalk(ctx, store.Talk{MachineID: m, OpenedBy: "tecnico", OpenedAt: time.Now(), Target: conta}, "Bom dia! Posso ajudar com a impressora?")
		if err != nil || !ok {
			t.Fatal(ok, err)
		}
		return id
	}
	if c := chamadaNoCheckin(t, h, cred, protocol.CapabilityTalk); c != nil {
		t.Errorf("sem conversa: %+v", c)
	}
	id := abre(maqWin, "")
	if c := chamadaNoCheckin(t, h, cred, protocol.CapabilityJobs); c != nil {
		t.Errorf("agente anterior: %+v", c)
	}
	if c := chamadaNoCheckin(t, h, outra, protocol.CapabilityTalk); c != nil {
		t.Errorf("no computador errado: %+v", c)
	}
	if c := chamadaNoCheckin(t, h, cred, protocol.CapabilityTalk); c == nil || c.ID != id || c.By != "tecnico" || c.Account != "" {
		t.Fatalf("a chamada: %+v", c)
	}
	// Só a conta que recebeu, e só neste computador.
	if _, c := conversaNoAgente(t, h, outra, protocol.TalkRequest{ID: id, Account: contaAna, Action: protocol.TalkRead}); c != http.StatusNotFound {
		t.Errorf("de outro computador: %d", c)
	}
	v, c := conversaNoAgente(t, h, cred, protocol.TalkRequest{ID: id, Account: contaAna, DisplayName: "Ana Souza", Action: protocol.TalkRead})
	if c != http.StatusOK || v.By != "tecnico" || len(v.Lines) != 1 || v.Lines[0].From != protocol.TalkIT || v.Ended {
		t.Fatalf("%d %+v", c, v)
	}
	for _, a := range []string{protocol.TalkRead, protocol.TalkSay, protocol.TalkEnd} {
		q := protocol.TalkRequest{ID: id, Account: `EXEMPLO\bia`, Action: a}
		if a == protocol.TalkSay {
			q.Text = "Oi"
		}
		if _, c := conversaNoAgente(t, h, cred, q); c != http.StatusNotFound {
			t.Errorf("%s por outra conta: %d", a, c)
		}
	}
	if c := chamadaNoCheckin(t, h, cred, protocol.CapabilityTalk); c == nil || c.Account != contaAna {
		t.Errorf("depois de recebida: %+v", c)
	}
	v, c = conversaNoAgente(t, h, cred, protocol.TalkRequest{ID: id, Account: contaAna, Action: protocol.TalkSay, Text: " Pode sim.\r\nObrigada! "})
	if c != http.StatusOK || len(v.Lines) != 2 || v.Lines[1].From != protocol.TalkPerson || v.Lines[1].By != contaAna || v.Lines[1].Text != "Pode sim.\nObrigada!" {
		t.Fatalf("%d %+v", c, v)
	}
	for nome, q := range map[string]protocol.TalkRequest{"vazia": {ID: id, Account: contaAna, Action: protocol.TalkSay, Text: " \n "}, "sem conta": {ID: id, Action: protocol.TalkRead},
		"longa": {ID: id, Account: contaAna, Action: protocol.TalkSay, Text: strings.Repeat("a", protocol.MaxTalkText+1)}} {
		if _, c := conversaNoAgente(t, h, cred, q); c != http.StatusBadRequest {
			t.Errorf("%s: %d", nome, c)
		}
	}
	if v, c = conversaNoAgente(t, h, cred, protocol.TalkRequest{ID: id, Account: contaAna, Action: protocol.TalkEnd}); c != http.StatusOK || !v.Ended || v.EndedBy != protocol.TalkPerson {
		t.Fatalf("encerrar: %d %+v", c, v)
	}
	if ev, _ := st.AuditEvents(ctx, store.AuditFilter{Action: "conversa.encerrar"}); len(ev) != 1 || ev[0].Username != contaAna || ev[0].Target != maqWin || strings.Contains(ev[0].Detail, "Pode sim") {
		t.Errorf("trilha: %+v", ev)
	}
	// Na encerrada, a mensagem não entra, e a pessoa vê que acabou.
	if v, c = conversaNoAgente(t, h, cred, protocol.TalkRequest{ID: id, Account: contaAna, Action: protocol.TalkSay, Text: "Alô?"}); c != http.StatusOK || !v.Ended || len(v.Lines) != 2 {
		t.Errorf("depois do fim: %d %+v", c, v)
	}
	if _, _ = conversaNoAgente(t, h, cred, protocol.TalkRequest{ID: id, Account: contaAna, Action: protocol.TalkEnd}); chamadaNoCheckin(t, h, cred, protocol.CapabilityTalk) != nil {
		t.Error("a encerrada continua chamando")
	}

	// A conta escolhida vai na chamada; e a parada acaba sozinha, também para quem está lendo.
	id = abre(maqWin, contaAna)
	if c := chamadaNoCheckin(t, h, cred, protocol.CapabilityTalk); c == nil || c.Account != contaAna {
		t.Errorf("a escolhida: %+v", c)
	}
	if v, _ := conversaNoAgente(t, h, cred, protocol.TalkRequest{ID: id, Account: contaAna, Action: protocol.TalkBusy}); v.Ended {
		t.Error("acabou antes da hora")
	}
	passou.Store(int64(store.TalkIdle + time.Minute))
	if c := chamadaNoCheckin(t, h, cred, protocol.CapabilityTalk); c != nil {
		t.Errorf("a parada continua chamando: %+v", c)
	}
	if v, c := conversaNoAgente(t, h, cred, protocol.TalkRequest{ID: id, Account: contaAna, Action: protocol.TalkSay, Text: "Voltei"}); c != http.StatusOK || !v.Ended || v.EndedBy != "" || len(v.Lines) != 1 {
		t.Errorf("a parada: %d %+v", c, v)
	}
}

func TestConversaComMensagensDemais(t *testing.T) {
	ctx := context.Background()
	h, st, _ := ambientePaginas(t)
	cred := credencialDe(t, st, maqWin)
	id, _, err := st.OpenTalk(ctx, store.Talk{MachineID: maqWin, OpenedBy: "tecnico", OpenedAt: time.Now()}, "Oi")
	if err != nil {
		t.Fatal(err)
	}
	for range protocol.MaxTalkLines - 1 {
		if ok, err := st.SayTalk(ctx, id, protocol.TalkLine{At: time.Now(), From: protocol.TalkIT, Text: "x"}); err != nil || !ok {
			t.Fatal(ok, err)
		}
	}
	if _, c := conversaNoAgente(t, h, cred, protocol.TalkRequest{ID: id, Account: contaAna, Action: protocol.TalkSay, Text: "Oi"}); c != http.StatusConflict {
		t.Errorf("no teto: %d", c)
	}
}
