package helpdesk

import (
	"testing"

	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/protocol"
)

// O que a pessoa pode pedir existe no catálogo do atendimento, não mexe na segurança e tem texto.
func TestCorrecoesDaPessoa(t *testing.T) {
	for _, f := range SelfFixes {
		q, ok := jobs.QuickFixByID(f.ID)
		if !ok || q.Check != "" || f.ID == jobs.QuickFixLock || f.ID == jobs.QuickFixWinUpdate {
			t.Errorf("%s não é para quem usa o computador", f.ID)
		}
		if f.Label == "" || f.Hint == "" || f.Done == "" {
			t.Errorf("%s sem texto", f.ID)
		}
	}
	if l, err := ParseSelfFixes(" DNS, impressao,dns,"); err != nil || len(l) != 2 || l[0].ID != jobs.QuickFixPrint {
		t.Errorf("%+v %v", l, err)
	}
	for _, x := range []string{"seg-firewall", "bloquear-tela", "tudo"} {
		if _, err := ParseSelfFixes("dns," + x); err == nil {
			t.Errorf("%s aceito", x)
		}
	}
	for s, quer := range map[string]string{jobs.StatePending: protocol.SelfFixRunning, jobs.StateDelivered: protocol.SelfFixRunning, jobs.StateDone: protocol.SelfFixDone, jobs.StateFailed: protocol.SelfFixFailed, jobs.StateRejected: protocol.SelfFixFailed} {
		if got := SelfFixState(s); got != quer {
			t.Errorf("%s: %s", s, got)
		}
	}
}
