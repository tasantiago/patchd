package api

import (
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/canal"
	"github.com/tasantiago/patchd/internal/store"
)

func TestSituacaoDaConversa(t *testing.T) {
	agora := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	ha := func(d time.Duration) *time.Time { x := agora.Add(-d); return &x }
	a := &api{now: func() time.Time { return agora }}
	com := func(f func(*store.Talk)) store.Talk {
		c := store.Talk{MachineID: "m", OpenedBy: "tecnico", OpenedAt: agora.Add(-10 * time.Second), LastAt: agora}
		f(&c)
		return c
	}
	for quer, c := range map[string]store.Talk{
		"Chamando quem está no computador": com(func(*store.Talk) {}),
		"Chamando EXEMPLO\\bia":            com(func(c *store.Talk) { c.Target = `EXEMPLO\bia` }),
		"Ainda não apareceu para ninguém":  com(func(c *store.Talk) { c.OpenedAt = agora.Add(-2 * time.Minute) }),
		"apresentação em tela cheia":       com(func(c *store.Talk) { c.Account, c.BusyAt = "ana", ha(0) }),
		"Na tela de Ana Souza (ana)": com(func(c *store.Talk) {
			c.Account, c.DisplayName, c.SeenAt, c.PersonAt = "ana", "Ana Souza", ha(time.Minute), ha(time.Second)
		}),
		"Conversando com ana": com(func(c *store.Talk) {
			c.Account, c.SeenAt, c.PersonAt, c.PersonLines = "ana", ha(time.Minute), ha(time.Second), 1
		}),
		"não está com a conversa à mostra": com(func(c *store.Talk) {
			c.Account, c.SeenAt, c.PersonAt, c.PersonLines = "ana", ha(time.Hour), ha(time.Minute), 1
		}),
		"viu a conversa": com(func(c *store.Talk) {
			c.Account, c.SeenAt, c.PersonAt, c.NoticedAt = "ana", ha(time.Minute), ha(time.Second), ha(30*time.Second)
		}),
		"Chamando a atenção de ana": com(func(c *store.Talk) {
			c.Account, c.SeenAt, c.PersonAt, c.NoticedAt, c.NudgedAt = "ana", ha(time.Hour), ha(time.Minute), ha(time.Minute), ha(5*time.Second)
		}),
		"Sem sinal de ana": com(func(c *store.Talk) {
			c.Account, c.SeenAt, c.PersonAt, c.NudgedAt = "ana", ha(time.Hour), ha(time.Second), ha(time.Minute)
		}),
		"não aparece por cima dela": com(func(c *store.Talk) {
			c.Account, c.SeenAt, c.PersonAt, c.BusyAt = "ana", ha(time.Hour), ha(time.Minute), ha(5*time.Second)
		}),
		"resolvida sem acessar":       com(func(c *store.Talk) { c.ClosedAt, c.Outcome = ha(0), store.TalkSolved }),
		"seguiu para o acesso remoto": com(func(c *store.Talk) { c.ClosedAt, c.Outcome = ha(0), store.TalkToAccess }),
		"encerrada pela pessoa":       com(func(c *store.Talk) { c.ClosedAt, c.Outcome = ha(0), store.TalkByPerson }),
		"encerrada por tecnico":       com(func(c *store.Talk) { c.ClosedAt, c.Outcome, c.ClosedBy = ha(0), store.TalkClosed, "tecnico" }),
		"por falta de mensagens":      com(func(c *store.Talk) { c.ClosedAt, c.Outcome = ha(0), store.TalkIdled }),
	} {
		if s, _ := a.talkStatus(c); !strings.Contains(s, quer) {
			t.Errorf("quero %q: %s", quer, s)
		}
	}
	a.channel = canal.New()
	if s, _ := a.talkStatus(com(func(*store.Talk) {})); !strings.Contains(s, "não responde agora") {
		t.Errorf("desligado: %s", s)
	}
}
